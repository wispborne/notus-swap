package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

// Sample tiers. A tier is also its bucket size in seconds: tier 1 holds one
// row per source per second, tier 60 per minute, tier 3600 per hour. Rollup
// averages each tier into the next, and old rows of the finer tiers are
// deleted: 1-second rows after 24 hours, 1-minute rows after 30 days.
// Hourly rows are kept for good.
const (
	TierSecond = 1
	TierMinute = 60
	TierHour   = 3600
)

var tierKeep = map[int]time.Duration{TierSecond: 24 * time.Hour, TierMinute: 30 * 24 * time.Hour}

// Sample is one source's readings for one bucket. Nil means not reported,
// and is left out of the JSON.
//
// notus-swap's own sources are "gpu:<pci address>" (kind "gpu"),
// "igpu:<pci>" (built-in graphics, kind "igpu"), "gpus" (all dedicated cards
// added up), "cpu", and "system" (the at-the-wall estimate). The "cpu" row's
// Watts is there every second, and its TempC and ClockMHz every few seconds.
//
// Readings from llama-swap's performance monitor (metrics.PerfPoller) are
// "core:<n>" (kind "core": one logical processor's Busy), "ram" (kind "ram": the
// Mem and Swap fields) and the "cpu" row's Load. Fan and MemTempC are added to the "gpu:" and "igpu:"
// rows. llama-swap reads every few seconds, so these fill only some rows.
type Sample struct {
	Source    string   `json:"source"`
	Kind      string   `json:"kind"`
	Watts     *float64 `json:"watts,omitempty"`
	TempC     *float64 `json:"temp_c,omitempty"`
	VRAMUsed  *float64 `json:"vram_used,omitempty"`
	VRAMTotal *float64 `json:"vram_total,omitempty"`
	Busy      *float64 `json:"busy,omitempty"`
	Fan       *float64 `json:"fan,omitempty"`        // percent of the fan's top speed
	MemTempC  *float64 `json:"mem_temp_c,omitempty"` // VRAM temperature
	MemUsed   *float64 `json:"mem_used,omitempty"`   // RAM in bytes
	MemFree   *float64 `json:"mem_free,omitempty"`
	MemTotal  *float64 `json:"mem_total,omitempty"`
	SwapUsed  *float64 `json:"swap_used,omitempty"`
	SwapTotal *float64 `json:"swap_total,omitempty"`
	ClockMHz  *float64 `json:"clock_mhz,omitempty"` // the CPU cores' average clock
	// Load is the 1-minute load average: how many programs were running or
	// waiting for a CPU core. Windows has none.
	Load *float64 `json:"load,omitempty"`
}

// sampleQueue keeps new samples in memory for a few seconds, so they reach the
// disk in one write instead of one a second.
type sampleQueue struct {
	mu    sync.Mutex
	rows  []queuedSample
	since time.Time // when the oldest queued sample was queued
	// changed is the oldest second written since the last rollup, or 0.
	// Rollups start there.
	changed int64
}

type queuedSample struct {
	ts int64
	Sample
}

// sampleFlushEvery is how long samples wait in memory. A crash or a power cut
// loses at most this much.
const sampleFlushEvery = 10 * time.Second

// QueueSamples keeps one second's readings in memory, and writes everything
// queued once the oldest has waited sampleFlushEvery. The methods that read
// samples write the queue first, so they never miss any.
func (s *Store) QueueSamples(ctx context.Context, at time.Time, rows []Sample) error {
	if len(rows) == 0 {
		return nil
	}
	q := &s.samples
	q.mu.Lock()
	if len(q.rows) == 0 {
		q.since = time.Now()
	}
	for _, r := range rows {
		q.rows = append(q.rows, queuedSample{at.Unix(), r})
	}
	due := time.Since(q.since) >= sampleFlushEvery
	q.mu.Unlock()
	if !due {
		return nil
	}
	return s.FlushSamples(ctx)
}

// InsertSamples stores one second's readings at once.
func (s *Store) InsertSamples(ctx context.Context, at time.Time, rows []Sample) error {
	if err := s.QueueSamples(ctx, at, rows); err != nil {
		return err
	}
	return s.FlushSamples(ctx)
}

// FlushSamples writes the queued samples. A row that already exists for that
// second and source keeps the fields the new one leaves nil, because
// notus-swap's sampler and the llama-swap poller each write part of a row.
func (s *Store) FlushSamples(ctx context.Context) error {
	q := &s.samples
	q.mu.Lock()
	rows := q.rows
	q.rows = nil
	q.mu.Unlock()
	if len(rows) == 0 {
		return nil
	}
	// The caller may be a page that has since been closed. The samples must
	// be written anyway.
	ctx = context.WithoutCancel(ctx)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Preparing the statement takes longer than running it, so it is
	// prepared once per write.
	insert, err := tx.PrepareContext(ctx, insertSample)
	if err != nil {
		return err
	}
	defer insert.Close()
	oldest := rows[0].ts
	for _, r := range rows {
		oldest = min(oldest, r.ts)
		if _, err := insert.ExecContext(ctx,
			TierSecond, r.ts, r.Source, r.Kind, r.Watts, r.TempC, r.VRAMUsed, r.VRAMTotal, r.Busy,
			r.Fan, r.MemTempC, r.MemUsed, r.MemFree, r.MemTotal, r.SwapUsed, r.SwapTotal, r.ClockMHz, r.Load); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	q.mu.Lock()
	if q.changed == 0 || oldest < q.changed {
		q.changed = oldest
	}
	q.mu.Unlock()
	s.cache.changed(TierSecond, oldest)
	return nil
}

// The reading columns, in the order of Sample's fields.
const sampleCols = `watts, temp_c, vram_used, vram_total, busy, fan, mem_temp_c, mem_used, mem_free, mem_total, swap_used, swap_total, clock_mhz, load1`

// keepCols sets each reading column to the new value, or keeps the old one
// where the new one is NULL.
var keepCols = func() string {
	var b strings.Builder
	for i, c := range strings.Split(sampleCols, ", ") {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "%s = COALESCE(excluded.%s, %s)", c, c, c)
	}
	return b.String()
}()

var insertSample = `INSERT INTO samples (tier, ts, source, kind, ` + sampleCols + `)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT (tier, source, ts) DO UPDATE SET kind = excluded.kind, ` + keepCols

// sampleAvg averages each reading column over a bucket. Totals take the
// largest value instead.
const sampleAvg = `AVG(watts), AVG(temp_c), AVG(vram_used), MAX(vram_total), AVG(busy), AVG(fan), AVG(mem_temp_c),
	AVG(mem_used), AVG(mem_free), MAX(mem_total), AVG(swap_used), MAX(swap_total), AVG(clock_mhz), AVG(load1)`

// readings lists where each of sampleCols is scanned to.
func (p *Sample) readings() []any {
	return []any{&p.Watts, &p.TempC, &p.VRAMUsed, &p.VRAMTotal, &p.Busy, &p.Fan, &p.MemTempC,
		&p.MemUsed, &p.MemFree, &p.MemTotal, &p.SwapUsed, &p.SwapTotal, &p.ClockMHz, &p.Load}
}

// Rollup averages finished minutes of 1-second rows into minute rows, and
// finished hours of minute rows into hour rows, for buckets that start after
// since. Rerunning it over the same window gives the same result. It then
// deletes rows past their tier's keep time.
func (s *Store) Rollup(ctx context.Context, now time.Time, since time.Duration) error {
	return s.rollupFrom(ctx, now, now.Add(-since).Unix())
}

// RollupNew is Rollup for only the minutes and hours with samples written
// since the last rollup. That is usually the last minute, so it reads a few
// hundred rows. It is called every minute.
func (s *Store) RollupNew(ctx context.Context, now time.Time) error {
	return s.rollupFrom(ctx, now, now.Unix())
}

// RollupMissed is Rollup for everything since the last run of notus-swap,
// at most 30 days. Going back a further 3 hours covers samples the last run
// stored but had not averaged yet.
func (s *Store) RollupMissed(ctx context.Context, now time.Time) error {
	from := now.Add(-tierKeep[TierMinute]).Unix()
	var last sql.NullInt64
	if err := s.db.QueryRowContext(ctx, `SELECT MAX(ts) FROM samples WHERE tier = ?`, TierMinute).Scan(&last); err != nil {
		return err
	}
	if last.Valid {
		from = max(from, last.Int64-3*3600)
	}
	return s.rollupFrom(ctx, now, from)
}

// rollupFrom rolls up the buckets from from on, or from the oldest second
// changed since the last rollup when that is earlier.
func (s *Store) rollupFrom(ctx context.Context, now time.Time, from int64) error {
	if err := s.FlushSamples(ctx); err != nil {
		return err
	}
	q := &s.samples
	q.mu.Lock()
	if q.changed != 0 {
		from = min(from, q.changed)
	}
	// The unfinished minute is left for the next rollup.
	q.changed = min(now.Unix(), max(from, now.Unix()/TierMinute*TierMinute))
	q.mu.Unlock()
	err := s.rollup(ctx, now, from)
	if err != nil {
		q.mu.Lock()
		q.changed = min(q.changed, from)
		q.mu.Unlock()
	}
	return err
}

func (s *Store) rollup(ctx context.Context, now time.Time, from int64) error {
	for _, step := range []struct{ from, to int }{{TierSecond, TierMinute}, {TierMinute, TierHour}} {
		end := now.Unix() / int64(step.to) * int64(step.to) // start of the unfinished bucket
		start := from / int64(step.to) * int64(step.to)
		if start >= end {
			continue
		}
		if _, err := s.db.ExecContext(ctx,
			`INSERT OR REPLACE INTO samples (tier, ts, source, kind, `+sampleCols+`)
			 SELECT ?, (ts / ?) * ?, source, MAX(kind), `+sampleAvg+`
			 FROM samples WHERE tier = ? AND ts >= ? AND ts < ?
			 GROUP BY source, ts / ?`,
			step.to, step.to, step.to, step.from, start, end, step.to); err != nil {
			return err
		}
		s.cache.changed(step.to, start)
	}
	s.cache.expire(time.Now())
	for tier, keep := range tierKeep {
		if _, err := s.db.ExecContext(ctx, `DELETE FROM samples WHERE tier = ? AND ts < ?`, tier, now.Add(-keep).Unix()); err != nil {
			return err
		}
	}
	return nil
}

// Point is one bucket of a series. T is unix seconds.
type Point struct {
	T int64 `json:"t"`
	Sample
}

// tierFor picks the finest tier that still holds data back to from.
func tierFor(now, from time.Time) int {
	switch {
	case now.Sub(from) <= tierKeep[TierSecond]:
		return TierSecond
	case now.Sub(from) <= tierKeep[TierMinute]:
		return TierMinute
	}
	return TierHour
}

// Series returns every source's samples between from and to, averaged into
// buckets of at least bucket seconds (rounded up to the tier size). It also
// returns the bucket size used.
func (s *Store) Series(ctx context.Context, now, from, to time.Time, bucket int64) ([]Point, int64, error) {
	if err := s.FlushSamples(ctx); err != nil {
		return nil, 0, err
	}
	tier := int64(tierFor(now, from))
	if bucket < tier {
		bucket = tier
	}
	bucket = (bucket + tier - 1) / tier * tier
	out, err := s.cachedSeries(ctx, tier, bucket, from.Unix(), to.Unix())
	if err != nil {
		return nil, 0, err
	}
	if out == nil {
		out = []Point{} // for the JSON
	}
	return out, bucket, nil
}

// readSeries reads the buckets from from to to from the database.
func (s *Store) readSeries(ctx context.Context, tier, bucket, from, to int64) ([]Point, error) {
	sources, err := s.sampleSources(ctx, tier)
	if err != nil {
		return nil, err
	}
	// One query per source reads the primary key (tier, source, ts) in
	// order. One query for all sources used the (tier, ts) index and looked
	// up each row, which took about 1 s for 24 hours of 1-second rows.
	var out []Point
	for _, src := range sources {
		if err := s.seriesOf(ctx, &out, src, tier, from, to, bucket); err != nil {
			return nil, err
		}
	}
	slices.SortStableFunc(out, func(a, b Point) int { return cmp.Compare(a.T, b.T) })
	return out, nil
}

func (s *Store) seriesOf(ctx context.Context, out *[]Point, source string, tier, from, to, bucket int64) error {
	rows, err := s.db.QueryContext(ctx,
		`SELECT (ts / ?) * ? AS b, MAX(kind), `+sampleAvg+`
		 FROM samples WHERE tier = ? AND source = ? AND ts >= ? AND ts <= ?
		 GROUP BY b`,
		bucket, bucket, tier, source, from, to)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		p := Point{Sample: Sample{Source: source}}
		if err := rows.Scan(append([]any{&p.T, &p.Kind}, p.readings()...)...); err != nil {
			return err
		}
		*out = append(*out, p)
	}
	return rows.Err()
}

// sampleSources lists the sources stored in a tier, in name order. Each
// step finds the next name from the primary key, so it reads one row per
// source instead of every row.
func (s *Store) sampleSources(ctx context.Context, tier int64) ([]string, error) {
	var out []string
	last := ""
	for {
		var name string
		err := s.db.QueryRowContext(ctx,
			`SELECT source FROM samples WHERE tier = ? AND source > ? ORDER BY source LIMIT 1`, tier, last).Scan(&name)
		if errors.Is(err, sql.ErrNoRows) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		out = append(out, name)
		last = name
	}
}

// EnergyWh adds up a source's energy between from and to, in watt-hours,
// using the finest tier that covers the whole span.
func (s *Store) EnergyWh(ctx context.Context, now, from, to time.Time, source string) (*float64, error) {
	if err := s.FlushSamples(ctx); err != nil {
		return nil, err
	}
	tier := tierFor(now, from)
	if tier == TierSecond {
		ws, found, err := s.secondsEnergy(ctx, source, from.Unix(), to.Unix())
		if err != nil || !found {
			return nil, err
		}
		return new(ws / 3600), nil
	}
	var wh sql.NullFloat64
	err := s.db.QueryRowContext(ctx,
		`SELECT SUM(watts) * ? / 3600.0 FROM samples WHERE tier = ? AND source = ? AND ts >= ? AND ts < ?`,
		tier, tier, source, from.Unix(), to.Unix()).Scan(&wh)
	if err != nil || !wh.Valid {
		return nil, err
	}
	return &wh.Float64, nil
}

// ModelEvent is one model changing state in llama-swap. LoadMs is set on the
// change to "ready" that ends a load.
type ModelEvent struct {
	At     int64  `json:"at"` // unix ms
	Model  string `json:"model"`
	From   string `json:"from"`
	To     string `json:"to"`
	LoadMs *int64 `json:"load_ms,omitempty"`
	// Auto is set on the steps of a load notus-swap started itself, to
	// bring back the default model.
	Auto bool `json:"auto,omitempty"`
}

func (s *Store) AddModelEvent(ctx context.Context, e ModelEvent) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO model_events (at, model, from_state, to_state, load_ms, auto) VALUES (?, ?, ?, ?, ?, ?)`,
		e.At, e.Model, e.From, e.To, e.LoadMs, e.Auto)
	return err
}

// LoadedSince reports whether the model finished a load at or after the given
// time. A request that arrived before then waited for the load.
func (s *Store) LoadedSince(ctx context.Context, model string, since time.Time) bool {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM model_events WHERE model = ? AND to_state = 'ready' AND load_ms IS NOT NULL AND at >= ?`,
		model, since.UnixMilli()).Scan(&n)
	return err == nil && n > 0
}

// ModelEvents returns events between from and to, oldest first.
func (s *Store) ModelEvents(ctx context.Context, from, to time.Time) ([]ModelEvent, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT at, model, from_state, to_state, load_ms, auto FROM model_events WHERE at >= ? AND at <= ? ORDER BY at`,
		from.UnixMilli(), to.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ModelEvent{}
	for rows.Next() {
		var e ModelEvent
		if err := rows.Scan(&e.At, &e.Model, &e.From, &e.To, &e.LoadMs, &e.Auto); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Setting returns a stored setting, or "" if it was never set.
func (s *Store) Setting(ctx context.Context, key string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return v, err
}

func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO settings (key, value) VALUES (?, ?)`, key, value)
	return err
}

// ModelEventsFor returns one model's newest events first, at most limit
// (default 20).
func (s *Store) ModelEventsFor(ctx context.Context, model string, limit int) ([]ModelEvent, error) {
	if limit <= 0 || limit > 500 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT at, model, from_state, to_state, load_ms, auto FROM model_events WHERE model = ? ORDER BY at DESC LIMIT ?`,
		model, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ModelEvent{}
	for rows.Next() {
		var e ModelEvent
		if err := rows.Scan(&e.At, &e.Model, &e.From, &e.To, &e.LoadMs, &e.Auto); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ModelStat is one model's totals over every request notus-swap recorded,
// with speeds from its most recent requests.
type ModelStat struct {
	Model            string   `json:"model"`
	Requests         int64    `json:"requests"`
	Failed           int64    `json:"failed"`
	LastUsed         *int64   `json:"last_used"` // unix ms
	PromptTokens     int64    `json:"prompt_tokens"`
	CompletionTokens int64    `json:"completion_tokens"`
	CachedTokens     int64    `json:"cached_tokens"`
	// CacheRate is cached tokens over prompt tokens, counting only requests
	// that report a cache count. Nil when none do.
	CacheRate *float64 `json:"cache_rate"`
	EnergyJ   *float64 `json:"energy_j"`
	// Speeds on the model's current build and command. Nil when no
	// finished request has speeds.
	Current *CurrentSpeeds `json:"current"`
	// Loads counts changes to "ready" that were timed from "starting".
	Loads      int64    `json:"loads"`
	LoadMs     *float64 `json:"load_ms"` // average
	LastLoaded *int64   `json:"last_loaded"`
}

// ModelStats lists every model seen in requests or model events, with its
// totals and its speeds on its current build (see ModelCurrentSpeeds).
// Requests count toward the model that answered them (model_id). id gives
// the model ID for a name that may be an alias, for requests whose model
// isn't worked out yet.
func (s *Store) ModelStats(ctx context.Context, f SpeedFilter, id func(string) string) ([]ModelStat, error) {
	rows, err := s.db.QueryContext(ctx, `
		WITH totals AS (
			SELECT COALESCE(model_id, model) AS model, COUNT(*) AS n, SUM(state = 'failed') AS failed, MAX(started_at) AS last_used,
				COALESCE(SUM(prompt_tokens), 0) AS pt, COALESCE(SUM(completion_tokens), 0) AS ct, SUM(energy_j) AS e,
				COALESCE(SUM(cached_tokens), 0) AS cached,
				COALESCE(SUM(CASE WHEN cached_tokens IS NOT NULL THEN prompt_tokens END), 0) AS cache_of
			FROM requests WHERE COALESCE(model_id, model) != '' GROUP BY COALESCE(model_id, model)
		), loads AS (
			SELECT model, COUNT(load_ms) AS n, AVG(load_ms) AS ms, MAX(at) AS last
			FROM model_events WHERE to_state = 'ready' AND load_ms IS NOT NULL GROUP BY model
		)
		SELECT t.model, t.n, t.failed, t.last_used, t.pt, t.ct, t.cached, t.cache_of, t.e,
			COALESCE(l.n, 0), l.ms, l.last
		FROM totals t LEFT JOIN loads l USING (model)
		UNION ALL
		SELECT l.model, 0, 0, NULL, 0, 0, 0, 0, NULL, l.n, l.ms, l.last
		FROM loads l WHERE l.model NOT IN (SELECT model FROM totals)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type stat struct {
		ModelStat
		names   []string
		cacheOf int64 // prompt tokens of requests that report a cache count
	}
	byID := map[string]*stat{}
	for rows.Next() {
		var m ModelStat
		var name string
		var cacheOf int64
		if err := rows.Scan(&name, &m.Requests, &m.Failed, &m.LastUsed, &m.PromptTokens, &m.CompletionTokens,
			&m.CachedTokens, &cacheOf, &m.EnergyJ, &m.Loads, &m.LoadMs, &m.LastLoaded); err != nil {
			return nil, err
		}
		m.Model = id(name)
		t := byID[m.Model]
		if t == nil {
			byID[m.Model] = &stat{ModelStat: m, names: []string{name}, cacheOf: cacheOf}
			continue
		}
		t.names = append(t.names, name)
		t.Requests += m.Requests
		t.Failed += m.Failed
		t.LastUsed = maxPtr(t.LastUsed, m.LastUsed)
		t.PromptTokens += m.PromptTokens
		t.CompletionTokens += m.CompletionTokens
		t.CachedTokens += m.CachedTokens
		t.cacheOf += cacheOf
		if m.EnergyJ != nil {
			t.EnergyJ = new(*m.EnergyJ + derefOr(t.EnergyJ, 0))
		}
		if m.Loads > 0 {
			t.LoadMs = new((derefOr(t.LoadMs, 0)*float64(t.Loads) + *m.LoadMs*float64(m.Loads)) / float64(t.Loads+m.Loads))
			t.Loads += m.Loads
		}
		t.LastLoaded = maxPtr(t.LastLoaded, m.LastLoaded)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	out := make([]ModelStat, 0, len(byID))
	for _, t := range byID {
		if t.cacheOf > 0 {
			t.CacheRate = new(float64(t.CachedTokens) / float64(t.cacheOf))
		}
		if t.Requests > 0 {
			c, err := s.ModelCurrentSpeeds(ctx, t.names, f)
			if err != nil {
				return nil, err
			}
			t.Current = c
		}
		out = append(out, t.ModelStat)
	}
	slices.SortFunc(out, func(a, b ModelStat) int { return cmp.Compare(a.Model, b.Model) })
	return out, nil
}

func maxPtr[T cmp.Ordered](a, b *T) *T {
	if a == nil || b != nil && *b > *a {
		return b
	}
	return a
}

func derefOr[T any](p *T, v T) T {
	if p == nil {
		return v
	}
	return *p
}

// Earliest is the time of the oldest thing stored: a request, a sample of
// any tier, or a model event. It is the zero time when nothing is stored.
func (s *Store) Earliest(ctx context.Context) (time.Time, error) {
	var ms sql.NullInt64
	// Each MIN is answered from an index.
	err := s.db.QueryRowContext(ctx, `SELECT MIN(t) FROM (
		SELECT MIN(started_at) AS t FROM requests
		UNION ALL SELECT MIN(at) FROM model_events
		UNION ALL SELECT MIN(ts) * 1000 FROM samples WHERE tier = 1
		UNION ALL SELECT MIN(ts) * 1000 FROM samples WHERE tier = 60
		UNION ALL SELECT MIN(ts) * 1000 FROM samples WHERE tier = 3600)`).Scan(&ms)
	if err != nil || !ms.Valid {
		return time.Time{}, err
	}
	return time.UnixMilli(ms.Int64), nil
}

// SaveModelCmd keeps a command's arguments under its hash, the first time
// the hash is seen.
func (s *Store) SaveModelCmd(ctx context.Context, hash string, args []string, at time.Time) error {
	b, err := json.Marshal(args)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT OR IGNORE INTO model_cmds (hash, args, first_seen) VALUES (?, ?, ?)`,
		hash, string(b), at.UnixMilli())
	return err
}

// ModelCmds looks up the arguments of each command hash. Unknown hashes are
// left out.
func (s *Store) ModelCmds(ctx context.Context, hashes []string) (map[string][]string, error) {
	out := map[string][]string{}
	for _, h := range hashes {
		var b string
		err := s.db.QueryRowContext(ctx, `SELECT args FROM model_cmds WHERE hash = ?`, h).Scan(&b)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var args []string
		if err := json.Unmarshal([]byte(b), &args); err != nil {
			return nil, err
		}
		out[h] = args
	}
	return out, nil
}

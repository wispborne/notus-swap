package store

import (
	"context"
	"database/sql"
	"slices"
	"sort"
	"sync"
	"time"
)

// seriesCache keeps the finished buckets of the series the Dashboard asked
// for lately. An open Dashboard asks for its whole range again every few
// seconds, and only the last buckets have changed. Reading an hour from the
// database takes about 80 ms of CPU time, and a day about a second.
//
// mu is held while a series is read, and while writes drop the buckets they
// changed. So a bucket read just before a write can't be kept after it.
type seriesCache struct {
	mu     sync.Mutex
	series map[seriesKey]*cachedSeries
	energy map[energyKey]*cachedEnergy
}

type seriesKey struct{ tier, bucket int64 }

type cachedSeries struct {
	from, to int64   // the buckets kept: those starting in [from, to)
	points   []Point // oldest first, then by source
	used     time.Time
}

type energyKey struct {
	source string
	from   int64
}

// cachedEnergy is the energy of a source's 1-second rows in [from, to).
type cachedEnergy struct {
	to   int64
	ws   float64 // watt-seconds
	any  bool    // whether there were any rows
	used time.Time
}

const (
	// cacheKeep is how long an unused entry is kept after a page closes.
	cacheKeep = 2 * time.Minute
	// energySettled is how old rows must be to go into a cached sum. The
	// sampler's rows are written within sampleFlushEvery.
	energySettled = 60
	// cacheSlack is how many buckets are kept from before the range asked
	// for. Another server's page asks by its own clock, which may run a
	// little behind, and must not start the cache over each time.
	cacheSlack = 20
)

// changed drops what the cache holds of a tier's rows from ts on, after they
// were written.
func (c *seriesCache) changed(tier int, ts int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, e := range c.series {
		if start := ts / k.bucket * k.bucket; k.tier == int64(tier) && start < e.to {
			e.to = start
			e.points = e.points[:before(e.points, start)]
		}
	}
	if tier == TierSecond {
		for k, e := range c.energy {
			if ts < e.to {
				delete(c.energy, k)
			}
		}
	}
}

// expire drops entries no page has used for a while.
func (c *seriesCache) expire(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, e := range c.series {
		if now.Sub(e.used) > cacheKeep {
			delete(c.series, k)
		}
	}
	for k, e := range c.energy {
		if now.Sub(e.used) > cacheKeep {
			delete(c.energy, k)
		}
	}
}

// before counts the points in buckets that start before ts.
func before(p []Point, ts int64) int {
	return sort.Search(len(p), func(i int) bool { return p[i].T >= ts })
}

// cachedSeries returns the points of every bucket from the one from falls in
// up to to, reading only the buckets it doesn't have.
func (s *Store) cachedSeries(ctx context.Context, tier, bucket, from, to int64) ([]Point, error) {
	c := &s.cache
	c.mu.Lock()
	defer c.mu.Unlock()
	from = from / bucket * bucket
	key := seriesKey{tier, bucket}
	e := c.series[key]
	if e == nil || from < e.from || e.to <= from {
		points, err := s.readSeries(ctx, tier, bucket, from, to)
		if err != nil {
			return nil, err
		}
		e = &cachedSeries{from: from, points: points}
	} else {
		start := min(e.to, to/bucket*bucket)
		tail, err := s.readTail(ctx, tier, bucket, start, to)
		if err != nil {
			return nil, err
		}
		end := before(e.points, start)
		if start < e.to { // the range ends before the newest bucket kept
			return slices.Concat(e.points[before(e.points, from):end], tail), nil
		}
		keep := max(e.from, from-cacheSlack*bucket)
		e = &cachedSeries{from: keep, points: slices.Concat(e.points[before(e.points, keep):end], tail)}
	}
	// The bucket that to falls in may not be finished.
	e.to = max(from, to/bucket*bucket)
	e.used = time.Now()
	all := e.points
	e.points = slices.Clip(all[:before(all, e.to)])
	if c.series == nil {
		c.series = map[seriesKey]*cachedSeries{}
	}
	c.series[key] = e
	return slices.Clip(all[before(all, from):]), nil
}

// readTail reads the buckets from from to to, for a short stretch: one query
// for every source, through the (tier, ts) index.
func (s *Store) readTail(ctx context.Context, tier, bucket, from, to int64) ([]Point, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT source, (ts / ?) * ? AS b, MAX(kind), `+sampleAvg+`
		 FROM samples INDEXED BY samples_tier_ts WHERE tier = ? AND ts >= ? AND ts <= ?
		 GROUP BY b, source ORDER BY b, source`, bucket, bucket, tier, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Point
	for rows.Next() {
		var p Point
		if err := rows.Scan(append([]any{&p.Source, &p.T, &p.Kind}, p.readings()...)...); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// secondsEnergy adds up a source's 1-second rows in [from, to), in
// watt-seconds. It keeps the sum of all but the newest rows, because the
// Dashboard asks for the energy since midnight again and again.
func (s *Store) secondsEnergy(ctx context.Context, source string, from, to int64) (ws float64, found bool, err error) {
	c := &s.cache
	c.mu.Lock()
	defer c.mu.Unlock()
	sum := func(from, to int64) (float64, bool, error) {
		var v sql.NullFloat64
		err := s.db.QueryRowContext(ctx,
			`SELECT SUM(watts) FROM samples WHERE tier = ? AND source = ? AND ts >= ? AND ts < ?`,
			TierSecond, source, from, to).Scan(&v)
		return v.Float64, v.Valid, err
	}
	key := energyKey{source, from}
	e := cachedEnergy{to: from}
	if old := c.energy[key]; old != nil && old.to <= to {
		e = *old
	}
	if settled := to - energySettled; settled > e.to {
		v, ok, err := sum(e.to, settled)
		if err != nil {
			return 0, false, err
		}
		e.to, e.ws, e.any = settled, e.ws+v, e.any || ok
		// A range that slides along starts at a new second each time, so
		// its old sums are of no use. They expire.
		if c.energy == nil {
			c.energy = map[energyKey]*cachedEnergy{}
		}
		e.used = time.Now()
		c.energy[key] = &e
	}
	v, ok, err := sum(e.to, to)
	return e.ws + v, e.any || ok, err
}

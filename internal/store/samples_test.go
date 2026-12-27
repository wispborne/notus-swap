package store

import (
	"context"
	"math"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func f(v float64) *float64 { return &v }

func TestSamplesRollupSeriesAndEnergy(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Two minutes of 1-second samples, starting on a minute boundary:
	// 100 W for the first minute, 200 W for the second.
	start := time.Unix(1_800_000_000/60*60, 0)
	for i := 0; i < 120; i++ {
		w := 100.0
		if i >= 60 {
			w = 200
		}
		if err := st.InsertSamples(ctx, start.Add(time.Duration(i)*time.Second), []Sample{
			{Source: "gpus", Kind: "gpus", Watts: f(w)},
			{Source: "gpu:0000:03:00.0", Kind: "gpu", Watts: f(w), TempC: f(60), VRAMTotal: f(32e9)},
		}); err != nil {
			t.Fatal(err)
		}
	}
	now := start.Add(125 * time.Second)

	// Energy: 60 s at 100 W + 60 s at 200 W = 5 Wh.
	wh, err := st.EnergyWh(ctx, now, start, now, "gpus")
	if err != nil || wh == nil || *wh < 4.99 || *wh > 5.01 {
		t.Fatalf("energy %v err %v", wh, err)
	}

	// Series in 60-second buckets from the 1-second tier.
	pts, bucket, err := st.Series(ctx, now, start, now, 60)
	if err != nil || bucket != 60 {
		t.Fatalf("bucket %d err %v", bucket, err)
	}
	var gpus []float64
	for _, p := range pts {
		if p.Source == "gpus" {
			gpus = append(gpus, *p.Watts)
		}
	}
	if len(gpus) != 2 || gpus[0] != 100 || gpus[1] != 200 {
		t.Errorf("series %v", gpus)
	}
	// Oldest bucket first, and sources in name order within a bucket.
	if len(pts) != 4 || pts[0].Source != "gpu:0000:03:00.0" || pts[1].Source != "gpus" || pts[0].T != pts[1].T || pts[2].T <= pts[1].T ||
		pts[0].TempC == nil || *pts[0].TempC != 60 || pts[0].Kind != "gpu" || pts[1].Kind != "gpus" {
		t.Errorf("series order %+v", pts)
	}

	// Rollup makes minute rows; running it twice changes nothing.
	for range 2 {
		if err := st.Rollup(ctx, now, 3*time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	var avg float64
	st.db.QueryRow(`SELECT COUNT(*), AVG(watts) FROM samples WHERE tier = 60 AND source = 'gpus'`).Scan(&n, &avg)
	if n != 2 || avg != 150 {
		t.Errorf("minute rows %d, average %v", n, avg)
	}

	// A day later the 1-second rows are gone, and energy comes from minute rows.
	later := now.Add(25 * time.Hour)
	if err := st.Rollup(ctx, later, time.Hour); err != nil {
		t.Fatal(err)
	}
	st.db.QueryRow(`SELECT COUNT(*) FROM samples WHERE tier = 1`).Scan(&n)
	if n != 0 {
		t.Errorf("%d one-second rows left after a day", n)
	}
	wh, _ = st.EnergyWh(ctx, later, start, later, "gpus")
	if wh == nil || *wh < 4.99 || *wh > 5.01 {
		t.Errorf("energy from minute rows %v", wh)
	}
}

func TestModelEventsAndSettings(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	load := int64(12000)
	st.AddModelEvent(ctx, ModelEvent{At: 1000, Model: "qwen", From: "stopped", To: "starting"})
	st.AddModelEvent(ctx, ModelEvent{At: 13000, Model: "qwen", From: "starting", To: "ready", LoadMs: &load})
	es, err := st.ModelEvents(ctx, time.UnixMilli(0), time.UnixMilli(20000))
	if err != nil || len(es) != 2 || *es[1].LoadMs != 12000 {
		t.Errorf("events %+v err %v", es, err)
	}
	if v, _ := st.Setting(ctx, "x"); v != "" {
		t.Errorf("unset setting %q", v)
	}
	st.SetSetting(ctx, "x", "1")
	st.SetSetting(ctx, "x", "2")
	if v, _ := st.Setting(ctx, "x"); v != "2" {
		t.Errorf("setting %q", v)
	}
}

// Queued samples are written in batches, and RollupNew covers every minute
// and hour they fall in, also when they arrive late.
func TestQueueAndRollupNew(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "test.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	count := func(tier int) (n int) {
		st.db.QueryRow(`SELECT COUNT(*) FROM samples WHERE tier = ?`, tier).Scan(&n)
		return n
	}
	minuteAvg := func(at time.Time) (v float64) {
		st.db.QueryRow(`SELECT watts FROM samples WHERE tier = 60 AND source = 'cpu' AND ts = ?`, at.Unix()).Scan(&v)
		return v
	}
	put := func(at time.Time, w float64) {
		if err := st.QueueSamples(ctx, at, []Sample{{Source: "cpu", Kind: "cpu", Watts: f(w)}}); err != nil {
			t.Fatal(err)
		}
	}
	rollup := func(now time.Time) {
		if err := st.RollupNew(ctx, now); err != nil {
			t.Fatal(err)
		}
	}
	hour := time.Unix(1_800_000_000/3600*3600, 0)
	first := hour.Add(58 * time.Minute)
	if err := st.RollupMissed(ctx, first); err != nil { // as at startup
		t.Fatal(err)
	}
	put(first, 100)
	put(first.Add(time.Second), 200)
	if n := count(TierSecond); n != 0 {
		t.Errorf("%d rows written before the queue was due", n)
	}
	// Reading writes the queue first.
	if wh, err := st.EnergyWh(ctx, first.Add(time.Minute), first, first.Add(time.Minute), "cpu"); err != nil || wh == nil || *wh < 0.083 || *wh > 0.084 {
		t.Errorf("energy %v err %v", wh, err)
	}
	rollup(first.Add(70 * time.Second))
	if v := minuteAvg(first); v != 150 {
		t.Errorf("first minute %v", v)
	}
	// The unfinished minute is rolled up once it ends, with nothing new since.
	put(first.Add(65*time.Second), 40)
	rollup(first.Add(80 * time.Second))
	rollup(first.Add(130 * time.Second)) // past the hour
	if v := minuteAvg(first.Add(time.Minute)); v != 40 {
		t.Errorf("second minute %v", v)
	}
	if n := count(TierHour); n != 1 {
		t.Errorf("%d hour rows", n)
	}
	// A late reading changes the minute it belongs to.
	put(first.Add(2*time.Second), 600)
	rollup(first.Add(190 * time.Second))
	if v := minuteAvg(first); v != 300 {
		t.Errorf("first minute after a late reading %v", v)
	}
	// Closing writes what is queued, and the next start rolls it up.
	put(first.Add(185*time.Second), 70)
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	if st, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.RollupMissed(ctx, first.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if v := minuteAvg(first.Add(3 * time.Minute)); v != 70 {
		t.Errorf("minute from the last run %v", v)
	}
}

// A series read again must equal one read afresh, whatever was written in
// between: new seconds, late readings and rollups.
func TestSeriesCacheMatchesDatabase(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	rng := rand.New(rand.NewPCG(1, 2))
	start := time.Unix(1_800_000_000/86400*86400+3, 0)
	put := func(at time.Time) {
		for _, src := range []string{"cpu", "gpus", "core:0"} {
			if rng.IntN(3) > 0 {
				if err := st.QueueSamples(ctx, at, []Sample{{Source: src, Kind: "cpu", Watts: f(float64(rng.IntN(100))), Load: f(1)}}); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	for i := range 600 {
		put(start.Add(time.Duration(i) * time.Second))
	}
	now := start.Add(600 * time.Second)
	for step := range 120 {
		for range rng.IntN(8) {
			put(now)
			now = now.Add(time.Second)
		}
		if step%7 == 0 {
			put(now.Add(-time.Duration(rng.IntN(300)) * time.Second))
		}
		if step%11 == 0 {
			if err := st.RollupNew(ctx, now); err != nil {
				t.Fatal(err)
			}
		}
		// Minute rows are used for a range that began over a day ago.
		asked := now
		if step%3 == 0 {
			asked = now.Add(30 * time.Hour)
		}
		from, to := now.Add(-time.Duration(200+rng.IntN(3))*time.Second), now
		if step%5 == 0 {
			to = now.Add(-time.Duration(rng.IntN(150)) * time.Second)
		}
		got, bucket, err := st.Series(ctx, asked, from, to, 6)
		if err != nil {
			t.Fatal(err)
		}
		want, err := st.readSeries(ctx, int64(tierFor(asked, from)), bucket, from.Unix()/bucket*bucket, to.Unix())
		if err != nil {
			t.Fatal(err)
		}
		if !slices.EqualFunc(got, want, func(a, b Point) bool {
			return a.T == b.T && a.Source == b.Source && *a.Watts == *b.Watts && *a.Load == *b.Load
		}) {
			t.Fatalf("step %d: %d cached points differ from the database's %d", step, len(got), len(want))
		}
		wh, err := st.EnergyWh(ctx, now, start, now, "gpus")
		if err != nil {
			t.Fatal(err)
		}
		var direct float64
		st.db.QueryRow(`SELECT SUM(watts) / 3600 FROM samples WHERE tier = 1 AND source = 'gpus' AND ts >= ? AND ts < ?`, start.Unix(), now.Unix()).Scan(&direct)
		if math.Abs(*wh-direct) > 1e-9 {
			t.Fatalf("step %d: energy %v, the database says %v", step, *wh, direct)
		}
	}
}

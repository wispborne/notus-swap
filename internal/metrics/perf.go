package metrics

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wispborne/notus-swap/internal/gpu"
	"github.com/wispborne/notus-swap/internal/llamaswap"
	"github.com/wispborne/notus-swap/internal/store"
)

// PerfPoller copies llama-swap's own performance readings into the samples
// table: each logical processor's use, the load average, RAM and swap, and each GPU's
// fan speed and VRAM temperature. llama-swap keeps only an hour of them, in memory, so they are
// stored here for the Dashboard's longer ranges.
//
// llama-swap reads every 5 s or more, so these fill only some 1-second rows.
// Its GPU readings stop while no model is loaded, unless its config sets
// performance.disableIdlePause.
type PerfPoller struct {
	Store *store.Store
	Fetch func(ctx context.Context, after time.Time) (llamaswap.Perf, error)
	// GPUs gives notus-swap's own latest GPU readings, to find the source
	// of a GPU llama-swap names by its PCI address.
	GPUs func() []gpu.Reading
	Log  *slog.Logger

	mu      sync.Mutex
	problem string
	latest  CPUUse

	// seen is each series' newest stored reading, in unix ms, so that asking
	// for the same readings twice doesn't store them twice. Only Run uses it.
	seen map[string]int64
}

// CPUUse is the CPU's newest readings from llama-swap.
type CPUUse struct {
	Busy *float64 // percent, the average of every logical processor
	Peak *float64 // percent, the busiest logical processor
	Load *float64 // 1-minute load average; nil on Windows
	At   time.Time
}

// Latest is the newest CPU readings, or none when llama-swap stopped sending
// them.
func (p *PerfPoller) Latest(now time.Time) CPUUse {
	p.mu.Lock()
	defer p.mu.Unlock()
	if now.Sub(p.latest.At) > perfIdle {
		return CPUUse{}
	}
	return p.latest
}

const (
	perfEvery = 5 * time.Second
	// perfIdle is how often to ask again while llama-swap has no readings to
	// give: it is too old, or its monitor is turned off.
	perfIdle = time.Minute
	// perfOverlap asks again for a little before the newest reading seen.
	// Readings from a slower monitor can arrive after newer ones from a
	// faster one. Readings stored before are skipped (PerfPoller.seen).
	perfOverlap = 30 * time.Second
)

// Problem says why there are no readings, when llama-swap answers but can't
// give them. It is empty while readings arrive, and while llama-swap is down.
func (p *PerfPoller) Problem() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.problem
}

// Run asks llama-swap for new readings every few seconds until ctx ends. The
// first ask reads the whole hour llama-swap keeps.
func (p *PerfPoller) Run(ctx context.Context) {
	// Wait for notus-swap's first GPU readings, which name the GPUs.
	select {
	case <-ctx.Done():
		return
	case <-time.After(3 * time.Second):
	}
	var newest time.Time
	logged := ""
	for {
		var after time.Time
		if !newest.IsZero() {
			after = newest.Add(-perfOverlap)
		}
		wait := perfEvery
		perf, err := p.Fetch(ctx, after)
		problem := ""
		switch {
		case ctx.Err() != nil:
			return
		case errors.Is(err, llamaswap.ErrPerfMissing), errors.Is(err, llamaswap.ErrPerfOff):
			problem, wait = err.Error(), perfIdle
		case err != nil:
			// llama-swap is down or restarting. The status bar shows that.
		default:
			if t, err := p.store(ctx, perf); err != nil {
				if ctx.Err() == nil {
					p.Log.Error("storing llama-swap's performance readings", "err", err)
				}
			} else if t.After(newest) {
				newest = t
			}
		}
		p.mu.Lock()
		p.problem = problem
		p.mu.Unlock()
		if problem != logged {
			if problem != "" {
				p.Log.Warn("no CPU and RAM readings from llama-swap", "reason", problem)
			} else {
				p.Log.Info("reading CPU and RAM from llama-swap's performance monitor")
			}
			logged = problem
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// store writes the readings as samples, one call per second that has any,
// and returns the time of the newest reading.
func (p *PerfPoller) store(ctx context.Context, perf llamaswap.Perf) (time.Time, error) {
	if p.seen == nil {
		p.seen = map[string]int64{}
	}
	rows, newest := perfRows(newReadings(perf, p.seen), gpuSources(p.GPUs()))
	for _, ts := range slices.Sorted(maps.Keys(rows)) {
		at := time.Unix(ts, 0)
		if use, ok := cpuUse(rows[ts], at); ok {
			p.mu.Lock()
			if !at.Before(p.latest.At) {
				p.latest = use
			}
			p.mu.Unlock()
		}
		if err := p.Store.QueueSamples(ctx, at, rows[ts]); err != nil {
			return time.Time{}, err
		}
	}
	return newest, nil
}

// newReadings leaves out readings no newer than the last one seen of their
// series, and remembers the newest.
func newReadings(perf llamaswap.Perf, seen map[string]int64) llamaswap.Perf {
	out := perf
	out.Series = nil
	for _, s := range perf.Series {
		n := min(len(s.T), len(s.V))
		key := s.Device + " " + s.Metric
		from := 0
		for from < n && s.T[from] <= seen[key] {
			from++
		}
		if from == n {
			continue
		}
		s.T, s.V = s.T[from:n], s.V[from:n]
		seen[key] = s.T[len(s.T)-1]
		out.Series = append(out.Series, s)
	}
	return out
}

// cpuUse reads one second's CPU use and load average out of its rows.
func cpuUse(rows []store.Sample, at time.Time) (CPUUse, bool) {
	use := CPUUse{At: at}
	var sum, peak float64
	n := 0
	for _, r := range rows {
		if r.Kind == "core" && r.Busy != nil {
			sum += *r.Busy
			peak = max(peak, *r.Busy)
			n++
		}
		if r.Load != nil {
			use.Load = r.Load
		}
	}
	if n == 0 {
		return use, false
	}
	use.Busy, use.Peak = new(sum/float64(n)), &peak
	return use, true
}

// gpuSources maps each GPU's PCI address to its source, such as
// "gpu:0000:03:00.0" or "igpu:0000:7a:00.0".
func gpuSources(gpus []gpu.Reading) map[string]string {
	out := map[string]string{}
	for _, g := range gpus {
		if g.PCI == "" {
			continue
		}
		if g.Integrated {
			out[strings.ToLower(g.PCI)] = "igpu:" + g.PCI
		} else {
			out[strings.ToLower(g.PCI)] = "gpu:" + g.PCI
		}
	}
	return out
}

// perfRows turns llama-swap's series into sample rows, by unix second. GPUs
// that gpus doesn't name are skipped, because their rows would not line up
// with notus-swap's own readings of them.
func perfRows(perf llamaswap.Perf, gpus map[string]string) (map[int64][]store.Sample, time.Time) {
	type key struct {
		ts     int64
		source string
	}
	found := map[key]*store.Sample{}
	var order []key
	var newest int64
	for _, s := range perf.Series {
		var source, kind string
		var field func(*store.Sample) **float64
		switch {
		case strings.HasPrefix(s.Device, "cpu:") && s.Metric == "cpu.util":
			source, kind = "core:"+strings.TrimPrefix(s.Device, "cpu:"), "core"
			field = func(r *store.Sample) **float64 { return &r.Busy }
		case s.Device == "system" && s.Metric == "load.1m":
			source, kind = "cpu", "cpu"
			field = func(r *store.Sample) **float64 { return &r.Load }
		case s.Device == "system":
			source, kind = "ram", "ram"
			switch s.Metric {
			case "mem.used":
				field = func(r *store.Sample) **float64 { return &r.MemUsed }
			case "mem.free":
				field = func(r *store.Sample) **float64 { return &r.MemFree }
			case "mem.total":
				field = func(r *store.Sample) **float64 { return &r.MemTotal }
			case "swap.used":
				field = func(r *store.Sample) **float64 { return &r.SwapUsed }
			case "swap.total":
				field = func(r *store.Sample) **float64 { return &r.SwapTotal }
			}
		case strings.HasPrefix(s.Device, "pci:"):
			source = gpus[strings.ToLower(strings.TrimPrefix(s.Device, "pci:"))]
			kind, _, _ = strings.Cut(source, ":")
			switch s.Metric {
			case "gpu.fan":
				field = func(r *store.Sample) **float64 { return &r.Fan }
			case "gpu.mem.temp":
				field = func(r *store.Sample) **float64 { return &r.MemTempC }
			}
		}
		if source == "" || field == nil {
			continue
		}
		for i, t := range s.T {
			if i >= len(s.V) {
				break
			}
			newest = max(newest, t)
			k := key{t / 1000, source}
			r := found[k]
			if r == nil {
				r = &store.Sample{Source: source, Kind: kind}
				found[k] = r
				order = append(order, k)
			}
			v := s.V[i]
			*field(r) = &v
		}
	}
	out := map[int64][]store.Sample{}
	for _, k := range order {
		out[k.ts] = append(out[k.ts], *found[k])
	}
	var at time.Time
	if newest > 0 {
		at = time.UnixMilli(newest)
	}
	return out, at
}

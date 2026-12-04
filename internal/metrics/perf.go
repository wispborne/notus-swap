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
// table: each CPU core's use, RAM and swap, and each GPU's fan speed and VRAM
// temperature. llama-swap keeps only an hour of them, in memory, so they are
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
}

const (
	perfEvery = 5 * time.Second
	// perfIdle is how often to ask again while llama-swap has no readings to
	// give: it is too old, or its monitor is turned off.
	perfIdle = time.Minute
	// perfOverlap asks again for a little before the newest reading seen.
	// Readings from a slower monitor can arrive after newer ones from a
	// faster one. Storing a reading twice changes nothing.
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
	rows, newest := perfRows(perf, gpuSources(p.GPUs()))
	for _, ts := range slices.Sorted(maps.Keys(rows)) {
		if err := p.Store.InsertSamples(ctx, time.Unix(ts, 0), rows[ts]); err != nil {
			return time.Time{}, err
		}
	}
	return newest, nil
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

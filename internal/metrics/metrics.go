// Package metrics turns each second's sensor readings into stored samples,
// keeps the latest values for the status bar, records model loads, and
// works out how much GPU energy each request used.
package metrics

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/wispborne/notus-swap/internal/cpustat"
	"github.com/wispborne/notus-swap/internal/gpu"
	"github.com/wispborne/notus-swap/internal/llamaswap"
	"github.com/wispborne/notus-swap/internal/memory"
	"github.com/wispborne/notus-swap/internal/rapl"
	"github.com/wispborne/notus-swap/internal/store"
)

// Snapshot is the latest reading of everything.
type Snapshot struct {
	At       time.Time
	GPUs     []gpu.Reading
	GPUWatts *float64 // dedicated cards added up
	CPUWatts *float64
	// CPUSource says where CPUWatts came from: "rapl" (the CPU's energy
	// counter), "energy_meter" (Windows' name for the same counter) or "ppt"
	// (the built-in graphics' socket power sensor).
	CPUSource  string
	CPUProblem string
	// CPUTempC and CPUClockMHz are read every cpuEvery. Nil when the system
	// doesn't report them.
	CPUTempC    *float64
	CPUClockMHz *float64
	// SystemWatts estimates the whole machine at the wall:
	// (GPUWatts + CPUWatts + BaseWatts) / PSUEfficiency. Built-in graphics
	// are inside the CPU socket reading already. Nil without a CPU reading.
	SystemWatts *float64
	RAMUsed     *int64
	RAMTotal    *int64
}

// second is one entry of the energy ring: GPU power over the second
// before at.
type second struct {
	at       time.Time
	gpuWatts float64
}

type Recorder struct {
	Store *store.Store
	GPUs  *gpu.Sampler
	CPU   *rapl.Meter
	// CPUStat reads the CPU's temperature and clock, and its power on
	// Windows. Nil reads none of them.
	CPUStat *cpustat.Meter
	// InFlight lists the requests in flight, for splitting energy between them.
	InFlight    func() []store.Work
	Log         *slog.Logger
	BaseWatts   float64
	PSUEff      float64
	MemInfoPath string // a meminfo file to read; "" asks the system (/proc/meminfo on Linux)

	mu       sync.Mutex
	latest   Snapshot
	ring     []second     // the last hour, oldest first
	finished []store.Work // requests finished recently, for Account
	// pending lists finished requests whose energy, time queued and overlap
	// Settle must work out again, because a request that arrived before
	// they ended was still in flight.
	pending  []store.Work
	starting map[string]time.Time

	cpu   cpustat.Reading // the last CPUStat reading; only Sample uses it
	cpuAt time.Time
}

const ringLen = 3600

// cpuEvery is how often the CPU's temperature and clock are read. On Linux
// that opens a file per core.
const cpuEvery = 5 * time.Second

// tickSlack allows for ticks that arrive a little early, so that a reading due
// every 5 s isn't taken every 6.
const tickSlack = 100 * time.Millisecond

const procMeminfo = "/proc/meminfo"

// InspectMemory says where Sample reads RAM use from, and what it reads now.
func (r *Recorder) InspectMemory() memory.Inspection {
	if r.MemInfoPath != "" {
		return memory.InspectFile(r.MemInfoPath)
	}
	return memory.InspectSystem(procMeminfo)
}

// Run samples every second and rolls stored samples up every minute, until
// ctx ends. It must cost next to nothing, because the models need the CPU:
// see "What sampling costs" in CLAUDE.md before adding work here.
func (r *Recorder) Run(ctx context.Context) {
	if err := r.Store.RollupMissed(ctx, time.Now()); err != nil {
		r.Log.Error("rolling up samples", "err", err)
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	lastRollup := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			r.Sample(ctx, now)
			if now.Sub(lastRollup) >= time.Minute {
				lastRollup = now
				if err := r.Store.RollupNew(ctx, now); err != nil && ctx.Err() == nil {
					r.Log.Error("rolling up samples", "err", err)
				}
			}
		}
	}
}

// Sample reads every sensor once, stores the readings, and updates Latest.
func (r *Recorder) Sample(ctx context.Context, now time.Time) Snapshot {
	s := Snapshot{At: now, GPUs: r.GPUs.Sample()}
	if r.MemInfoPath != "" {
		s.RAMUsed, s.RAMTotal = memory.Read(r.MemInfoPath)
	} else {
		s.RAMUsed, s.RAMTotal = memory.System(procMeminfo)
	}
	if r.CPU != nil {
		r.CPU.Sample()
		s.CPUWatts, s.CPUProblem = r.CPU.Watts()
		if s.CPUWatts != nil {
			s.CPUSource = "rapl"
		}
	}
	cpuRead := r.CPUStat != nil && now.Sub(r.cpuAt) >= cpuEvery-tickSlack
	if cpuRead {
		r.cpu, r.cpuAt = r.CPUStat.Read(), now
	}
	s.CPUTempC, s.CPUClockMHz = r.cpu.TempC, r.cpu.ClockMHz
	if s.CPUWatts == nil && r.cpu.Watts != nil {
		s.CPUWatts, s.CPUSource, s.CPUProblem = r.cpu.Watts, "energy_meter", ""
	}
	// Without RAPL, AMD built-in graphics' PPT sensor gives the same thing:
	// the whole CPU socket's power.
	if s.CPUWatts == nil {
		for _, g := range s.GPUs {
			if g.SocketPower() && g.Watts != nil {
				w := *g.Watts
				s.CPUWatts, s.CPUSource, s.CPUProblem = &w, "ppt", ""
				break
			}
		}
	}
	var rows []store.Sample
	for _, g := range s.GPUs {
		row := store.Sample{Source: "gpu:" + id(g), Kind: "gpu", Watts: g.Watts, TempC: g.TempC,
			VRAMUsed: fp(g.VRAMUsed), VRAMTotal: fp(g.VRAMTotal), Busy: g.BusyPercent}
		if g.Integrated {
			row.Source, row.Kind = "igpu:"+id(g), "igpu"
		} else if g.Watts != nil {
			s.GPUWatts = add(s.GPUWatts, *g.Watts)
		}
		rows = append(rows, row)
	}
	if s.CPUWatts != nil && r.PSUEff > 0 {
		dc := *s.CPUWatts + r.BaseWatts
		if s.GPUWatts != nil {
			dc += *s.GPUWatts
		}
		wall := dc / r.PSUEff
		s.SystemWatts = &wall
	}
	if s.GPUWatts != nil {
		rows = append(rows, store.Sample{Source: "gpus", Kind: "gpus", Watts: s.GPUWatts})
	}
	cpu := store.Sample{Source: "cpu", Kind: "cpu", Watts: s.CPUWatts}
	if cpuRead {
		cpu.TempC, cpu.ClockMHz = r.cpu.TempC, r.cpu.ClockMHz
	}
	if cpu.Watts != nil || cpu.TempC != nil || cpu.ClockMHz != nil {
		rows = append(rows, cpu)
	}
	if s.SystemWatts != nil {
		rows = append(rows, store.Sample{Source: "system", Kind: "system", Watts: s.SystemWatts})
	}
	if len(rows) > 0 {
		if err := r.Store.QueueSamples(ctx, now, rows); err != nil && ctx.Err() == nil {
			r.Log.Error("storing samples", "err", err)
		}
	}

	r.mu.Lock()
	r.latest = s
	if s.GPUWatts != nil {
		r.ring = append(r.ring, second{at: now, gpuWatts: *s.GPUWatts})
		if len(r.ring) > ringLen {
			r.ring = r.ring[len(r.ring)-ringLen:]
		}
	}
	r.mu.Unlock()
	return s
}

func (r *Recorder) Latest() Snapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.latest
}

// Account works out a finished request's GPU energy and how long it waited
// behind other requests, using Share. Time after the newest sample uses that
// sample's reading. The energy is nil when there are no GPU readings.
//
// A request still in flight counts as waiting until it is first seen
// working. With several slots, that is often long after the server started
// on its prompt. So when a request that arrived before w ended is still in
// flight, the answer is only a first guess, and Settle works it out again.
func (r *Recorder) Account(w store.Work) (*float64, time.Duration) {
	inFlight := r.inFlight()
	r.mu.Lock()
	defer r.mu.Unlock()
	// Keep requests that could still overlap one in flight. The ring only
	// covers an hour, so older ones would not change any energy.
	old := func(f store.Work) bool { return w.Ended.Sub(f.Ended) > 2*time.Hour }
	r.finished = slices.DeleteFunc(r.finished, old)
	r.pending = slices.DeleteFunc(r.pending, old)
	others, open := r.othersLocked(w, inFlight)
	r.finished = append(r.finished, w)
	if open {
		r.pending = append(r.pending, w)
	}
	j, queued := Share(r.powerLocked(w.Ended), w, others)
	if len(r.ring) == 0 {
		return nil, queued
	}
	return &j, queued
}

// Overlap works out how long the server worked on a finished request while
// it also worked on others, on any model, and how many others. Account must
// have recorded it first.
func (r *Recorder) Overlap(w store.Work) (time.Duration, int) {
	inFlight := r.inFlight()
	r.mu.Lock()
	others, _ := r.othersLocked(w, inFlight)
	r.mu.Unlock()
	return Overlap(w, others)
}

// Settle works out again the energy, time queued and overlap of finished
// requests that Account could only guess, once every request that arrived
// before they ended has finished too. Without this, a stretch where two
// requests were worked on together was counted in full for the one that
// finished first, and in part for the other. Call it each time a request
// leaves the in-flight list. It returns the requests it stored again.
func (r *Recorder) Settle(ctx context.Context) []int64 {
	inFlight := r.inFlight()
	type settled struct {
		id               int64
		energy           *float64
		queued, overlaps time.Duration
		alongside        int
	}
	var done []settled
	r.mu.Lock()
	keep := r.pending[:0]
	for _, p := range r.pending {
		others, open := r.othersLocked(p, inFlight)
		// A request still in the in-flight list may not have stored its
		// first guess yet, which would overwrite this answer.
		if open || slices.ContainsFunc(inFlight, func(o store.Work) bool { return o.ID == p.ID }) {
			keep = append(keep, p)
			continue
		}
		j, queued := Share(r.powerLocked(p.Ended), p, others)
		s := settled{id: p.ID, queued: queued}
		s.overlaps, s.alongside = Overlap(p, others)
		if len(r.ring) > 0 {
			s.energy = &j
		}
		done = append(done, s)
	}
	r.pending = keep
	r.mu.Unlock()
	ids := make([]int64, 0, len(done))
	for _, s := range done {
		ids = append(ids, s.id)
		if err := r.Store.SetShare(ctx, s.id, s.energy, s.queued.Milliseconds()); err != nil {
			r.Log.Error("storing settled energy", "id", s.id, "err", err)
		}
		if err := r.Store.SetOverlap(ctx, s.id, s.overlaps.Milliseconds(), s.alongside); err != nil {
			r.Log.Error("storing settled overlap", "id", s.id, "err", err)
		}
	}
	return ids
}

func (r *Recorder) inFlight() []store.Work {
	if r.InFlight == nil {
		return nil
	}
	return r.InFlight()
}

// othersLocked lists the requests that could have shared the server with w:
// those finished recently, and those in flight that Account hasn't recorded
// yet. open reports whether any of those in flight arrived before w ended,
// which makes the answer for w a first guess.
func (r *Recorder) othersLocked(w store.Work, inFlight []store.Work) (others []store.Work, open bool) {
	for _, f := range r.finished {
		if f.ID != w.ID {
			others = append(others, f)
		}
	}
	for _, o := range inFlight {
		// A request leaves the in-flight list just after Account records it.
		if o.ID == w.ID || slices.ContainsFunc(r.finished, func(f store.Work) bool { return f.ID == o.ID }) {
			continue
		}
		others = append(others, o)
		if o.Arrived.Before(w.Ended) {
			open = true
		}
	}
	return others, open
}

// powerLocked returns the ring's GPU power, with the newest reading carried
// on to end.
func (r *Recorder) powerLocked(end time.Time) []store.Power {
	power := make([]store.Power, 0, len(r.ring)+1)
	for _, s := range r.ring {
		power = append(power, store.Power{From: s.at.Add(-time.Second), To: s.at, Watts: s.gpuWatts})
	}
	if n := len(r.ring); n > 0 && end.After(r.ring[n-1].at) {
		last := r.ring[n-1]
		power = append(power, store.Power{From: last.at, To: end, Watts: last.gpuWatts})
	}
	return power
}

// OnTransition records a model changing state. A load is timed from
// "starting" to "ready".
func (r *Recorder) OnTransition(t llamaswap.Transition) {
	e := store.ModelEvent{At: t.At.UnixMilli(), Model: t.Model, From: t.From, To: t.To, Auto: t.Auto}
	r.mu.Lock()
	if r.starting == nil {
		r.starting = map[string]time.Time{}
	}
	switch t.To {
	case "starting":
		r.starting[t.Model] = t.At
	case "ready":
		if began, ok := r.starting[t.Model]; ok {
			ms := t.At.Sub(began).Milliseconds()
			e.LoadMs = &ms
		}
		delete(r.starting, t.Model)
	default:
		delete(r.starting, t.Model)
	}
	r.mu.Unlock()
	if err := r.Store.AddModelEvent(context.Background(), e); err != nil {
		r.Log.Error("storing model event", "err", err)
	}
}

// id names a card by its PCI address, which stays the same across reboots
// (card numbers can change).
func id(g gpu.Reading) string {
	if g.PCI != "" {
		return g.PCI
	}
	return g.Card
}

func fp(v *int64) *float64 {
	if v == nil {
		return nil
	}
	f := float64(*v)
	return &f
}

func add(total *float64, v float64) *float64 {
	if total != nil {
		v += *total
	}
	return &v
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

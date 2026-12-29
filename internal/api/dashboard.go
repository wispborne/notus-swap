package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/wispborne/notus-swap/internal/gpu"
	"github.com/wispborne/notus-swap/internal/llamaswap"
	"github.com/wispborne/notus-swap/internal/peers"
	"github.com/wispborne/notus-swap/internal/store"
)

// Status is what the status bar shows.
type Status struct {
	Version   string           `json:"version"`
	LlamaSwap llamaswap.Status `json:"llama_swap"`
	GPUs      []gpu.Reading    `json:"gpus"`
	// TotalWatts adds up every card, built-in graphics included, except a
	// card whose sensor reads the whole CPU socket (that is CPU power).
	TotalWatts *float64 `json:"total_watts"`
	InFlight   int      `json:"in_flight"`
	// InFlightByModel counts the requests in flight for each model, by model
	// ID. Models with none are left out, and so are hidden models while
	// hidden, so the counts can add up to less than InFlight.
	InFlightByModel map[string]int `json:"in_flight_by_model"`
	CPUWatts   *float64 `json:"cpu_watts"`
	CPUSource  string   `json:"cpu_source,omitempty"` // "rapl", "energy_meter" or "ppt"
	CPUProblem string   `json:"cpu_problem,omitempty"`
	// CPUBusy is the average use of every logical processor, in percent, CPUPeak
	// the busiest one's, and CPULoad the 1-minute load average. They come from
	// llama-swap.
	CPUBusy *float64 `json:"cpu_busy"`
	CPUPeak *float64 `json:"cpu_peak"`
	CPULoad *float64 `json:"cpu_load"`
	// CPUTempC and CPUClockMHz are nil when the system doesn't report them.
	CPUTempC    *float64 `json:"cpu_temp_c"`
	CPUClockMHz *float64 `json:"cpu_clock_mhz"`
	// SystemWatts estimates the whole machine at the wall. See metrics.Snapshot.
	SystemWatts     *float64 `json:"system_watts"`
	SystemBaseWatts float64  `json:"system_base_watts"`
	PSUEfficiency   float64  `json:"psu_efficiency"`
	RAMUsed         *int64   `json:"ram_used"`
	RAMTotal        *int64   `json:"ram_total"`
	// Privacy rides along so every open page learns of changes within 2 s.
	Privacy Privacy `json:"privacy"`
	// AppTitle is the name shown in the status bar and the browser tab. Empty
	// means the default, "notus-swap". It rides along like Privacy.
	AppTitle string `json:"app_title"`
	// ModelColors is each model's palette index, kept for good once given.
	// See modelColors. Hidden models are left out while hidden.
	ModelColors map[string]int `json:"model_colors"`
	// ModelMarks is each model's chosen colour outside the palette and its
	// shape, for models that have one. Hidden models are left out while hidden.
	ModelMarks map[string]Mark `json:"model_marks"`
	// UpdateAvailable is true when the last check found a newer release of
	// notus-swap, llama-swap, or llama.cpp. The sidebar puts a dot on System.
	UpdateAvailable bool `json:"update_available"`
	// Servers is the Servers list with each one's last check. See
	// internal/peers.
	Servers []peers.Server `json:"servers"`
}

// status: GET /notus/api/status?show_hidden=1. It answers from values the background
// monitors keep, so polling it is cheap.
func (a *API) status(w http.ResponseWriter, r *http.Request) {
	snap := a.Metrics.Latest()
	s := Status{
		Version: a.Version, LlamaSwap: a.LlamaSwap.Status(), GPUs: snap.GPUs, InFlight: a.Hub.Count(),
		CPUWatts: snap.CPUWatts, CPUSource: snap.CPUSource, CPUProblem: snap.CPUProblem, SystemWatts: snap.SystemWatts,
		SystemBaseWatts: a.Metrics.BaseWatts, PSUEfficiency: a.Metrics.PSUEff, Privacy: a.privacy(r.Context()),
		AppTitle: a.appTitle(r.Context()), RAMUsed: snap.RAMUsed, RAMTotal: snap.RAMTotal, UpdateAvailable: a.Updater != nil && a.Updater.UpdateAvailable() || a.LlamaUpdates != nil && a.LlamaUpdates.UpdateAvailable(),
	}
	s.CPUTempC, s.CPUClockMHz = snap.CPUTempC, snap.CPUClockMHz
	if a.Perf != nil {
		use := a.Perf.Latest(time.Now())
		s.CPUBusy, s.CPUPeak, s.CPULoad = use.Busy, use.Peak, use.Load
	}
	if s.GPUs == nil {
		s.GPUs = []gpu.Reading{}
	}
	known := make([]string, len(s.LlamaSwap.Known))
	for i, m := range s.LlamaSwap.Known {
		known[i] = m.Model
	}
	// A browser can show or hide hidden models on its own. It says which with
	// show_hidden=1 or 0. Privacy still gives the setting saved here.
	view := s.Privacy
	if v := r.URL.Query().Get("show_hidden"); v != "" {
		view.ShowHidden = v == "1"
	}
	s.InFlightByModel = a.inFlightByModel(view)
	s.ModelColors = a.statusColors(r.Context(), known, view)
	s.ModelMarks = a.statusMarks(r.Context(), view)
	if a.Peers != nil {
		s.Servers = a.Peers.List()
	}
	for _, g := range s.GPUs {
		if g.Watts != nil && !g.SocketPower() {
			t := *g.Watts
			if s.TotalWatts != nil {
				t += *s.TotalWatts
			}
			s.TotalWatts = &t
		}
	}
	writeJSON(w, s)
}

// inFlightByModel is the in_flight_by_model for the status poll: the hub's
// counts with aliases turned into model IDs, without hidden models while
// they are hidden.
func (a *API) inFlightByModel(p Privacy) map[string]int {
	out := map[string]int{}
	visible := a.visible(p)
	for name, n := range a.Hub.CountByModel() {
		if visible(name) {
			out[a.modelID(name)] += n
		}
	}
	return out
}

var ranges = map[string]time.Duration{
	"15m": 15 * time.Minute, "1h": time.Hour, "6h": 6 * time.Hour,
	"24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "30d": 30 * 24 * time.Hour,
}

// Dashboard is everything the Dashboard page draws, for one time range.
type Dashboard struct {
	From    int64 `json:"from"` // unix ms
	To      int64 `json:"to"`
	BucketS int64 `json:"bucket_s"`
	// Series holds every source's samples, one Point per source per bucket.
	Series []store.Point `json:"series"`
	// Cards names each "gpu:<pci>" source, from the latest reading.
	Cards []Card `json:"cards"`
	// Requests holds only the fields the Dashboard draws.
	Requests    []store.Timing     `json:"requests"`
	ModelEvents []store.ModelEvent `json:"model_events"`
	Energy      Energy             `json:"energy"`
	// CPUCores gives the physical core each logical processor is on, for the
	// "core:<n>" sources: the number at n is that processor's core. Left out
	// when the system doesn't say.
	CPUCores []int `json:"cpu_cores,omitempty"`
	// PerfProblem says why llama-swap gives no CPU and RAM readings, such
	// as a version too old to have them.
	PerfProblem string `json:"perf_problem,omitempty"`
}

type Card struct {
	Source     string `json:"source"`
	Card       string `json:"card"`
	Name       string `json:"name,omitempty"`
	Integrated bool   `json:"integrated"`
}

// Energy is in watt-hours. "Today" starts at local midnight on the server.
type Energy struct {
	TodayGPU    *float64 `json:"today_gpu_wh"`
	TodaySystem *float64 `json:"today_system_wh"`
	RangeGPU    *float64 `json:"range_gpu_wh"`
	RangeSystem *float64 `json:"range_system_wh"`
}

// dashboard: GET /notus/api/dashboard?range=1h (15m, 1h, 6h, 24h, 7d, 30d,
// or all: from the oldest thing stored until now)
func (a *API) dashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	now := time.Now()
	span, ok := ranges[r.URL.Query().Get("range")]
	if !ok {
		span = time.Hour
	}
	if r.URL.Query().Get("range") == "all" {
		first, err := a.Store.Earliest(ctx)
		if err != nil {
			a.fail(w, err)
			return
		}
		span = max(now.Sub(first), 15*time.Minute)
	}
	from := now.Add(-span)
	// from and to (unix ms) replace the range, so another server's page can
	// ask for the same span as its own and the buckets line up.
	q := r.URL.Query()
	if f, err := strconv.ParseInt(q.Get("from"), 10, 64); err == nil {
		if t, err := strconv.ParseInt(q.Get("to"), 10, 64); err == nil && t > f {
			from, now, span = time.UnixMilli(f), time.UnixMilli(t), time.UnixMilli(t).Sub(time.UnixMilli(f))
		}
	}
	d := Dashboard{From: from.UnixMilli(), To: now.UnixMilli(), Cards: []Card{}}
	if a.Perf != nil {
		d.PerfProblem = a.Perf.Problem()
	}
	if a.Metrics.CPUStat != nil {
		d.CPUCores = a.Metrics.CPUStat.Cores()
	}

	var err error
	// About 600 buckets across the range.
	if d.Series, d.BucketS, err = a.Store.Series(ctx, now, from, now, int64(span.Seconds())/600); err != nil {
		a.fail(w, err)
		return
	}
	for _, g := range a.Metrics.Latest().GPUs {
		src := "gpu:"
		if g.Integrated {
			src = "igpu:"
		}
		if g.PCI != "" {
			src += g.PCI
		} else {
			src += g.Card
		}
		d.Cards = append(d.Cards, Card{Source: src, Card: g.Card, Name: g.Name, Integrated: g.Integrated})
	}

	if d.Requests, err = a.Store.Timings(ctx, from, now, 20000); err != nil {
		a.fail(w, err)
		return
	}
	if d.ModelEvents, err = a.Store.ModelEvents(ctx, from, now); err != nil {
		a.fail(w, err)
		return
	}
	seen := make([]string, 0, len(d.ModelEvents))
	for _, e := range d.ModelEvents {
		seen = append(seen, e.Model)
	}
	for _, q := range d.Requests {
		seen = append(seen, q.Model)
	}
	a.assignColors(ctx, nil, seen)

	y, m, day := now.Date()
	midnight := time.Date(y, m, day, 0, 0, 0, 0, now.Location())
	energy := func(since time.Time, source string) *float64 {
		wh, err := a.Store.EnergyWh(ctx, now, since, now, source)
		if err != nil {
			a.Log.Error("energy", "err", err)
		}
		return wh
	}
	d.Energy = Energy{
		TodayGPU: energy(midnight, "gpus"), TodaySystem: energy(midnight, "system"),
		RangeGPU: energy(from, "gpus"), RangeSystem: energy(from, "system"),
	}
	writeJSONGzip(w, r, d)
}

// Settings the UI may read and write. Values are JSON.
var settingKeys = map[string]bool{"dashboard_layout": true, "hidden_models": true, "show_hidden": true, "retention": true, "issue_mutes": true, "app_title": true}

// Privacy is which models the UI keeps off screen. See CLAUDE.md, "Hidden
// models". Everything is still captured; only the UI filters.
type Privacy struct {
	HiddenModels []string `json:"hidden_models"`
	ShowHidden   bool     `json:"show_hidden"`
}

func (a *API) privacy(ctx context.Context) Privacy {
	p := Privacy{HiddenModels: []string{}}
	if v, err := a.Store.Setting(ctx, "hidden_models"); err == nil && v != "" {
		json.Unmarshal([]byte(v), &p.HiddenModels)
	}
	if v, err := a.Store.Setting(ctx, "show_hidden"); err == nil && v != "" {
		json.Unmarshal([]byte(v), &p.ShowHidden)
	}
	if p.HiddenModels == nil {
		p.HiddenModels = []string{}
	}
	return p
}

// appTitle reads the app_title setting, or "" when it isn't set.
func (a *API) appTitle(ctx context.Context) string {
	var t string
	if v, err := a.Store.Setting(ctx, "app_title"); err == nil && v != "" {
		json.Unmarshal([]byte(v), &t)
	}
	return t
}

// getSetting: GET /notus/api/settings/{key}. Returns null when unset.
func (a *API) getSetting(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !settingKeys[key] {
		http.Error(w, "Setting not found", http.StatusNotFound)
		return
	}
	v, err := a.Store.Setting(r.Context(), key)
	if err != nil {
		a.fail(w, err)
		return
	}
	if v == "" {
		v = "null"
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Write([]byte(v))
}

// putSetting: PUT /notus/api/settings/{key} with a JSON body.
func (a *API) putSetting(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !settingKeys[key] {
		http.Error(w, "Setting not found", http.StatusNotFound)
		return
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil || !json.Valid(b) {
		http.Error(w, "Expected a JSON request body", http.StatusBadRequest)
		return
	}
	if err := a.Store.SetSetting(r.Context(), key, string(b)); err != nil {
		a.fail(w, err)
		return
	}
	if key == "retention" && a.PruneNow != nil {
		a.PruneNow()
	}
	w.WriteHeader(http.StatusNoContent)
}

// loadModel: POST /notus/api/models/{model}/load. llama-swap loads a model
// when a request for it arrives, so this sends one (to llama-server's
// /health) in the background and answers at once.
func (a *API) loadModel(w http.ResponseWriter, r *http.Request) {
	model := r.PathValue("model")
	go func() {
		if err := a.LoadModel(context.Background(), model); err != nil {
			a.Log.Warn("loading model", "model", model, "err", err)
		}
	}()
	w.WriteHeader(http.StatusAccepted)
}

// LoadModel asks llama-swap to load a model, and returns once it is loaded
// or has failed, waiting at most 10 minutes.
func (a *API) LoadModel(ctx context.Context, model string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", a.Upstream.JoinPath("upstream", model, "health").String(), nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("llama-swap answered %s: %s", resp.Status, body)
	}
	return nil
}

// unloadModel: POST /notus/api/models/{model}/unload
func (a *API) unloadModel(w http.ResponseWriter, r *http.Request) {
	if !a.unload(w, r) {
		return
	}
	a.unloadedByHand()
	w.WriteHeader(http.StatusNoContent)
}

// restartModel: POST /notus/api/models/{model}/restart. It unloads the model,
// waits for llama-swap to report it stopped, then loads it again in the
// background. It doesn't pause the default model, because the model comes
// straight back.
func (a *API) restartModel(w http.ResponseWriter, r *http.Request) {
	if !a.unload(w, r) {
		return
	}
	model := r.PathValue("model")
	go func() {
		if a.LlamaSwap != nil {
			// llama-swap's unload normally returns once the model has stopped.
			// This covers the event feed being a moment behind.
			for range 150 {
				if a.LlamaSwap.State(model) == "stopped" {
					break
				}
				time.Sleep(200 * time.Millisecond)
			}
		}
		if err := a.LoadModel(context.Background(), model); err != nil {
			a.Log.Warn("loading model after restart", "model", model, "err", err)
		}
	}()
	w.WriteHeader(http.StatusAccepted)
}

// unload asks llama-swap to unload the model named in the path. On failure it
// writes the error and returns false.
func (a *API) unload(w http.ResponseWriter, r *http.Request) bool {
	model := r.PathValue("model")
	req, _ := http.NewRequestWithContext(r.Context(), "POST", a.Upstream.JoinPath("api", "models", "unload", model).String(), nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		http.Error(w, "Can't reach llama-swap", http.StatusBadGateway)
		return false
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 300 {
		http.Error(w, "llama-swap answered "+resp.Status+": "+string(body), http.StatusBadGateway)
		return false
	}
	return true
}

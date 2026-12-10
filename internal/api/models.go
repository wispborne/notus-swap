package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/wispborne/notus-swap/internal/store"
)

func (a *API) registerModels(r *router) {
	r.handle("GET /notus/api/models", "Per-model totals, load times and speeds (stats), and what each model's server reported (props).", a.models)
	r.handle("GET /notus/api/models/{model}/events", "A model's state changes, newest first. Query: limit.", a.modelEvents)
	r.handle("GET /notus/api/model-events", "Every model's state changes in a time span, oldest first. Query: since and until (unix ms; until defaults to now).", a.allModelEvents)
	r.handle("GET /notus/api/models/{model}/builds", "A model's speeds on each llama.cpp build and command. Query: filter (a speed filter as JSON), points=1 (add each counted request's speeds).", a.modelBuilds)
	r.handle("GET /notus/api/models/{model}/history", "One short entry per finished, failed or cancelled request of a model, oldest first, with the builds they ran on. Query: since (unix ms).", a.modelHistory)
	r.handle("GET /notus/api/models/{model}/cache", "A Strata model's prompt cache now: each slot, the conversations kept in RAM, and the prompt tokens reused since it started. 409 while the model isn't ready.", a.modelCache)
	r.handle("GET /notus/api/speed-filter", "Which requests count toward speeds, and the default.", a.getSpeedFilter)
	r.handle("PUT /notus/api/speed-filter", "Save which requests count toward speeds.", a.putSpeedFilter)
	r.handle("POST /notus/api/models/unload", "Unload every model.", a.unloadAll)
	r.handle("PUT /notus/api/models/{model}/mark", "Set a model's colour and shape in the UI.", a.putMark)
	r.handle("GET /notus/api/logs/stream", "notus-swap's own log as a plain-text stream: its history, then new lines.", a.logStream)
}

// models: GET /notus/api/models. notus-swap's own numbers for every model it
// has seen, by model ID: requests that used an alias count toward its model.
// props is what each model's llama-server last reported about its limits and
// capabilities, by model ID. The model list and states come from the status
// poll.
func (a *API) models(w http.ResponseWriter, r *http.Request) {
	stats, err := a.Store.ModelStats(r.Context(), a.SpeedFilter(r.Context()), a.modelID)
	if err != nil {
		a.fail(w, err)
		return
	}
	all, err := a.Store.AllModelProps(r.Context())
	if err != nil {
		a.fail(w, err)
		return
	}
	// Oldest first, so a model's newest props win over those saved under an
	// alias it no longer has.
	props := map[string]store.ModelProps{}
	for _, p := range all {
		props[a.modelID(p.Model)] = p.ModelProps
	}
	writeJSON(w, map[string]any{"stats": stats, "props": props})
}

// modelEvents: GET /notus/api/models/{model}/events?limit=N, newest first.
func (a *API) modelEvents(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	evs, err := a.Store.ModelEventsFor(r.Context(), a.modelID(r.PathValue("model")), limit)
	if err != nil {
		a.fail(w, err)
		return
	}
	writeJSON(w, evs)
}

// allModelEvents: GET /notus/api/model-events?since=&until=, oldest first.
// The Requests page reads the loads in the span its rows cover. A span with
// no since starts at the oldest event.
func (a *API) allModelEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	since, err1 := msParam(q.Get("since"), 0)
	until, err2 := msParam(q.Get("until"), time.Now().UnixMilli())
	if err1 != nil || err2 != nil {
		http.Error(w, "Expected since and until to be unix milliseconds", http.StatusBadRequest)
		return
	}
	evs, err := a.Store.ModelEvents(r.Context(), time.UnixMilli(since), time.UnixMilli(until))
	if err != nil {
		a.fail(w, err)
		return
	}
	writeJSON(w, evs)
}

// modelCache: GET /notus/api/models/{model}/cache. Read from Strata's
// /metrics each time. Asking a model that isn't loaded would load it, so a
// model that isn't ready gets a 409.
func (a *API) modelCache(w http.ResponseWriter, r *http.Request) {
	id := a.modelID(r.PathValue("model"))
	if a.LlamaSwap == nil || !a.LlamaSwap.Ready(id) {
		http.Error(w, "The model isn't loaded", http.StatusConflict)
		return
	}
	s, err := a.LlamaSwap.FetchStrata(r.Context(), id)
	if err != nil {
		http.Error(w, "Couldn't read the prompt cache: "+err.Error(), http.StatusBadGateway)
		return
	}
	if s.Cache == nil {
		http.Error(w, "This Strata version doesn't report its prompt cache", http.StatusNotFound)
		return
	}
	writeJSON(w, s.Cache)
}

// msParam reads a query value in unix milliseconds, or def when it is empty.
func msParam(v string, def int64) (int64, error) {
	if v == "" {
		return def, nil
	}
	return strconv.ParseInt(v, 10, 64)
}

// modelBuilds: GET /notus/api/models/{model}/builds. The model's speed on
// each server build and command, most recent first, and the arguments of
// each command. ?filter=<JSON> uses that SpeedFilter instead of the saved
// one, so the Speed tab can show a change before it is saved. ?points=1
// adds every counted request's speeds, for the Speed tab's chart.
func (a *API) modelBuilds(w http.ResponseWriter, r *http.Request) {
	f := a.SpeedFilter(r.Context())
	if q := r.URL.Query().Get("filter"); q != "" {
		f = store.DefaultSpeedFilter()
		if err := json.Unmarshal([]byte(q), &f); err != nil || !f.Valid() {
			http.Error(w, "Expected filter to be a valid speed filter", http.StatusBadRequest)
			return
		}
	}
	builds, err := a.Store.ModelBuilds(r.Context(), a.modelNames(r.PathValue("model")), f)
	if err != nil {
		a.fail(w, err)
		return
	}
	if r.URL.Query().Get("points") != "1" {
		builds.Points = nil
	}
	var hashes []string
	for _, b := range builds.Rows {
		if b.CmdHash != "" && !slices.Contains(hashes, b.CmdHash) {
			hashes = append(hashes, b.CmdHash)
		}
	}
	cmds, err := a.Store.ModelCmds(r.Context(), hashes)
	if err != nil {
		a.fail(w, err)
		return
	}
	writeJSONGzip(w, r, map[string]any{"builds": builds, "cmds": cmds})
}

// modelHistory: GET /notus/api/models/{model}/history?since=<unix ms>. One
// short entry per request of the model since then (all of them without
// since), for the model page's charts by day. Speeds use the saved speed
// filter, and muted issues are left out.
func (a *API) modelHistory(w http.ResponseWriter, r *http.Request) {
	since, err := msParam(r.URL.Query().Get("since"), 0)
	if err != nil || since < 0 {
		http.Error(w, "Expected since to be unix milliseconds", http.StatusBadRequest)
		return
	}
	mutes, err := a.issueMutes(r.Context())
	if err != nil {
		a.fail(w, err)
		return
	}
	h, err := a.Store.ModelHistory(r.Context(), a.modelNames(r.PathValue("model")), since, a.SpeedFilter(r.Context()), mutes)
	if err != nil {
		a.fail(w, err)
		return
	}
	writeJSONGzip(w, r, h)
}

// SpeedFilter is the speed_filter setting: which requests count toward
// speeds. It is the default until one is saved.
func (a *API) SpeedFilter(ctx context.Context) store.SpeedFilter {
	f := store.DefaultSpeedFilter()
	if v, err := a.Store.Setting(ctx, "speed_filter"); err == nil && v != "" {
		saved := store.DefaultSpeedFilter()
		if json.Unmarshal([]byte(v), &saved) == nil && saved.Valid() {
			f = saved
		}
	}
	if f.ExcludeClients == nil {
		f.ExcludeClients = []string{}
	}
	return f
}

// getSpeedFilter: GET /notus/api/speed-filter. The filter in use and the default.
func (a *API) getSpeedFilter(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"filter": a.SpeedFilter(r.Context()), "default": store.DefaultSpeedFilter()})
}

// putSpeedFilter: PUT /notus/api/speed-filter with a SpeedFilter.
func (a *API) putSpeedFilter(w http.ResponseWriter, r *http.Request) {
	f := store.DefaultSpeedFilter()
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&f); err != nil || !f.Valid() {
		http.Error(w, "Expected a speed filter: token counts of 0 or more, a context range whose end is after its start, and structured set to \"\", \"exclude\" or \"only\"", http.StatusBadRequest)
		return
	}
	if f.ExcludeClients == nil {
		f.ExcludeClients = []string{}
	}
	b, _ := json.Marshal(f)
	if err := a.Store.SetSetting(r.Context(), "speed_filter", string(b)); err != nil {
		a.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// unloadAll: POST /notus/api/models/unload, passed on to llama-swap.
func (a *API) unloadAll(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "POST", a.Upstream.JoinPath("api", "models", "unload").String(), nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		http.Error(w, "Can't reach llama-swap", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 300 {
		http.Error(w, "llama-swap answered "+resp.Status+": "+string(body), http.StatusBadGateway)
		return
	}
	a.unloadedByHand()
	w.WriteHeader(http.StatusNoContent)
}

// logStream: GET /notus/api/logs/stream. notus-swap's own log as plain text:
// what is kept in memory, then each new line as it is written. The same
// format as llama-swap's /logs/stream, so the Logs page reads both the same way.
func (a *API) logStream(w http.ResponseWriter, r *http.Request) {
	if a.Logs == nil {
		http.Error(w, "notus-swap log buffer unavailable", http.StatusServiceUnavailable)
		return
	}
	rc := http.NewResponseController(w)
	hist, writes, cancel := a.Logs.Subscribe()
	defer cancel()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.Write(hist)
	if rc.Flush() != nil {
		return
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case p := <-writes:
			if _, err := w.Write(p); err != nil || rc.Flush() != nil {
				return
			}
		}
	}
}

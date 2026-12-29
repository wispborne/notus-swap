// Package api serves the JSON and live-feed endpoints under /notus/api/ that
// the web UI uses.
package api

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/wispborne/notus-swap/internal/autoload"
	"github.com/wispborne/notus-swap/internal/autostart"
	"github.com/wispborne/notus-swap/internal/awake"
	"github.com/wispborne/notus-swap/internal/capture"
	"github.com/wispborne/notus-swap/internal/compress"
	"github.com/wispborne/notus-swap/internal/llamaconfig"
	"github.com/wispborne/notus-swap/internal/llamaswap"
	"github.com/wispborne/notus-swap/internal/llamaupdate"
	"github.com/wispborne/notus-swap/internal/logbuf"
	"github.com/wispborne/notus-swap/internal/metrics"
	"github.com/wispborne/notus-swap/internal/peers"
	"github.com/wispborne/notus-swap/internal/restart"
	"github.com/wispborne/notus-swap/internal/selfupdate"
	"github.com/wispborne/notus-swap/internal/service"
	"github.com/wispborne/notus-swap/internal/store"
)

type API struct {
	Store     *store.Store
	Hub       *capture.Hub
	LlamaSwap *llamaswap.Monitor
	Metrics   *metrics.Recorder
	// Perf copies llama-swap's CPU and RAM readings into samples. Nil in
	// tests.
	Perf *metrics.PerfPoller
	Config    *llamaconfig.Editor
	// ConfigHeld holds a config save until no requests are in flight.
	ConfigHeld *llamaconfig.Held
	Updater    *selfupdate.Updater
	// LlamaUpdates checks for and installs llama-swap and llama.cpp releases.
	LlamaUpdates *llamaupdate.Manager
	// Logs holds notus-swap's own recent log, for the Logs page.
	Logs *logbuf.Buffer
	// Restart shuts notus-swap down cleanly once no requests are in flight;
	// systemd or notus-swap's own supervisor starts it again.
	Restart *restart.Plan
	// PruneNow runs body retention at once (after its setting changes).
	PruneNow         func()
	RetentionDefault Retention
	// LlamaSwapService starts and stops llama-swap. Nil turns those buttons off.
	LlamaSwapService service.Controller
	// SelfRestart is what starts notus-swap again: "systemd" or "supervisor".
	SelfRestart string
	// AutoLoad loads the default model after a while with nothing loaded.
	AutoLoad *autoload.Loader
	// Awake keeps the computer from sleeping while requests are in flight.
	Awake *awake.Keeper
	// Startup is notus-swap's "Start with Windows" entry.
	Startup *autostart.Entry
	// Upstream is llama-swap's base URL, for loading and unloading models.
	Upstream *url.URL
	Log      *slog.Logger
	Version  string
	// Flags is every flag in effect, for /notus/api/debug/settings.
	Flags []Setting
	// Capture is the capturing proxy that inference requests go through.
	// Retried requests are sent through it.
	Capture http.Handler
	// ReadOnly runs queries sent to POST /notus/api/query. Nil turns that
	// endpoint off.
	ReadOnly *store.ReadOnly
	// Peers is the Servers list, and forwards calls to the other servers.
	// Nil turns it off.
	Peers *peers.Set

	colors   modelColors
	endpoints []Endpoint
}

func (a *API) Register(mux *http.ServeMux) {
	r := &router{mux: mux}
	r.handle("GET /notus/api/{$}", "This list of endpoints.", a.index)
	r.handle("GET /notus/api/health", "Whether notus-swap is up, its version, and any restart waiting.", a.health)
	r.handle("GET /notus/api/status", "Now: llama-swap's state and models, GPUs, CPU and system watts, RAM, requests in flight. Query: show_hidden (1 or 0, whether to include hidden models' colours, shapes and counts).", a.status)
	r.handle("GET /notus/api/requests", "Request history without bodies, newest first. Query: limit, before (ID, for paging), since and until (unix ms), model, state, q (search), issue, hidden (0 leaves out hidden models).", a.list)
	r.handle("GET /notus/api/requests/{id}", "One request with its request and response bodies and the parsed output. Live output while in flight.", a.get)
	r.handle("POST /notus/api/requests/{id}/cancel", "Cancel a request in flight.", a.cancel)
	r.handle("POST /notus/api/requests/{id}/retry", "Send a finished request's stored body again. Returns the new request's ID.", a.retry)
	r.handle("GET /notus/api/live", "Server-sent events: hello (requests in flight), then start, delta, progress, finish and settled.", a.live)
	r.handle("GET /notus/api/dashboard", "Hardware samples, request timings, model events and energy over a range. Query: range (15m, 1h, 6h, 24h, 7d, 30d, all).", a.dashboard)
	r.handle("GET /notus/api/settings/{key}", "Read a UI setting: dashboard_layout, hidden_models, show_hidden, retention, issue_mutes, app_title.", a.getSetting)
	r.handle("PUT /notus/api/settings/{key}", "Save a UI setting, as JSON.", a.putSetting)
	r.handle("POST /notus/api/models/{model}/load", "Load a model.", a.loadModel)
	r.handle("POST /notus/api/models/{model}/unload", "Unload a model.", a.unloadModel)
	r.handle("POST /notus/api/models/{model}/restart", "Unload a model and load it again.", a.restartModel)
	r.handle("POST /notus/api/query", `Read-only SQL on the database. Body: {"sql": "SELECT ..."}.`, a.query)
	a.registerConfig(r)
	a.registerSystem(r)
	a.registerUpdateSource(r)
	a.registerLlamaUpdates(r)
	a.registerModels(r)
	a.registerAutoLoad(r)
	a.registerKeepAwake(r)
	a.registerStartup(r)
	a.registerDebug(r)
	a.registerPeers(r)
	m := a.mcpHandler()
	r.handle("POST /notus/mcp", "MCP server (Streamable HTTP) with read-only tools over this data, for AI agents.", m.ServeHTTP)
	mux.Handle("/notus/mcp", m) // other methods: the MCP library answers 405
	a.endpoints = r.endpoints
}

// Summary is one request without its bodies. Times are unix milliseconds.
type Summary struct {
	ID                 int64    `json:"id"`
	StartedAt          int64    `json:"started_at"`
	FirstByteAt        *int64   `json:"first_byte_at"`
	FirstTokenAt       *int64   `json:"first_token_at"`
	FinishedAt         *int64   `json:"finished_at"`
	Method             string   `json:"method"`
	Path               string   `json:"path"`
	Model              string   `json:"model"`
	// ModelID is the model that answered, when Model is an alias. Empty
	// when it is Model itself or isn't known yet.
	ModelID            string   `json:"model_id,omitempty"`
	Streaming          bool     `json:"streaming"`
	State              string   `json:"state"`
	StatusCode         *int     `json:"status_code"`
	Error              *string  `json:"error"`
	PromptTokens       *int64   `json:"prompt_tokens"`
	CompletionTokens   *int64   `json:"completion_tokens"`
	CachedTokens       *int64   `json:"cached_tokens"`
	PromptMs           *float64 `json:"prompt_ms"`
	PredictedMs        *float64 `json:"predicted_ms"`
	PromptPerSecond    *float64 `json:"prompt_per_second"`
	PredictedPerSecond *float64 `json:"predicted_per_second"`
	// DraftN is how many tokens speculative decoding drafted, and
	// DraftAccepted how many the model kept. Nil when the server didn't say.
	DraftN        *int64   `json:"draft_n"`
	DraftAccepted *int64   `json:"draft_accepted"`
	EnergyJ       *float64 `json:"energy_j"`
	// ServerStats is what the server reported about the request that its
	// answer doesn't say (capture.ServerStats), or null. Only Strata gives it.
	ServerStats json.RawMessage `json:"server_stats"`
	// QueuedMs is how long the request waited while the server worked on
	// other requests. Nil for requests stored before it was measured.
	QueuedMs *int64 `json:"queued_ms"`
	// OverlapMs is how long the server worked on the request while it also
	// worked on others, and OverlapN how many others. Nil for older requests.
	OverlapMs     *int64 `json:"overlap_ms"`
	OverlapN      *int64 `json:"overlap_n"`
	RequestBytes  int64  `json:"request_bytes"`
	ResponseBytes int64  `json:"response_bytes"`
	Preview       string `json:"preview"` // the start of the last user message
	// PreviewEnd is the end of the last user message, and LastPreview the
	// start of the last message of any kind. Empty for older requests whose
	// bodies were deleted before these were kept.
	PreviewEnd   string  `json:"preview_end"`
	LastPreview  string  `json:"last_preview"`
	HasBodies    bool    `json:"has_bodies"`
	FinishReason *string `json:"finish_reason"`
	NCtx         *int64  `json:"n_ctx"` // the model's context size per slot, when known
	Build        *string `json:"build"` // the server's build, from system_fingerprint
	// Tags is a list of capture.Tag, or null if the request has not been tagged.
	Tags json.RawMessage `json:"tags"`
	// Issues lists the kinds of issue found in the output, leaving out muted ones.
	Issues []string `json:"issues"`
	// RetryOf is the request this one was sent again from, or null.
	RetryOf *int64 `json:"retry_of"`
	// ClientIP and UserAgent say where the request came from, or null for
	// requests stored before they were kept.
	ClientIP  *string `json:"client_ip"`
	UserAgent *string `json:"user_agent"`
}

func summary(r *store.Record) Summary {
	ms := func(t *time.Time) *int64 {
		if t == nil {
			return nil
		}
		v := t.UnixMilli()
		return &v
	}
	var tags, server json.RawMessage
	if r.Tags != nil {
		tags = json.RawMessage(*r.Tags)
	}
	if r.ServerStats != nil {
		server = json.RawMessage(*r.ServerStats)
	}
	return Summary{
		Tags: tags, ID: r.ID, StartedAt: r.StartedAt.UnixMilli(), FirstByteAt: ms(r.FirstByteAt),
		FirstTokenAt: ms(r.FirstTokenAt), FinishedAt: ms(r.FinishedAt), Method: r.Method, Path: r.Path,
		Model: r.Model, ModelID: aliasModel(r), Streaming: r.Streaming, State: r.State, StatusCode: r.StatusCode, Error: r.Error,
		PromptTokens: r.PromptTokens, CompletionTokens: r.CompletionTokens, CachedTokens: r.CachedTokens, PromptMs: r.PromptMs,
		PredictedMs: r.PredictedMs, PromptPerSecond: r.PromptPerSecond, PredictedPerSecond: r.PredictedPerSecond,
		DraftN: r.DraftN, DraftAccepted: r.DraftAccepted, ServerStats: server,
		EnergyJ: r.EnergyJ, QueuedMs: r.QueuedMs, OverlapMs: r.OverlapMs, OverlapN: r.OverlapN, RequestBytes: r.RequestBytes, ResponseBytes: r.ResponseBytes, Preview: r.Preview,
		PreviewEnd: r.PreviewEnd, LastPreview: r.LastPreview, HasBodies: r.HasBodies,
		FinishReason: r.FinishReason, NCtx: r.NCtx, Build: r.Build, Issues: r.Issues, RetryOf: r.RetryOf,
		ClientIP: r.ClientIP, UserAgent: r.UserAgent,
	}
}

// health: GET /notus/api/health. "restarting" is set while a restart waits
// for requests to finish; the Settings page uses it to tell the old process
// from the new one. Other servers read server_id, peer_api, name and now
// (unix ms) to tell which notus-swap answers and how far its clock is off.
func (a *API) health(w http.ResponseWriter, r *http.Request) {
	h := map[string]any{"ok": true, "version": a.Version, "peer_api": peers.APIVersion, "name": a.appTitle(r.Context()), "now": time.Now().UnixMilli()}
	if a.Peers != nil {
		h["server_id"] = a.Peers.SelfID
	}
	if used := a.paletteUsed(r.Context()); used != nil {
		h["palette_used"] = used
	}
	if p := a.pendingRestart(); p != nil {
		h["restarting"] = p
	}
	writeJSON(w, h)
}

// list: GET /notus/api/requests?before=ID&limit=N&since=MS&until=MS&model=M&state=S&q=TEXT&issue=KIND&hidden=0
// since and until are unix milliseconds and limit the start time.
// issue=any keeps requests with any issue. model=M keeps requests that used
// the model's ID or any of its aliases. hidden=0 leaves out hidden models, and
// hidden=auto does so only while they are hidden. The first page (no "before") also
// lists every model seen by ID, for the filter.
func (a *API) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	before, _ := strconv.ParseInt(q.Get("before"), 10, 64)
	limit, _ := strconv.Atoi(q.Get("limit"))
	mutes, err := a.issueMutes(r.Context())
	if err != nil {
		a.fail(w, err)
		return
	}
	o := store.ListOptions{BeforeID: before, Limit: limit, State: q.Get("state"), Search: q.Get("q"), Issue: q.Get("issue"), Mutes: mutes}
	if ms, err := strconv.ParseInt(q.Get("since"), 10, 64); err == nil {
		o.Since = time.UnixMilli(ms)
	}
	if ms, err := strconv.ParseInt(q.Get("until"), 10, 64); err == nil {
		o.Until = time.UnixMilli(ms)
	}
	if m := q.Get("model"); m != "" {
		o.Models = a.modelNames(m)
	}
	if h := q.Get("hidden"); h == "0" || h == "auto" {
		if p := a.privacy(r.Context()); h == "0" || !p.ShowHidden {
			for _, m := range p.HiddenModels {
				o.NotModels = append(o.NotModels, a.modelNames(m)...)
			}
		}
	}
	recs, err := a.Store.List(r.Context(), o)
	if err != nil {
		a.fail(w, err)
		return
	}
	out := struct {
		Requests []Summary `json:"requests"`
		Models   []string  `json:"models,omitempty"`
	}{Requests: make([]Summary, len(recs))}
	for i := range recs {
		out.Requests[i] = summary(&recs[i])
	}
	if before == 0 {
		names, err := a.Store.Models(r.Context())
		if err != nil {
			a.fail(w, err)
			return
		}
		out.Models = a.modelIDs(names)
		a.assignColors(r.Context(), nil, out.Models)
	}
	writeJSONGzip(w, r, out)
}

// Detail is one request with its bodies.
type Detail struct {
	Summary
	// Request is the request body as JSON, or a JSON string if it isn't JSON.
	Request json.RawMessage `json:"request"`
	// ResponseRaw is the response body as sent, for the raw view.
	ResponseRaw string         `json:"response_raw"`
	Response    capture.Parsed `json:"response"`
	Truncated   bool           `json:"truncated"`
	// Live is set while the request is in flight. Response then holds the
	// output so far, and Chunks counts it.
	Live   bool `json:"live"`
	Chunks int  `json:"chunks,omitempty"`
	// IssueDetails is every issue found, muted ones included and marked.
	IssueDetails []IssueOut `json:"issue_details"`
}

// IssueOut is one issue found in a request's output.
type IssueOut struct {
	store.Issue
	Muted bool `json:"muted"`
}

// get: GET /notus/api/requests/{id}. With ?summary=1 it answers only the
// row the Requests list shows, without the bodies, which can be many MB.
func (a *API) get(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "Invalid request ID", http.StatusBadRequest)
		return
	}
	brief := r.URL.Query().Get("summary") == "1"
	get := a.Store.Get
	if brief {
		get = a.Store.GetSummary
	}
	rec, err := get(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, "Request not found", http.StatusNotFound)
		return
	}
	if err != nil {
		a.fail(w, err)
		return
	}
	d := Detail{Summary: summary(rec), Truncated: rec.Truncated, Request: asJSON(rec.RequestBody)}
	issues, err := a.Store.Issues(r.Context(), id)
	if err != nil {
		a.fail(w, err)
		return
	}
	mutes, err := a.issueMutes(r.Context())
	if err != nil {
		a.fail(w, err)
		return
	}
	d.Issues, d.IssueDetails = []string{}, []IssueOut{}
	for _, is := range issues {
		muted := slices.Contains(mutes, store.IssueMute{Kind: is.Kind, Model: rec.Served()})
		d.IssueDetails = append(d.IssueDetails, IssueOut{Issue: is, Muted: muted})
		if !muted {
			d.Issues = append(d.Issues, is.Kind)
		}
	}
	if brief {
		writeJSON(w, d.Summary)
		return
	}
	if f, ok := a.Hub.Get(id); ok && rec.State == store.StateInFlight {
		d.Live, d.Response, d.Chunks = true, f.Output, f.Chunks
		if f.FirstTokenAt != 0 {
			d.FirstTokenAt = &f.FirstTokenAt
		}
	} else {
		d.ResponseRaw = string(rec.ResponseBody)
		d.Response = capture.ParseStored(rec.ResponseBody)
	}
	writeJSON(w, d)
}

// cancel: POST /notus/api/requests/{id}/cancel ends a request in flight. Its
// client gets an error, or a stream that stops.
func (a *API) cancel(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "Invalid request ID", http.StatusBadRequest)
		return
	}
	if !a.Hub.Cancel(id) {
		http.Error(w, "That request is not in flight", http.StatusConflict)
		return
	}
	a.Log.Info("request cancelled from the web UI", "id", id)
	w.WriteHeader(http.StatusNoContent)
}

// retry: POST /notus/api/requests/{id}/retry sends a finished request's
// stored body again. The new request is captured like any other, and its ID
// is returned as {"id": N}.
func (a *API) retry(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "Invalid request ID", http.StatusBadRequest)
		return
	}
	rec, err := a.Store.Get(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, "Request not found", http.StatusNotFound)
		return
	}
	if err != nil {
		a.fail(w, err)
		return
	}
	switch {
	case rec.State == store.StateInFlight:
		http.Error(w, "That request is still in flight", http.StatusConflict)
		return
	case !rec.HasBodies:
		http.Error(w, "That request's body has been deleted by retention", http.StatusGone)
		return
	case int64(len(rec.RequestBody)) < rec.RequestBytes:
		http.Error(w, "That request's body was too large to store in full", http.StatusConflict)
		return
	}
	newID, err := capture.Retry(a.Capture, rec.Method, rec.Path, rec.RequestBody, id)
	if err != nil {
		a.fail(w, err)
		return
	}
	a.Log.Info("request retried from the web UI", "id", id, "new_id", newID)
	writeJSON(w, map[string]int64{"id": newID})
}

// live: GET /notus/api/live, a server-sent event stream. The first event,
// "hello", lists the requests in flight with their output so far. After that
// each event is a capture.Event (start, delta, finish).
//
// With ?all=1 it also passes on the live feed of every other server in the
// Servers list, each event with a "server" field (peers.Follow). A call that
// came through another server only gets this server's own events.
func (a *API) live(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	events, inFlight, cancel := a.Hub.Subscribe()
	defer cancel()
	var others chan []byte
	if r.URL.Query().Get("all") == "1" && a.Peers != nil && r.Header.Get(peers.ViaHeader) == "" {
		others = make(chan []byte, 256)
		go a.Peers.Follow(r.Context(), others)
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	if inFlight == nil {
		inFlight = []capture.Flight{}
	}
	if !sendEvent(w, rc, map[string]any{"type": "hello", "in_flight": inFlight}) {
		return
	}
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case e, ok := <-events:
			if !ok {
				return // fell behind; the browser reconnects and gets a fresh hello
			}
			if !sendEvent(w, rc, e) {
				return
			}
		case b := <-others:
			if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil || rc.Flush() != nil {
				return
			}
		case <-ping.C:
			// A named event, so the browser can see it and tell a quiet feed
			// from a dead one. Browsers drop events with no data. The data
			// isn't a JSON object, so peers.Follow skips it.
			if _, err := w.Write([]byte("event: ping\ndata: ping\n\n")); err != nil || rc.Flush() != nil {
				return
			}
		}
	}
}

func sendEvent(w http.ResponseWriter, rc *http.ResponseController, v any) bool {
	b, err := json.Marshal(v)
	if err != nil {
		return false
	}
	if _, err := w.Write(append(append([]byte("data: "), b...), '\n', '\n')); err != nil {
		return false
	}
	return rc.Flush() == nil
}

func asJSON(b []byte) json.RawMessage {
	if len(b) > 0 && json.Valid(b) {
		return b
	}
	s, _ := json.Marshal(string(b))
	return s
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

// writeJSONGzip is writeJSON, compressed when the client accepts gzip. The
// Dashboard's answer is up to several MB of JSON, and the Requests list
// about 100 kB; both shrink about tenfold. Only for answers sent whole:
// never for streams.
func writeJSONGzip(w http.ResponseWriter, r *http.Request, v any) {
	w.Header().Set("Vary", "Accept-Encoding")
	if !compress.AcceptsGzip(r) {
		writeJSON(w, v)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Encoding", "gzip")
	// BestSpeed compresses JSON nearly as well as the default level, in a
	// fraction of the time.
	gz, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
	json.NewEncoder(gz).Encode(v)
	gz.Close()
}

func (a *API) fail(w http.ResponseWriter, err error) {
	a.Log.Error("api", "err", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}

// aliasModel is Summary.ModelID: the model that answered r, when r named it
// by an alias.
func aliasModel(r *store.Record) string {
	if r.ModelID == r.Model {
		return ""
	}
	return r.ModelID
}

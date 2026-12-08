package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/wispborne/notus-swap/internal/store"
)

func TestModelEventsInSpan(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	a := &API{Store: st, Log: log}
	mux := http.NewServeMux()
	a.Register(mux)

	load := int64(4000)
	for _, e := range []store.ModelEvent{
		{At: 1000, Model: "a", From: "stopped", To: "starting"},
		{At: 5000, Model: "a", From: "starting", To: "ready", LoadMs: &load},
		{At: 9000, Model: "a", From: "ready", To: "stopped"},
	} {
		if err := st.AddModelEvent(ctx, e); err != nil {
			t.Fatal(err)
		}
	}

	get := func(query string) (int, []store.ModelEvent) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", "/notus/api/model-events"+query, nil))
		var evs []store.ModelEvent
		if rec.Code == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &evs); err != nil {
				t.Fatal(err)
			}
		}
		return rec.Code, evs
	}

	if code, evs := get("?since=2000&until=9000"); code != http.StatusOK || len(evs) != 2 || evs[0].To != "ready" || evs[0].LoadMs == nil || *evs[0].LoadMs != 4000 {
		t.Errorf("span 2000-9000: %d %+v, want the ready and stopped events", code, evs)
	}
	if code, evs := get(""); code != http.StatusOK || len(evs) != 3 {
		t.Errorf("no span: %d %d events, want all 3", code, len(evs))
	}
	if code, _ := get("?since=soon"); code != http.StatusBadRequest {
		t.Errorf("bad since: %d, want 400", code)
	}
}

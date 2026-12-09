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
	"time"

	"github.com/wispborne/notus-swap/internal/store"
)

func TestModelHistoryRoute(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a := &API{Store: st, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	mux := http.NewServeMux()
	a.Register(mux)

	for i, kind := range []string{"cut_off", "token_limit"} {
		id, err := st.Begin(ctx, store.Begin{StartedAt: time.UnixMilli(int64(1000 * (i + 1))), Method: "POST", Path: "/v1/x", Model: "a"})
		if err != nil {
			t.Fatal(err)
		}
		if err := st.Finish(ctx, id, store.Finish{FinishedAt: time.UnixMilli(5000), State: store.StateDone, Build: "b1",
			Issues: []store.Issue{{Kind: kind, Level: "warning"}}}); err != nil {
			t.Fatal(err)
		}
	}
	// The saved mute applies.
	if err := st.SetSetting(ctx, "issue_mutes", `[{"kind":"token_limit","model":"a"}]`); err != nil {
		t.Fatal(err)
	}

	get := func(query string) (int, store.History) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", "/notus/api/models/a/history"+query, nil))
		var h store.History
		if rec.Code == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &h); err != nil {
				t.Fatal(err)
			}
		}
		return rec.Code, h
	}
	if code, h := get(""); code != http.StatusOK || len(h.Requests) != 2 || len(h.Builds) != 1 ||
		len(h.Requests[0].Issues) != 1 || h.Requests[1].Issues != nil {
		t.Errorf("all: %d %+v", code, h)
	}
	if code, h := get("?since=2000"); code != http.StatusOK || len(h.Requests) != 1 {
		t.Errorf("since 2000: %d %+v", code, h)
	}
	if code, _ := get("?since=soon"); code != http.StatusBadRequest {
		t.Errorf("bad since: %d, want 400", code)
	}
}

package llamaswap

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestFetchPerf(t *testing.T) {
	answer := func(w http.ResponseWriter, r *http.Request) {}
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/performance" {
			http.NotFound(w, r)
			return
		}
		query = r.URL.RawQuery
		answer(w, r)
	}))
	defer srv.Close()
	base, _ := url.Parse(srv.URL)
	m := NewMonitor(base)
	ctx := context.Background()

	answer = func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"enabled":true,"now":5000,"devices":[{"id":"cpu:0","kind":"cpu","index":0,"name":"core 0"}],
			"series":[{"device":"cpu:0","metric":"cpu.util","unit":"percent","source":"sysmon","t":[1000,6000],"v":[12.5,99]}]}`))
	}
	p, err := m.FetchPerf(ctx, time.UnixMilli(1234))
	if err != nil || query != "after=1234" || len(p.Series) != 1 || p.Series[0].Device != "cpu:0" || p.Series[0].V[1] != 99 || p.Now != 5000 {
		t.Fatalf("perf %+v query %q err %v", p, query, err)
	}
	if _, err := m.FetchPerf(ctx, time.Time{}); err != nil || query != "" {
		t.Errorf("a zero after should ask for everything: query %q err %v", query, err)
	}

	answer = func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte(`{"enabled":false}` + "\n"))
	}
	if _, err := m.FetchPerf(ctx, time.Time{}); !errors.Is(err, ErrPerfOff) {
		t.Errorf("turned off: %v", err)
	}
	answer = func(w http.ResponseWriter, r *http.Request) { http.Error(w, "monitor failed", http.StatusServiceUnavailable) }
	if _, err := m.FetchPerf(ctx, time.Time{}); err == nil || errors.Is(err, ErrPerfOff) {
		t.Errorf("a failed read is not turned off: %v", err)
	}
	answer = func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }
	if _, err := m.FetchPerf(ctx, time.Time{}); !errors.Is(err, ErrPerfMissing) {
		t.Errorf("too old: %v", err)
	}
}

package store

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestModelHistory(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	start := time.UnixMilli(1_000_000)
	type req struct {
		model, modelID, state, build, ua string
		output                           int64
		issues                           []Issue
	}
	add := func(at int, q req) int64 {
		id, err := st.Begin(ctx, Begin{StartedAt: start.Add(time.Duration(at) * time.Second), Method: "POST", Path: "/v1/x",
			Model: q.model, ModelID: q.modelID, UserAgent: q.ua})
		if err != nil {
			t.Fatal(err)
		}
		if q.state == StateInFlight {
			return id
		}
		pt, cached, promptPS, gen, energy := int64(3100), int64(100), 1000.0, 40.0, 12.5
		f := Finish{FinishedAt: start, State: q.state, Build: q.build, PromptTokens: &pt, CachedTokens: &cached,
			PromptPerSecond: &promptPS, PredictedPerSecond: &gen, EnergyJ: &energy, Issues: q.issues}
		if q.output >= 0 {
			f.CompletionTokens = &q.output
		}
		if err := st.Finish(ctx, id, f); err != nil {
			t.Fatal(err)
		}
		return id
	}
	warn := func(kind string) Issue { return Issue{Kind: kind, Level: "warning"} }

	add(1, req{model: "a", state: StateDone, build: "b1", ua: "curl/8.5.0", output: 200}) // before since
	id2 := add(2, req{model: "a", state: StateDone, build: "b1", ua: "curl/8.5.0", output: 200})
	id3 := add(3, req{model: "alias", modelID: "a", state: StateDone, build: "b2", output: 20}) // too short for output speed
	id4 := add(4, req{model: "a", state: StateFailed, build: "b2", output: -1,
		issues: []Issue{warn("cut_off"), warn("token_limit"), {Kind: "context_near_full", Level: "info"}}})
	id5 := add(5, req{model: "a", state: StateCancelled, build: "b1", output: 200})
	add(6, req{model: "a", state: StateInFlight})                                // in flight: left out
	add(7, req{model: "other", state: StateDone, build: "b1", output: 200})      // another model: left out
	add(8, req{model: "alias", modelID: "other", state: StateDone, output: 200}) // the alias, answered by another model

	since := start.Add(2 * time.Second).UnixMilli()
	mutes := []IssueMute{{Kind: "token_limit", Model: "a"}, {Kind: "cut_off", Model: "other"}}
	h, err := st.ModelHistory(ctx, []string{"a", "alias"}, since, DefaultSpeedFilter(), mutes)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(h.Builds) != "[{b1 } {b2 }]" {
		t.Errorf("builds %v", h.Builds)
	}
	if len(h.Requests) != 4 {
		t.Fatalf("got %d requests: %+v", len(h.Requests), h.Requests)
	}
	for i, want := range []struct {
		id            int64
		state, client string
		b             int
		gen, issues   bool
		output        bool
	}{
		{id2, StateDone, "curl", 0, true, false, true},
		{id3, StateDone, "", 1, false, false, true},
		{id4, StateFailed, "", 1, false, true, false},
		{id5, StateCancelled, "", 0, false, false, true},
	} {
		e := h.Requests[i]
		if e.ID != want.id || e.State != want.state || e.Client != want.client || e.B != want.b {
			t.Errorf("request %d: %+v", i, e)
		}
		if (e.Gen != nil) != want.gen || (e.Output != nil) != want.output {
			t.Errorf("request %d: gen %v output %v", i, e.Gen, e.Output)
		}
		// Only finished requests count toward prompt speed.
		if (e.PromptPS != nil) != (want.state == StateDone) {
			t.Errorf("request %d: prompt speed %v", i, e.PromptPS)
		}
		if e.Prompt == nil || *e.Prompt != 3100 || e.Cached != 100 || e.EnergyJ == nil || *e.EnergyJ != 12.5 {
			t.Errorf("request %d: prompt %v cached %d energy %v", i, e.Prompt, e.Cached, e.EnergyJ)
		}
		if (e.Issues != nil) != want.issues {
			t.Errorf("request %d: issues %v", i, e.Issues)
		}
	}
	// The muted warning and the info-level issue are left out.
	if fmt.Sprint(h.Requests[2].Issues) != "[cut_off]" {
		t.Errorf("issues %v, want [cut_off]", h.Requests[2].Issues)
	}

	// Without since, every request is listed, and without mutes every warning.
	h, err = st.ModelHistory(ctx, []string{"a", "alias"}, 0, DefaultSpeedFilter(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Requests) != 5 || len(h.Requests[3].Issues) != 2 {
		t.Errorf("without since or mutes: %+v", h.Requests)
	}

	// A filter that leaves out curl leaves out its speeds, not its request.
	f := DefaultSpeedFilter()
	f.ExcludeClients = []string{"curl"}
	h, err = st.ModelHistory(ctx, []string{"a"}, since, f, nil)
	if err != nil {
		t.Fatal(err)
	}
	if e := h.Requests[0]; e.ID != id2 || e.Gen != nil || e.PromptPS != nil {
		t.Errorf("curl left out of speeds: %+v", e)
	}
}

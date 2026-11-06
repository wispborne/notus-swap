package store

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// The alias "agent" named the model "old" first, and names "new" now. Its
// older requests stay with the model that answered them.
func TestFillModelIDs(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	base := time.UnixMilli(1_000_000_000)
	at := func(s int) time.Time { return base.Add(time.Duration(s) * time.Second) }
	event := func(s int, model, to string) {
		if err := st.AddModelEvent(ctx, ModelEvent{At: at(s).UnixMilli(), Model: model, From: "x", To: to}); err != nil {
			t.Fatal(err)
		}
	}
	event(0, "old", "starting")
	event(1, "old", "ready")
	event(100, "old", "stopped")
	event(50, "other", "ready")
	event(300, "other", "stopped")
	event(200, "new", "starting")
	event(201, "new", "ready")

	add := func(model, modelID, cmd string, from, to int) int64 {
		id, err := st.Begin(ctx, Begin{StartedAt: at(from), Method: "POST", Path: "/v1/x", Model: model, ModelID: modelID})
		if err != nil {
			t.Fatal(err)
		}
		gen, ct := 50.0, int64(500)
		if err := st.Finish(ctx, id, Finish{FinishedAt: at(to), State: StateDone, CmdHash: cmd, Build: "b1",
			CompletionTokens: &ct, PredictedPerSecond: &gen}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	want := map[int64]string{
		add("agent", "", "h-old", 10, 20): "old",   // the only model loaded
		add("agent", "", "h-old", 60, 70): "old",   // two loaded; its command went to "old"
		add("agent", "", "", 250, 260):    "new",   // two loaded; one is the alias's model now
		add("agent", "", "", 400, 410):    "new",   // the only model loaded
		add("other", "", "", 10, 20):      "other", // not an alias: kept as it is
		add("agent", "", "", 70, 80):      "other", // two loaded, neither the alias's now: the latest to load
		add("agent", "", "", -50, -40):    "new",   // before any events (none loaded): the alias's model now
		add("agent", "new", "", 60, 70):   "new",   // known when it arrived
		add("", "", "", 10, 20):           "",      // no model
	}
	// Requests whose model was known when they arrived, and the one with no
	// model, are left as they are.
	if n, err := st.FillModelIDs(ctx, map[string]string{"agent": "new"}); err != nil || n != len(want)-2 {
		t.Fatalf("filled %d, err %v", n, err)
	}
	for id, model := range want {
		r, err := st.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if r.ModelID != model {
			t.Errorf("request %d (%s at %s): model %q, want %q", id, r.Model, r.StartedAt.Sub(base), r.ModelID, model)
		}
	}
	if n, err := st.FillModelIDs(ctx, map[string]string{"agent": "new"}); err != nil || n != 0 {
		t.Fatalf("second run filled %d, err %v", n, err)
	}

	// The model's ID and its aliases now find only the requests it answered.
	recs, err := st.List(ctx, ListOptions{Models: []string{"new", "agent"}})
	if err != nil {
		t.Fatal(err)
	}
	var got []int64
	for _, r := range recs {
		got = append(got, r.ID)
	}
	var wantNew []int64
	for id, m := range want {
		if m == "new" {
			wantNew = append(wantNew, id)
		}
	}
	slices.Sort(got)
	slices.Sort(wantNew)
	if fmt.Sprint(got) != fmt.Sprint(wantNew) {
		t.Errorf("listed %v, want %v", got, wantNew)
	}
	builds, err := st.ModelBuilds(ctx, []string{"new", "agent"}, DefaultSpeedFilter())
	if err != nil {
		t.Fatal(err)
	}
	if builds.Requests != len(wantNew) {
		t.Errorf("builds counted %d requests, want %d", builds.Requests, len(wantNew))
	}
	stats, err := st.ModelStats(ctx, DefaultSpeedFilter(), func(m string) string { return m })
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int64{}
	for _, s := range stats {
		counts[s.Model] = s.Requests
	}
	if fmt.Sprint(counts) != "map[new:4 old:2 other:2]" {
		t.Errorf("stats %v", counts)
	}
}

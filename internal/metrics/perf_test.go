package metrics

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/wispborne/notus-swap/internal/gpu"
	"github.com/wispborne/notus-swap/internal/llamaswap"
	"github.com/wispborne/notus-swap/internal/store"
)

func TestPerfRows(t *testing.T) {
	perf := llamaswap.Perf{Series: []llamaswap.PerfSeries{
		{Device: "cpu:3", Metric: "cpu.util", T: []int64{10_000, 15_000}, V: []float64{20, 100}},
		{Device: "system", Metric: "mem.used", T: []int64{10_200}, V: []float64{26e9}},
		{Device: "system", Metric: "mem.total", T: []int64{10_200}, V: []float64{32e9}},
		{Device: "system", Metric: "load.1m", T: []int64{10_200}, V: []float64{12}},
		{Device: "pci:0000:03:00.0", Metric: "gpu.fan", T: []int64{10_500}, V: []float64{44}},
		{Device: "pci:0000:03:00.0", Metric: "gpu.mem.temp", T: []int64{10_500}, V: []float64{78}},
		{Device: "pci:0000:7a:00.0", Metric: "gpu.fan", T: []int64{10_500}, V: []float64{30}},
		{Device: "pci:0000:99:00.0", Metric: "gpu.fan", T: []int64{10_500}, V: []float64{50}}, // not one of ours
		{Device: "net:eth0", Metric: "net.recv", T: []int64{10_500}, V: []float64{1}},
	}}
	gpus := gpuSources([]gpu.Reading{{PCI: "0000:03:00.0"}, {PCI: "0000:7a:00.0", Integrated: true}, {Card: "card9"}})
	rows, newest := perfRows(perf, gpus)
	if !newest.Equal(time.UnixMilli(15_000)) {
		t.Errorf("newest %v", newest)
	}
	if len(rows) != 2 || len(rows[15]) != 1 || rows[15][0].Source != "core:3" || *rows[15][0].Busy != 100 {
		t.Fatalf("rows %+v", rows)
	}
	by := map[string]store.Sample{}
	for _, r := range rows[10] {
		by[r.Source] = r
	}
	if len(by) != 5 {
		t.Errorf("sources at 10 s: %+v", by)
	}
	if r := by["core:3"]; r.Kind != "core" || *r.Busy != 20 {
		t.Errorf("core %+v", r)
	}
	if r := by["cpu"]; r.Kind != "cpu" || *r.Load != 12 || r.Watts != nil {
		t.Errorf("load average %+v", r)
	}
	if r := by["ram"]; r.Kind != "ram" || *r.MemUsed != 26e9 || *r.MemTotal != 32e9 || r.MemFree != nil {
		t.Errorf("ram %+v", r)
	}
	if r := by["gpu:0000:03:00.0"]; r.Kind != "gpu" || *r.Fan != 44 || *r.MemTempC != 78 || r.Watts != nil {
		t.Errorf("gpu %+v", r)
	}
	if r := by["igpu:0000:7a:00.0"]; r.Kind != "igpu" || *r.Fan != 30 {
		t.Errorf("igpu %+v", r)
	}
}

// The poller fills in fan speed on a GPU's row without clearing notus-swap's
// own readings, and the other way round.
func TestPerfKeepsOwnReadings(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	at := time.Unix(1_800_000_000, 0)
	w, fan, w2 := 200.0, 44.0, 210.0
	if err := st.InsertSamples(ctx, at, []store.Sample{{Source: "gpu:a", Kind: "gpu", Watts: &w}}); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertSamples(ctx, at, []store.Sample{{Source: "gpu:a", Kind: "gpu", Fan: &fan}}); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertSamples(ctx, at, []store.Sample{{Source: "gpu:a", Kind: "gpu", Watts: &w2}}); err != nil {
		t.Fatal(err)
	}
	pts, _, err := st.Series(ctx, at, at, at, 1)
	if err != nil || len(pts) != 1 || *pts[0].Watts != 210 || pts[0].Fan == nil || *pts[0].Fan != 44 {
		t.Fatalf("points %+v err %v", pts, err)
	}
}

// Each poll asks for the last 30 s again. Only readings it hasn't seen are
// stored, and the CPU's use is the average of the newest ones.
func TestPerfStoresEachReadingOnce(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p := &PerfPoller{Store: st, GPUs: func() []gpu.Reading { return nil }}
	perf := llamaswap.Perf{Series: []llamaswap.PerfSeries{
		{Device: "cpu:0", Metric: "cpu.util", T: []int64{10_000, 15_000}, V: []float64{20, 100}},
		{Device: "cpu:1", Metric: "cpu.util", T: []int64{10_000, 15_000}, V: []float64{20, 50}},
		{Device: "system", Metric: "load.1m", T: []int64{15_000}, V: []float64{7}},
	}}
	if left := newReadings(perf, map[string]int64{"cpu:0 cpu.util": 10_000, "cpu:1 cpu.util": 15_000}); len(left.Series) != 2 ||
		len(left.Series[0].T) != 1 || left.Series[0].T[0] != 15_000 || left.Series[1].Metric != "load.1m" {
		t.Errorf("new readings %+v", left.Series)
	}
	if _, err := p.store(ctx, perf); err != nil {
		t.Fatal(err)
	}
	if left := newReadings(perf, p.seen); len(left.Series) != 0 {
		t.Errorf("stored twice: %+v", left.Series)
	}
	use := p.Latest(time.Unix(20, 0))
	if use.Busy == nil || *use.Busy != 75 || *use.Peak != 100 || use.Load == nil || *use.Load != 7 {
		t.Errorf("use %+v", use)
	}
	if use := p.Latest(time.Unix(200, 0)); use.Busy != nil {
		t.Errorf("old readings still shown: %v", *use.Busy)
	}
}

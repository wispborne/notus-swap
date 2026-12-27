package llamaswap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// Perf is llama-swap's GET /api/performance: its performance monitor's
// readings from the last hour, one series per device and metric. llama-swap
// v278 added it.
type Perf struct {
	Now     int64        `json:"now"` // llama-swap's clock, unix ms
	Devices []PerfDevice `json:"devices"`
	Series  []PerfSeries `json:"series"`
}

// PerfDevice is something llama-swap reads from. ID is "system" for RAM and
// swap, "cpu:<n>" for a CPU core, "net:<name>" for a network interface, and
// "pci:<address>" for a GPU it knows the PCI address of.
type PerfDevice struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"` // system, cpu, net, gpu
	Index int    `json:"index"`
	Name  string `json:"name"`
}

// PerfSeries is one metric of one device. T is unix ms, and V the value at
// that time. Metric names include "cpu.util" (percent), "mem.used",
// "mem.free", "mem.total", "swap.used", "swap.total" (bytes), "gpu.fan"
// (percent), "gpu.mem.temp" (°C) and, except on Windows, "load.1m".
type PerfSeries struct {
	Device string    `json:"device"`
	Metric string    `json:"metric"`
	Unit   string    `json:"unit"`
	T      []int64   `json:"t"`
	V      []float64 `json:"v"`
}

// Why FetchPerf found no readings.
var (
	// ErrPerfMissing: this llama-swap has no /api/performance (before v278).
	ErrPerfMissing = errors.New("llama-swap v278 or later is needed for CPU and RAM readings")
	// ErrPerfOff: llama-swap's config sets performance.disabled.
	ErrPerfOff = errors.New("llama-swap's performance monitor is turned off (performance.disabled in its config)")
)

// FetchPerf reads llama-swap's performance history newer than after. A zero
// after reads all of it.
func (m *Monitor) FetchPerf(ctx context.Context, after time.Time) (Perf, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	u := m.base.JoinPath("api", "performance")
	if !after.IsZero() {
		u.RawQuery = "after=" + strconv.FormatInt(after.UnixMilli(), 10)
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	resp, err := m.client.Do(req)
	if err != nil {
		return Perf{}, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return Perf{}, ErrPerfMissing
	case http.StatusServiceUnavailable:
		// Also sent when the monitor fails to read; only {"enabled": false}
		// means it is turned off.
		var x struct {
			Enabled *bool `json:"enabled"`
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if json.Unmarshal(body, &x) == nil && x.Enabled != nil && !*x.Enabled {
			return Perf{}, ErrPerfOff
		}
		return Perf{}, fmt.Errorf("/api/performance returned HTTP 503: %s", body)
	default:
		return Perf{}, fmt.Errorf("/api/performance returned HTTP %d", resp.StatusCode)
	}
	var p Perf
	if err := json.NewDecoder(resp.Body).Decode(&p); err != nil {
		return Perf{}, fmt.Errorf("reading /api/performance: %w", err)
	}
	return p, nil
}

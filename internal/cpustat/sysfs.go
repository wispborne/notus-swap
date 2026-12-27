package cpustat

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// sysfs reads Linux's /sys. It is built on every system so its tests run
// everywhere.
type sysfs struct {
	root   string
	temps  []string // one temperature file per CPU socket
	clocks []string // one clock file per core, or per group of cores with one clock
	at     time.Time
}

// sysfsEvery is how often the files are looked for again, for a sensor driver
// loaded after notus-swap started.
const sysfsEvery = 10 * time.Minute

func (s *sysfs) read(now time.Time) Reading {
	if s.at.IsZero() || now.Sub(s.at) > sysfsEvery {
		s.find()
		s.at = now
	}
	var r Reading
	// With several sockets, the hottest one.
	for _, f := range s.temps {
		if v, ok := number(f); ok && (r.TempC == nil || v/1000 > *r.TempC) {
			r.TempC = new(v / 1000)
		}
	}
	var sum float64
	n := 0
	for _, f := range s.clocks {
		if v, ok := number(f); ok {
			sum += v
			n++
		}
	}
	if n > 0 {
		r.ClockMHz = new(sum / float64(n) / 1000)
	}
	return r
}

func (s *sysfs) find() {
	s.temps = nil
	dirs, _ := filepath.Glob(filepath.Join(s.root, "class", "hwmon", "hwmon*"))
	for _, d := range dirs {
		if f := tempFile(d); f != "" {
			s.temps = append(s.temps, f)
		}
	}
	s.clocks, _ = filepath.Glob(filepath.Join(s.root, "devices", "system", "cpu", "cpufreq", "policy*", "scaling_cur_freq"))
}

// cpuSensors lists the hwmon drivers that read a CPU's own temperature, and
// the labels of the whole-CPU reading, best first. On AMD, Tdie is the real
// temperature. Tctl is the same on most CPUs, and higher on a few.
var cpuSensors = map[string][]string{
	"k10temp":     {"Tdie", "Tctl"},
	"zenpower":    {"Tdie", "Tctl"},
	"coretemp":    {"Package id "},
	"cpu_thermal": {}, // ARM boards: one reading with no label
}

// tempFile picks the whole-CPU temperature in a hwmon folder, or "" when the
// folder isn't a CPU's.
func tempFile(dir string) string {
	want, ok := cpuSensors[text(filepath.Join(dir, "name"))]
	if !ok {
		return ""
	}
	labels, _ := filepath.Glob(filepath.Join(dir, "temp*_label"))
	for _, w := range want {
		for _, l := range labels {
			if strings.HasPrefix(text(l), w) {
				return strings.TrimSuffix(l, "_label") + "_input"
			}
		}
	}
	first := filepath.Join(dir, "temp1_input")
	if _, ok := number(first); !ok {
		return ""
	}
	return first
}

func text(path string) string {
	b, _ := os.ReadFile(path)
	return strings.TrimSpace(string(b))
}

func number(path string) (float64, bool) {
	v, err := strconv.ParseFloat(text(path), 64)
	return v, err == nil
}

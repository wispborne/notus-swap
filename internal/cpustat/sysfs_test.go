package cpustat

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func write(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSysfs(t *testing.T) {
	const freq = "devices/system/cpu/cpufreq/"
	for name, c := range map[string]struct {
		files       map[string]string
		temp, clock float64 // 0 for none
	}{
		"AMD": {map[string]string{
			"class/hwmon/hwmon0/name":         "nvme",
			"class/hwmon/hwmon0/temp1_input":  "99000",
			"class/hwmon/hwmon2/name":         "k10temp",
			"class/hwmon/hwmon2/temp1_label":  "Tctl",
			"class/hwmon/hwmon2/temp1_input":  "71250",
			"class/hwmon/hwmon2/temp3_label":  "Tccd1",
			"class/hwmon/hwmon2/temp3_input":  "80000",
			freq + "policy0/scaling_cur_freq": "5000000",
			freq + "policy1/scaling_cur_freq": "4000000",
		}, 71.25, 4500},
		"AMD with an offset": {map[string]string{
			"class/hwmon/hwmon0/name":        "k10temp",
			"class/hwmon/hwmon0/temp1_label": "Tctl",
			"class/hwmon/hwmon0/temp1_input": "87000",
			"class/hwmon/hwmon0/temp2_label": "Tdie",
			"class/hwmon/hwmon0/temp2_input": "60000",
		}, 60, 0},
		"two Intel sockets": {map[string]string{
			"class/hwmon/hwmon0/name":        "coretemp",
			"class/hwmon/hwmon0/temp1_label": "Package id 0",
			"class/hwmon/hwmon0/temp1_input": "50000",
			"class/hwmon/hwmon0/temp2_label": "Core 0",
			"class/hwmon/hwmon0/temp2_input": "90000",
			"class/hwmon/hwmon1/name":        "coretemp",
			"class/hwmon/hwmon1/temp1_label": "Package id 1",
			"class/hwmon/hwmon1/temp1_input": "55000",
		}, 55, 0},
		"no sensors": {map[string]string{"class/hwmon/hwmon0/name": "nvme"}, 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			write(t, root, c.files)
			s := sysfs{root: root}
			r := s.read(time.Now())
			check := func(what string, got *float64, want float64) {
				if want == 0 && got != nil || want != 0 && (got == nil || *got != want) {
					t.Errorf("%s: got %v, want %v", what, got, want)
				}
			}
			check("temperature", r.TempC, c.temp)
			check("clock", r.ClockMHz, c.clock)
		})
	}
}

// The real readings, where this computer has them, must be believable.
func TestMeterHere(t *testing.T) {
	m := NewMeter()
	time.Sleep(200 * time.Millisecond)
	in := m.Inspect()
	between := func(what string, v *float64, lo, hi float64) {
		if v == nil {
			t.Logf("%s: not reported", what)
		} else if *v < lo || *v > hi {
			t.Errorf("%s: %v", what, *v)
		} else {
			t.Logf("%s: %.1f", what, *v)
		}
	}
	between("clock MHz", in.ClockMHz, 100, 10000)
	between("watts", in.Watts, 0.1, 2000)
	between("temperature", in.TempC, 1, 125)
}

package cpustat

import (
	"encoding/binary"
	"fmt"
	"runtime"
	"slices"
	"testing"
)

func TestSysfsCores(t *testing.T) {
	files := map[string]string{}
	// 12 logical processors on 6 cores, numbered as most Linux systems do: the
	// second thread of each core after all the first ones. cpu10 and cpu11 must
	// not sort before cpu2. cpufreq and cpuidle are not processors.
	for i := range 12 {
		files[fmt.Sprintf("devices/system/cpu/cpu%d/topology/core_cpus_list", i)] = fmt.Sprintf("%d,%d", i%6, i%6+6)
	}
	files["devices/system/cpu/cpufreq/policy0/scaling_cur_freq"] = "1"
	root := t.TempDir()
	write(t, root, files)
	if got, want := (&sysfs{root: root}).cores(), []int{0, 1, 2, 3, 4, 5, 0, 1, 2, 3, 4, 5}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}

	old := t.TempDir()
	write(t, old, map[string]string{
		"devices/system/cpu/cpu0/topology/thread_siblings_list": "0-1",
		"devices/system/cpu/cpu1/topology/thread_siblings_list": "0-1",
	})
	if got := (&sysfs{root: old}).cores(); !slices.Equal(got, []int{0, 0}) {
		t.Errorf("older kernel: got %v", got)
	}
	if got := (&sysfs{root: t.TempDir()}).cores(); got != nil {
		t.Errorf("no topology: got %v", got)
	}
}

func TestParseCores(t *testing.T) {
	core := func(group uint16, bits uint64) []byte {
		b := make([]byte, 48)
		binary.LittleEndian.PutUint32(b[4:], 48)
		binary.LittleEndian.PutUint16(b[30:], 1)
		binary.LittleEndian.PutUint64(b[32:], bits)
		binary.LittleEndian.PutUint16(b[40:], group)
		return b
	}
	// Two cores with two threads and one with one, then a second group.
	b := slices.Concat(core(0, 0b11), core(0, 0b1100), core(0, 0b10000), core(1, 0b11))
	if got, want := parseCores(b), []int{0, 0, 1, 1, 2, 3, 3}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := parseCores(b[:len(b)-1]); got != nil {
		t.Errorf("cut short: got %v", got)
	}
}

func TestMeterCores(t *testing.T) {
	cores := NewMeter().Cores()
	t.Log(cores)
	if runtime.GOOS == "windows" && len(cores) != runtime.NumCPU() {
		t.Errorf("%d logical processors, want %d", len(cores), runtime.NumCPU())
	}
}

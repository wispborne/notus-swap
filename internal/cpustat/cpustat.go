// Package cpustat reads the CPU's temperature, clock speed and power: from
// sysfs on Linux, and from Windows' performance counters. One reading opens a
// file per core at most, or makes one Windows call, so it takes well under a
// millisecond. It also tells which logical processors share a physical core,
// read once. macOS reports nothing.
//
// Package rapl reads CPU power on Linux. Each logical processor's use, and
// the load average, come from llama-swap (metrics.PerfPoller).
package cpustat

// Reading is the CPU at one moment. A nil field means the system doesn't
// report it.
type Reading struct {
	TempC *float64 `json:"temp_c"` // Linux only: Windows needs a driver for it
	// ClockMHz is the average over all cores, idle ones included.
	ClockMHz *float64 `json:"clock_mhz"`
	Watts    *float64 `json:"watts"` // the whole CPU package; Windows only
}

// Inspection is a reading and where each part of it came from.
type Inspection struct {
	Reading
	TempFrom  []string `json:"temp_from"`
	ClockFrom []string `json:"clock_from"`
	WattsFrom []string `json:"watts_from"`
	Cores     []int    `json:"cores"` // see Meter.Cores
}

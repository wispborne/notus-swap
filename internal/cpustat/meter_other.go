//go:build !windows

package cpustat

import (
	"sync"
	"time"
)

// Meter reads the CPU.
type Meter struct {
	mu    sync.Mutex
	sys   sysfs
	cores []int
}

func NewMeter() *Meter {
	s := sysfs{root: "/sys"}
	return &Meter{sys: s, cores: s.cores()}
}

// Cores gives the physical core each logical processor is on, both numbered
// from 0. It is empty when the system doesn't say.
func (m *Meter) Cores() []int { return m.cores }

func (m *Meter) Read() Reading {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sys.read(time.Now())
}

// Inspect reads the CPU once and names the files used.
func (m *Meter) Inspect() Inspection {
	m.mu.Lock()
	defer m.mu.Unlock()
	return Inspection{Reading: m.sys.read(time.Now()), TempFrom: m.sys.temps, ClockFrom: m.sys.clocks, Cores: m.cores}
}

//go:build !windows

package cpustat

import (
	"sync"
	"time"
)

// Meter reads the CPU.
type Meter struct {
	mu  sync.Mutex
	sys sysfs
}

func NewMeter() *Meter { return &Meter{sys: sysfs{root: "/sys"}} }

func (m *Meter) Read() Reading {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sys.read(time.Now())
}

// Inspect reads the CPU once and names the files used.
func (m *Meter) Inspect() Inspection {
	m.mu.Lock()
	defer m.mu.Unlock()
	return Inspection{Reading: m.sys.read(time.Now()), TempFrom: m.sys.temps, ClockFrom: m.sys.clocks}
}

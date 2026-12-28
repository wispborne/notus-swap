package cpustat

import (
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows' performance counters, read through pdh.dll. The clock is
// calculated the way Task Manager does it: the base clock times the "%
// Processor Performance" counter, which goes over 100 while the CPU boosts.
// Windows 11 has the CPU's own energy counters as "Energy Meter", in
// milliwatts, one "..._PKG" per socket. Older systems, and some CPUs, don't.
const (
	perfCounter  = `\Processor Information(_Total)\% Processor Performance`
	baseCounter  = `\Processor Information(_Total)\Processor Frequency`
	powerCounter = `\Energy Meter(*)\Power`
)

var (
	pdh           = windows.NewLazySystemDLL("pdh.dll")
	pdhOpen       = pdh.NewProc("PdhOpenQueryW")
	pdhAdd        = pdh.NewProc("PdhAddEnglishCounterW")
	pdhCollect    = pdh.NewProc("PdhCollectQueryData")
	pdhValue      = pdh.NewProc("PdhGetFormattedCounterValue")
	pdhValueArray = pdh.NewProc("PdhGetFormattedCounterArrayW")
)

const (
	pdhDouble   = 0x00000200 // PDH_FMT_DOUBLE
	pdhNoCap100 = 0x00008000 // PDH_FMT_NOCAP100: values over 100% stay as they are
	pdhMoreData = 0x800007D2 // PDH_MORE_DATA
)

// counterValue is PDH_FMT_COUNTERVALUE holding a double. The status is 0 or
// 1 when the value is good.
type counterValue struct {
	status uint32
	_      uint32
	value  float64
}

// counterItem is PDH_FMT_COUNTERVALUE_ITEM_W.
type counterItem struct {
	name *uint16
	counterValue
}

// Meter reads the CPU.
type Meter struct {
	mu                sync.Mutex
	query             uintptr
	perf, base, power uintptr // counters, or 0 when Windows doesn't have them
	buf               []counterItem
	cores             []int
}

// Cores gives the physical core each logical processor is on, both numbered
// from 0. It is empty when Windows doesn't say.
func (m *Meter) Cores() []int { return m.cores }

// NewMeter opens the counters. They measure from one read to the next, so it
// also makes the first read.
func NewMeter() *Meter {
	m := &Meter{cores: readCores()}
	if pdh.Load() != nil {
		return m
	}
	if r, _, _ := pdhOpen.Call(0, 0, uintptr(unsafe.Pointer(&m.query))); r != 0 {
		m.query = 0
		return m
	}
	m.perf, m.base, m.power = m.add(perfCounter), m.add(baseCounter), m.add(powerCounter)
	pdhCollect.Call(m.query)
	return m
}

func (m *Meter) add(path string) uintptr {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0
	}
	var h uintptr
	if r, _, _ := pdhAdd.Call(m.query, uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(&h))); r != 0 {
		return 0
	}
	return h
}

// Read reads the counters. The clock and power are averages since the last
// read.
func (m *Meter) Read() Reading {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.read()
}

func (m *Meter) read() Reading {
	var r Reading
	if t, err := afterburnerTemp(); err == nil {
		r.TempC = &t
	}
	if m.query == 0 {
		return r
	}
	if e, _, _ := pdhCollect.Call(m.query); e != 0 {
		return r
	}
	perf, ok := value(m.perf)
	if base, ok2 := value(m.base); ok && ok2 && perf > 0 && base > 0 {
		r.ClockMHz = new(perf / 100 * base)
	}
	r.Watts = m.packageWatts()
	return r
}

func value(counter uintptr) (float64, bool) {
	if counter == 0 {
		return 0, false
	}
	var v counterValue
	r, _, _ := pdhValue.Call(counter, pdhDouble|pdhNoCap100, 0, uintptr(unsafe.Pointer(&v)))
	return v.value, r == 0 && v.status <= 1
}

// packageWatts adds up every socket's package power.
func (m *Meter) packageWatts() *float64 {
	if m.power == 0 {
		return nil
	}
	var size, n uint32
	for range 3 {
		size = uint32(len(m.buf)) * uint32(unsafe.Sizeof(counterItem{}))
		var at unsafe.Pointer
		if len(m.buf) > 0 {
			at = unsafe.Pointer(&m.buf[0])
		}
		r, _, _ := pdhValueArray.Call(m.power, pdhDouble, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&n)), uintptr(at))
		if r == 0 {
			break
		}
		if r != pdhMoreData {
			return nil
		}
		// The names are stored after the items, in the same buffer.
		m.buf = make([]counterItem, size/uint32(unsafe.Sizeof(counterItem{}))+1)
		n = 0
	}
	if int(n) > len(m.buf) {
		return nil
	}
	var total float64
	found := false
	for _, it := range m.buf[:n] {
		if it.status <= 1 && strings.HasSuffix(windows.UTF16PtrToString(it.name), "_PKG") {
			total += it.value / 1000
			found = true
		}
	}
	// A CPU never uses 0 W, so 0 means the meter isn't running.
	if !found || total <= 0 {
		return nil
	}
	return &total
}

// Inspect reads the CPU once and names the counters used.
func (m *Meter) Inspect() Inspection {
	m.mu.Lock()
	defer m.mu.Unlock()
	in := Inspection{Reading: m.read(), TempFrom: []string{}, ClockFrom: []string{}, WattsFrom: []string{}, Cores: m.cores}
	if in.TempC != nil {
		in.TempFrom = []string{"MSI Afterburner"}
	} else if _, err := afterburnerTemp(); err != nil {
		in.TempProblem = err.Error()
	}
	if in.ClockMHz != nil {
		in.ClockFrom = []string{perfCounter, baseCounter}
	}
	if in.Watts != nil {
		in.WattsFrom = []string{powerCounter}
	}
	return in
}

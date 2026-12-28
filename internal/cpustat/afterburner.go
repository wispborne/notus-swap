package cpustat

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"strings"
	"time"
)

// Windows gives no CPU temperature without a driver, and opening one needs
// admin rights. MSI Afterburner reads it with its own driver, and shares all
// its readings with other programs in a block of shared memory. The format is
// in its SDK folder, in MAHMSharedMemory.h.
const (
	abName      = "MAHMSharedMemory"
	abSignature = 0x4D41484D // 'MAHM'. Afterburner sets another value when it closes.
	abHeader    = 32         // eight 32-bit numbers

	// Each entry starts with five texts of 260 bytes: name, units, both again
	// in the user's language, and a number format. The numbers follow.
	abText   = 260
	abData   = 5 * abText
	abSource = abData + 20
	abEntry  = abData + 24

	abCPUTemp = 0x80 // MONITORING_SOURCE_ID_CPU_TEMPERATURE

	// abStale is how old the readings may be. Afterburner reads once a second
	// by default, and once a minute at most.
	abStale = 2 * time.Minute
)

var (
	errABClosed = errors.New("MSI Afterburner isn't running")
	errABFormat = errors.New("MSI Afterburner's shared readings aren't in the expected format")
	errABStale  = errors.New("MSI Afterburner stopped updating its readings")
	errABNoTemp = errors.New("MSI Afterburner isn't monitoring CPU temperature; turn it on in its settings, under Monitoring")
)

// parseAfterburner finds the CPU's temperature in Afterburner's shared
// memory. There can be one for the whole CPU, "CPU temperature", and one for
// each core. The whole CPU's is used, or else the hottest core's.
func parseAfterburner(b []byte, now time.Time) (float64, error) {
	if len(b) < abHeader {
		return 0, errABFormat
	}
	num := func(at int) uint32 { return binary.LittleEndian.Uint32(b[at:]) }
	if num(0) != abSignature {
		return 0, errABClosed
	}
	header, count, size := int64(num(8)), int64(num(12)), int64(num(16))
	if header < abHeader || size < abEntry || count > 10_000 || header+count*size > int64(len(b)) {
		return 0, errABFormat
	}
	if now.Sub(time.Unix(int64(num(20)), 0)) > abStale {
		return 0, errABStale
	}
	hottest := 0.0
	for i := range count {
		e := b[header+i*size:][:size]
		if binary.LittleEndian.Uint32(e[abSource:]) != abCPUTemp {
			continue
		}
		v := float64(math.Float32frombits(binary.LittleEndian.Uint32(e[abData:])))
		// A reading that isn't available now is the largest float.
		if !(v > 0 && v < 150) {
			continue
		}
		name, _, _ := bytes.Cut(e[:abText], []byte{0})
		if strings.EqualFold(string(name), "CPU temperature") {
			return v, nil
		}
		hottest = max(hottest, v)
	}
	if hottest == 0 {
		return 0, errABNoTemp
	}
	return hottest, nil
}

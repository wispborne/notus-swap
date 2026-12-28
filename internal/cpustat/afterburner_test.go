package cpustat

import (
	"encoding/binary"
	"errors"
	"math"
	"testing"
	"time"
)

type abItem struct {
	name   string
	source uint32
	value  float32
}

// afterburner builds the shared memory as Afterburner would, with entries a
// little larger than this package knows, as a newer version might have.
func afterburner(at time.Time, items ...abItem) []byte {
	const size = abEntry + 8
	b := make([]byte, abHeader+len(items)*size+100)
	for i, v := range []uint32{abSignature, 0x20000, abHeader, uint32(len(items)), size, uint32(at.Unix())} {
		binary.LittleEndian.PutUint32(b[i*4:], v)
	}
	for i, it := range items {
		e := b[abHeader+i*size:]
		copy(e, it.name)
		binary.LittleEndian.PutUint32(e[abData:], math.Float32bits(it.value))
		binary.LittleEndian.PutUint32(e[abSource:], it.source)
	}
	return b
}

func TestParseAfterburner(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	gpu := abItem{"GPU temperature", 0, 70}
	core1, core2 := abItem{"CPU1 temperature", abCPUTemp, 61}, abItem{"CPU2 temperature", abCPUTemp, 66}
	whole := abItem{"CPU temperature", abCPUTemp, 64.5}
	none := abItem{"CPU temperature", abCPUTemp, math.MaxFloat32}
	closed := afterburner(now, whole)
	binary.LittleEndian.PutUint32(closed, 0xDEAD)
	tooMany := afterburner(now, whole)
	binary.LittleEndian.PutUint32(tooMany[12:], 5000)

	for _, c := range []struct {
		name string
		b    []byte
		want float64
		err  error
	}{
		{"whole CPU", afterburner(now, gpu, core1, core2, whole), 64.5, nil},
		{"cores only", afterburner(now, gpu, core1, core2), 66, nil},
		{"not available now", afterburner(now, gpu, none), 0, errABNoTemp},
		{"not monitored", afterburner(now, gpu), 0, errABNoTemp},
		{"stopped updating", afterburner(now.Add(-time.Hour), whole), 0, errABStale},
		{"closed", closed, 0, errABClosed},
		{"more entries than fit", tooMany, 0, errABFormat},
		{"cut short", closed[:10], 0, errABFormat},
	} {
		got, err := parseAfterburner(c.b, now)
		if got != c.want || !errors.Is(err, c.err) {
			t.Errorf("%s: got %v, %v; want %v, %v", c.name, got, err, c.want, c.err)
		}
	}
}

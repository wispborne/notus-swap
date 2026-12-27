package cpustat

import (
	"cmp"
	"encoding/binary"
	"math/bits"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// numberCores gives each logical processor the number of its physical core,
// counting cores from 0 in the order they first appear. keys has something
// that is the same for logical processors on one core. It returns nil when
// any key is empty.
func numberCores(keys []string) []int {
	seen := map[string]int{}
	var cores []int
	for _, k := range keys {
		if k == "" {
			return nil
		}
		n, ok := seen[k]
		if !ok {
			n = len(seen)
			seen[k] = n
		}
		cores = append(cores, n)
	}
	return cores
}

// cores reads which logical processors share a physical core on Linux. Ones
// that are turned off have no topology folder. They have no readings either,
// so the list still matches the readings' order.
func (s *sysfs) cores() []int {
	dirs, _ := filepath.Glob(filepath.Join(s.root, "devices", "system", "cpu", "cpu[0-9]*", "topology"))
	index := func(dir string) int {
		n, _ := strconv.Atoi(strings.TrimPrefix(filepath.Base(filepath.Dir(dir)), "cpu"))
		return n
	}
	slices.SortFunc(dirs, func(a, b string) int { return cmp.Compare(index(a), index(b)) })
	keys := make([]string, len(dirs))
	for i, d := range dirs {
		// The logical processors on the same core, such as "0,8". Kernels before 5.3 only have the second name.
		for _, f := range []string{"core_cpus_list", "thread_siblings_list"} {
			if _, err := os.Stat(filepath.Join(d, f)); err == nil {
				keys[i] = text(filepath.Join(d, f))
				break
			}
		}
	}
	return numberCores(keys)
}

// parseCores reads the answer of Windows' GetLogicalProcessorInformationEx
// for cores, on 64-bit Windows: one SYSTEM_LOGICAL_PROCESSOR_INFORMATION_EX
// per core. Each has its size at byte 4, the number of masks at byte 30, and
// the masks from byte 32: 8 bytes with one bit per logical processor, then 2
// bytes for the processor group. A group has up to 64 logical processors, and
// the groups are numbered one after another.
func parseCores(b []byte) []int {
	type mask struct {
		core  int
		bits  uint64
		group uint16
	}
	var masks []mask
	sizes := map[uint16]int{} // logical processors in each group
	for core := 0; len(b) >= 32; core++ {
		size := int(binary.LittleEndian.Uint32(b[4:]))
		count := int(binary.LittleEndian.Uint16(b[30:]))
		if size > len(b) || size < 32+16*count {
			return nil
		}
		for i := range count {
			at := b[32+16*i:]
			m := mask{core, binary.LittleEndian.Uint64(at), binary.LittleEndian.Uint16(at[8:])}
			masks = append(masks, m)
			sizes[m.group] += bits.OnesCount64(m.bits)
		}
		b = b[size:]
	}
	total := 0
	start := map[uint16]int{}
	for g := range uint16(len(sizes)) {
		start[g] = total
		total += sizes[g]
	}
	keys := make([]string, total)
	for _, m := range masks {
		for v := m.bits; v != 0; v &= v - 1 {
			n := start[m.group] + bits.TrailingZeros64(v)
			if n >= total {
				return nil
			}
			keys[n] = strconv.Itoa(m.core)
		}
	}
	return numberCores(keys)
}

package cpustat

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var openFileMapping = windows.NewLazySystemDLL("kernel32.dll").NewProc("OpenFileMappingW")

// afterburnerTemp reads the CPU's temperature from MSI Afterburner. It opens
// the shared memory for each reading and closes it again, because memory kept
// open would outlast Afterburner.
func afterburnerTemp() (float64, error) {
	name, err := windows.UTF16PtrFromString(abName)
	if err != nil {
		return 0, err
	}
	h, _, _ := openFileMapping.Call(windows.FILE_MAP_READ, 0, uintptr(unsafe.Pointer(name)))
	if h == 0 {
		return 0, errABClosed
	}
	defer windows.CloseHandle(windows.Handle(h))
	addr, err := windows.MapViewOfFile(windows.Handle(h), windows.FILE_MAP_READ, 0, 0, 0)
	if err != nil {
		return 0, err
	}
	defer windows.UnmapViewOfFile(addr)
	// The view's size, so nothing past its end is read.
	var info windows.MemoryBasicInformation
	if err := windows.VirtualQuery(addr, &info, unsafe.Sizeof(info)); err != nil {
		return 0, err
	}
	// The address is in memory Go doesn't manage, so it can't move.
	return parseAfterburner(unsafe.Slice(*(**byte)(unsafe.Pointer(&addr)), info.RegionSize), time.Now())
}

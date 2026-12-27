package cpustat

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var logicalInfo = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetLogicalProcessorInformationEx")

// readCores asks Windows which logical processors each physical core has.
func readCores() []int {
	const processorCore = 0 // RelationProcessorCore
	if logicalInfo.Find() != nil {
		return nil
	}
	var size uint32
	logicalInfo.Call(processorCore, 0, uintptr(unsafe.Pointer(&size)))
	if size == 0 {
		return nil
	}
	buf := make([]byte, size)
	if ok, _, _ := logicalInfo.Call(processorCore, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size))); ok == 0 {
		return nil
	}
	return parseCores(buf[:size])
}

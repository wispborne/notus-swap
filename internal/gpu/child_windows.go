package gpu

import (
	"os"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// job is a Windows job object that ends its programs when notus-swap ends,
// however it ends. Windows keeps a child running otherwise, and nvidia-smi
// goes on printing when nothing reads its output.
var job = sync.OnceValue(func() windows.Handle {
	h, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(h, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		windows.CloseHandle(h)
		return 0
	}
	return h // left open: it closes when notus-swap ends
})

// endWithUs makes Windows end p when notus-swap ends.
func endWithUs(p *os.Process) {
	if job() == 0 {
		return
	}
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(p.Pid))
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)
	windows.AssignProcessToJobObject(job(), h)
}

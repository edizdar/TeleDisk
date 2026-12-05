//go:build windows

package mount

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// jobHandle keeps a Windows Job Object with JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
// so that if TeleDisk exits or crashes unexpectedly, the Windows kernel immediately
// terminates child rclone.exe and cleanly unmounts the virtual drive.
type jobGuard struct {
	handle windows.Handle
}

func newJobGuard() *jobGuard {
	h, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, err = windows.SetInformationJobObject(
		h,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	)
	if err != nil {
		_ = windows.CloseHandle(h)
		return nil
	}
	return &jobGuard{handle: h}
}

func (j *jobGuard) AssignPID(pid int) {
	if j == nil || j.handle == 0 || pid <= 0 {
		return
	}
	proc, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return
	}
	defer windows.CloseHandle(proc)
	_ = windows.AssignProcessToJobObject(j.handle, proc)
}

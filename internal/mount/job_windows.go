//go:build windows

package mount

import (
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// jobGuard keeps a Windows Job Object with JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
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

func (j *jobGuard) AssignPID(pid int) error {
	if j == nil || j.handle == 0 || pid <= 0 {
		return nil
	}
	proc, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(proc)
	return windows.AssignProcessToJobObject(j.handle, proc)
}

// cleanupOrphanedRclone terminates any stale TeleDisk-owned rclone.exe whose
// parent TeleDisk process has already exited (preventing zombie virtual drives).
func cleanupOrphanedRclone(expectedExe string) int {
	if expectedExe == "" {
		return 0
	}
	expectedClean := filepath.Clean(expectedExe)
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(snap)

	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		return 0
	}

	alive := make(map[uint32]bool)
	type candidate struct {
		pid  uint32
		ppid uint32
	}
	var cands []candidate
	for {
		alive[pe.ProcessID] = true
		name := windows.UTF16ToString(pe.ExeFile[:])
		if strings.EqualFold(name, "rclone.exe") {
			cands = append(cands, candidate{pid: pe.ProcessID, ppid: pe.ParentProcessID})
		}
		if err := windows.Process32Next(snap, &pe); err != nil {
			break
		}
	}

	killed := 0
	for _, c := range cands {
		if alive[c.ppid] {
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_TERMINATE, false, c.pid)
		if err != nil {
			continue
		}
		var buf [windows.MAX_PATH]uint16
		n := uint32(len(buf))
		if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err == nil {
			imgPath := filepath.Clean(windows.UTF16ToString(buf[:n]))
			if strings.EqualFold(imgPath, expectedClean) {
				if windows.TerminateProcess(h, 1) == nil {
					killed++
				}
			}
		}
		_ = windows.CloseHandle(h)
	}
	return killed
}

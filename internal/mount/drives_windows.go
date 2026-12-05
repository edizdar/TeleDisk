//go:build windows

package mount

import (
	"fmt"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// DriveExists checks the Windows kernel logical-drive bitmask with zero disk I/O.
func DriveExists(letter string) bool {
	if len(letter) == 0 {
		return false
	}
	c := letter[0]
	if c >= 'a' && c <= 'z' {
		c -= 32
	}
	if c < 'A' || c > 'Z' {
		return false
	}
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return false
	}
	return (mask & (1 << (c - 'A'))) != 0
}

// FreeLetters returns unused drive letters D..Z using GetLogicalDrives (zero disk I/O).
func FreeLetters(skip string) []string {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return []string{"T", "U", "V", "W", "X", "Y", "Z"}
	}
	var free []string
	for c := byte('D'); c <= byte('Z'); c++ {
		l := string(c)
		inUse := (mask & (1 << (c - 'A'))) != 0
		if l == skip || !inUse {
			free = append(free, l)
		}
	}
	return free
}

// BestCacheDir picks a non-C: fixed drive with the most free space (>= 20 GiB and more than C:)
// so default cache operations do not exhaust the Windows system drive.
func BestCacheDir(fallback string) string {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return fallback
	}
	freeOf := func(letter byte) (uint64, bool) {
		root := fmt.Sprintf(`%c:\`, letter)
		p, err := windows.UTF16PtrFromString(root)
		if err != nil {
			return 0, false
		}
		if windows.GetDriveType(p) != windows.DRIVE_FIXED {
			return 0, false
		}
		var freeAvail uint64
		if err := windows.GetDiskFreeSpaceEx(p, &freeAvail, nil, nil); err != nil {
			return 0, false
		}
		return freeAvail, true
	}

	cFree, _ := freeOf('C')
	const minOtherFree uint64 = 20 * 1024 * 1024 * 1024 // 20 GiB
	var bestLetter byte
	var bestFree uint64
	for c := byte('D'); c <= byte('Z'); c++ {
		if (mask & (1 << (c - 'A'))) == 0 {
			continue
		}
		if f, ok := freeOf(c); ok && f >= minOtherFree && f > cFree && f > bestFree {
			bestFree = f
			bestLetter = c
		}
	}
	if bestLetter != 0 {
		return filepath.Join(fmt.Sprintf(`%c:\`, bestLetter), "TeleDisk-Cache")
	}
	return fallback
}

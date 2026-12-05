//go:build windows

package mount

import "golang.org/x/sys/windows"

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

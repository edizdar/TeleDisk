//go:build !windows

package mount

import "os"

func DriveExists(letter string) bool {
	_, err := os.Stat(letter + `:\`)
	return err == nil
}

func FreeLetters(skip string) []string {
	var free []string
	for c := 'D'; c <= 'Z'; c++ {
		l := string(c)
		if l == skip || !DriveExists(l) {
			free = append(free, l)
		}
	}
	return free
}

func BestCacheDir(fallback string) string {
	return fallback
}

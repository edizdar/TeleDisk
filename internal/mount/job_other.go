//go:build !windows

package mount

type jobGuard struct{}

func newJobGuard() *jobGuard              { return nil }
func (j *jobGuard) AssignPID(int) error   { return nil }
func cleanupOrphanedRclone(string) int    { return 0 }
func cleanupMountTraces(string)           {}

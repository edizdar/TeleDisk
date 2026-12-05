//go:build !windows

package mount

type jobGuard struct{}

func newJobGuard() *jobGuard { return nil }
func (j *jobGuard) AssignPID(int) {}

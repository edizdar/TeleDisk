//go:build !windows

package autostart

func IsEnabled() bool       { return false }
func SetEnabled(bool) error { return nil }
func RefreshIfEnabled()     {}

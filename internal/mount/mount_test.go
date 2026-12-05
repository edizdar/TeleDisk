package mount

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"teledisk/internal/index"
	"teledisk/internal/webdav"
)

type noopBackend struct{}

func (noopBackend) UploadFile(context.Context, string, string, string, func(int64)) (int, int64, error) {
	return 1, 0, nil
}
func (noopBackend) UploadStream(context.Context, io.Reader, int64, string, string, func(int64)) (int, int64, error) {
	return 1, 0, nil
}
func (noopBackend) ReadRange(context.Context, int, int64, int64, io.Writer) error { return nil }
func (noopBackend) DeleteMessages(context.Context, []int) error                   { return nil }

func TestMountGracefulUnmount(t *testing.T) {
	if os.Getenv("TELEDISK_MOUNT_TEST") != "1" {
		t.Skip("set TELEDISK_MOUNT_TEST=1 to run live rclone+WinFsp mount/unmount test")
	}
	base, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	binDir := filepath.Join(base, "TeleDisk", "bin")
	cacheDir := t.TempDir()

	idx := index.NewStore(filepath.Join(cacheDir, "index.json"), nil)
	token := "testtoken1234567890abcdef"
	srv := webdav.NewServer(idx, noopBackend{}, filepath.Join(cacheDir, "temp"), token, nil, nil, func() webdav.EncryptionState {
		return webdav.EncryptionState{}
	})
	port, err := srv.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	m := NewMounter(binDir, cacheDir, func(msg string) { t.Log(msg) }, nil)
	if !m.HasRclone() || !WinFspInstalled() {
		t.Skip("rclone or WinFsp not installed")
	}
	free := FreeLetters("")
	if len(free) == 0 {
		t.Fatal("no free drive letters")
	}
	letter := free[len(free)-1]

	mountedLetter, mode, err := m.Mount(letter, port, token, 1, "minimal")
	if err != nil {
		t.Fatalf("Mount(%s) failed: %v", letter, err)
	}
	if mountedLetter != letter || mode != "rclone" {
		t.Fatalf("unexpected mount result: letter=%s mode=%s", mountedLetter, mode)
	}
	if !DriveExists(letter) {
		t.Fatalf("expected drive %s: to exist after mount", letter)
	}
	if _, err := os.ReadDir(letter + `:\`); err != nil {
		_ = m.Unmount()
		t.Fatalf("ReadDir(%s:\\) failed: %v", letter, err)
	}

	m.mu.Lock()
	var pid int
	if m.cmd != nil && m.cmd.Process != nil {
		pid = m.cmd.Process.Pid
	}
	m.mu.Unlock()
	if pid == 0 {
		t.Fatalf("expected non-zero rclone pid")
	}

	unmountStart := time.Now()
	if err := m.Unmount(); err != nil {
		t.Fatalf("Unmount failed: %v", err)
	}
	unmountDur := time.Since(unmountStart)
	time.Sleep(500 * time.Millisecond)
	if DriveExists(letter) {
		t.Fatalf("drive %s: still exists after Unmount", letter)
	}
	t.Logf("Mounted %s: (rclone PID %d), ReadDir succeeded, and gracefully unmounted in %v.", letter, pid, unmountDur)
}

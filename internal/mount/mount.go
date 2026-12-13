package mount

import (
	"archive/zip"
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

var mountSeq atomic.Uint64

const (
	// Resmi rclone ve WinFsp indirme adresleri (TeleDisk.exe'yi 85 MB şişirmemek için isteğe bağlı tek tıkla indirilir)
	RcloneDownloadURL = "https://downloads.rclone.org/rclone-current-windows-amd64.zip"
	WinfspDownloadURL = "https://github.com/winfsp/winfsp/releases/download/v2.0/winfsp-2.0.23075.msi"
)

func WinFspInstalled() bool {
	candidates := []string{
		`C:\Program Files (x86)\WinFsp\bin\winfsp-x64.dll`,
		`C:\Program Files\WinFsp\bin\winfsp-x64.dll`,
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

type Mounter struct {
	mu               sync.Mutex
	binDir           string
	cacheDir         string
	logFn            func(string)
	onUnexpectedExit func()

	cmd       *exec.Cmd
	job       *jobGuard
	mounting  bool
	mode      string
	cacheMode string
	letter    string
	rcAddr    string
	rcPass    string
	exitedCh  chan error
}

func NewMounter(binDir, cacheDir string, logFn func(string), onUnexpectedExit func()) *Mounter {
	_ = os.MkdirAll(binDir, 0o755)
	_ = os.MkdirAll(cacheDir, 0o755)
	m := &Mounter{
		binDir:           binDir,
		cacheDir:         cacheDir,
		logFn:            logFn,
		onUnexpectedExit: onUnexpectedExit,
		job:              newJobGuard(),
	}
	if n := cleanupOrphanedRclone(m.RclonePath()); n > 0 && logFn != nil {
		logFn(fmt.Sprintf("Önceki oturumdan kalan %d sahipsiz rclone işlemi temizlendi.", n))
	}
	cleanupMountTraces("")
	return m
}

func (m *Mounter) RclonePath() string {
	// Önce uygulama yanındaki bin/rclone.exe, sonra PATH içinde ara
	local := filepath.Join(m.binDir, "rclone.exe")
	if _, err := os.Stat(local); err == nil {
		return local
	}
	if p, err := exec.LookPath("rclone.exe"); err == nil {
		return p
	}
	return local
}

func (m *Mounter) HasRclone() bool {
	_, err := os.Stat(m.RclonePath())
	return err == nil
}

func (m *Mounter) SetCacheDir(dir string) {
	if dir == "" {
		return
	}
	_ = os.MkdirAll(dir, 0o755)
	m.mu.Lock()
	m.cacheDir = dir
	m.mu.Unlock()
}

func (m *Mounter) CacheDir() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cacheDir
}

func (m *Mounter) ClearCache() error {
	dir := m.CacheDir()
	for _, sub := range []string{"vfs", "vfsMeta"} {
		_ = os.RemoveAll(filepath.Join(dir, sub))
	}
	return nil
}

func (m *Mounter) Status() (letter, mode string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.letter, m.mode
}

func (m *Mounter) ActiveCacheMode() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cacheMode
}

// DownloadRclone downloads official rclone.exe from downloads.rclone.org into binDir.
func (m *Mounter) DownloadRclone(ctx context.Context) error {
	if m.HasRclone() {
		return nil
	}
	if m.logFn != nil {
		m.logFn("Resmi rclone indiriliyor (downloads.rclone.org)...")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, RcloneDownloadURL, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("rclone indirilemedi: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("rclone indirme hatası: HTTP %d", resp.StatusCode)
	}
	zipPath := filepath.Join(m.binDir, "rclone.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(f, resp.Body)
	_ = f.Close()
	defer os.Remove(zipPath)
	if copyErr != nil {
		return copyErr
	}

	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	for _, zf := range zr.File {
		if strings.EqualFold(filepath.Base(zf.Name), "rclone.exe") {
			rc, err := zf.Open()
			if err != nil {
				return err
			}
			dest := filepath.Join(m.binDir, "rclone.exe")
			tmpDest := dest + ".tmp"
			out, err := os.Create(tmpDest)
			if err != nil {
				_ = rc.Close()
				return err
			}
			_, err = io.Copy(out, rc)
			closeErr := out.Close()
			_ = rc.Close()
			if err != nil || closeErr != nil {
				_ = os.Remove(tmpDest)
				if err != nil {
					return err
				}
				return closeErr
			}
			if err := os.Rename(tmpDest, dest); err != nil {
				_ = os.Remove(tmpDest)
				return err
			}
			if m.logFn != nil {
				m.logFn("rclone.exe başarıyla indirildi.")
			}
			return nil
		}
	}
	return errors.New("rclone.exe arşiv içinde bulunamadı")
}

// InstallWinFsp downloads the official signed WinFsp MSI and launches msiexec.
func (m *Mounter) InstallWinFsp(ctx context.Context) error {
	if WinFspInstalled() {
		return nil
	}
	if m.logFn != nil {
		m.logFn("Resmi WinFsp sürücüsü indiriliyor...")
	}
	msiPath := filepath.Join(m.binDir, "winfsp.msi")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, WinfspDownloadURL, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("WinFsp indirilemedi: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("WinFsp indirme hatası: HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(msiPath)
	if err != nil {
		return err
	}
	defer os.Remove(msiPath)
	_, copyErr := io.Copy(f, resp.Body)
	_ = f.Close()
	if copyErr != nil {
		return copyErr
	}
	if m.logFn != nil {
		m.logFn("WinFsp kurulumu başlatıldı — Windows yönetici iznini onaylayın...")
	}
	cmd := exec.CommandContext(ctx, "msiexec.exe", "/i", msiPath, "/passive", "/norestart")
	_ = cmd.Run()
	if !WinFspInstalled() {
		return errors.New("WinFsp kurulumu tamamlanmadı")
	}
	if m.logFn != nil {
		m.logFn("WinFsp başarıyla kuruldu.")
	}
	return nil
}

func (m *Mounter) Mount(letter string, port int, token string, cacheSizeGB int, cacheMode string) (string, string, error) {
	m.mu.Lock()
	if m.mounting || m.cmd != nil || m.letter != "" {
		m.mu.Unlock()
		return "", "", errors.New("sürücü zaten bağlı veya bağlanıyor")
	}
	m.mounting = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.mounting = false
		m.mu.Unlock()
	}()

	letter = strings.ToUpper(strings.TrimSpace(letter))
	if len(letter) > 1 {
		letter = letter[:1]
	}
	if letter == "" || letter[0] < 'A' || letter[0] > 'Z' {
		letter = "T"
	}
	if DriveExists(letter) {
		if n := cleanupOrphanedRclone(m.RclonePath()); n > 0 {
			if m.logFn != nil {
				m.logFn(fmt.Sprintf("Sahipsiz %d rclone işlemi kapatıldı, sürücü yeniden deneniyor...", n))
			}
			time.Sleep(500 * time.Millisecond)
		}
	}
	if DriveExists(letter) {
		return "", "", fmt.Errorf("%s: sürücü harfi zaten kullanımda", letter)
	}
	if m.HasRclone() && WinFspInstalled() {
		return m.mountRclone(letter, port, token, cacheSizeGB, cacheMode)
	}
	if m.logFn != nil {
		m.logFn("WinFsp veya rclone eksik — Windows yerleşik WebDAV modu kullanılıyor (50 MB sınırı).")
	}
	return m.mountNetUse(letter, port, token)
}

func (m *Mounter) mountRclone(letter string, port int, token string, cacheSizeGB int, cacheMode string) (string, string, error) {
	if cacheSizeGB < 1 {
		cacheSizeGB = 10
	}
	if cacheMode != "writes" {
		cacheMode = "minimal"
	}
	cacheDir := m.CacheDir()
	_ = os.MkdirAll(cacheDir, 0o755)
	emptyConf := filepath.Join(cacheDir, "rclone-empty.conf")
	if _, err := os.Stat(emptyConf); err != nil {
		_ = os.WriteFile(emptyConf, nil, 0o600)
	}
	rcAddr := ""
	if ln, err := net.Listen("tcp", "127.0.0.1:0"); err == nil {
		rcAddr = ln.Addr().String()
		_ = ln.Close()
	}
	volName := fmt.Sprintf(`\\teledisk-%d-%d\TeleDisk`, port, mountSeq.Add(1))
	args := []string{
		"mount", ":webdav:", letter + ":",
		"--network-mode",
		fmt.Sprintf("--webdav-url=http://127.0.0.1:%d/", port),
		fmt.Sprintf("--webdav-bearer-token=%s", token),
		"--webdav-vendor=rclone",
		fmt.Sprintf("--vfs-cache-mode=%s", cacheMode),
		fmt.Sprintf("--vfs-cache-max-size=%dG", cacheSizeGB),
		"--vfs-cache-max-age=5s",
		"--vfs-cache-poll-interval=10s",
		"--vfs-cache-min-free-space=5G",
		"--vfs-write-back=2s",
		"--vfs-read-chunk-size=16M",
		"--vfs-read-chunk-size-limit=256M",
		"--buffer-size=1M",
		"--dir-cache-time=5m",
		"--attr-timeout=1m",
		"--vfs-fast-fingerprint",
		"--poll-interval=0",
		"--timeout=2h",
		"--contimeout=30s",
		"--low-level-retries=20",
		"--transfers=2",
		fmt.Sprintf("--cache-dir=%s", cacheDir),
		fmt.Sprintf("--volname=%s", volName),
		"-o", "FileSystemName=TeleDisk",
		"--log-level=NOTICE",
		"--no-checksum",
		fmt.Sprintf("--config=%s", emptyConf),
	}
	if rcAddr != "" {
		args = append(args,
			"--rc",
			"--rc-addr="+rcAddr,
			"--rc-user=teledisk",
			"--rc-pass="+token,
		)
	}
	cmd := exec.Command(m.RclonePath(), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	stderr, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		return "", "", fmt.Errorf("rclone başlatılamadı: %w", err)
	}
	if m.job != nil && cmd.Process != nil {
		if jerr := m.job.AssignPID(cmd.Process.Pid); jerr != nil && m.logFn != nil {
			m.logFn("Uyarı: rclone işlem korumasına eklenemedi: " + jerr.Error())
		}
	}

	exited := make(chan error, 1)
	m.mu.Lock()
	m.cmd = cmd
	m.rcAddr = rcAddr
	m.rcPass = token
	m.exitedCh = exited
	m.mu.Unlock()

	var errMu sync.Mutex
	var lastErr string
	getLastErr := func() string {
		errMu.Lock()
		defer errMu.Unlock()
		return lastErr
	}
	go func() {
		sc := bufio.NewScanner(stderr)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			// Harmless WinFsp root symlink probe logged by rclone v1.76 on Windows mount startup
			if strings.Contains(line, "symlinks not supported without the --links flag") {
				continue
			}
			errMu.Lock()
			lastErr = line
			errMu.Unlock()
			if m.logFn != nil {
				m.logFn("[rclone] " + line)
			}
		}
	}()

	go func() {
		err := cmd.Wait()
		exited <- err
		m.mu.Lock()
		wasCurrent := m.cmd == cmd
		if wasCurrent {
			m.cmd = nil
			m.mode = ""
			m.cacheMode = ""
			m.letter = ""
			m.rcAddr = ""
			m.rcPass = ""
			m.exitedCh = nil
		}
		m.mu.Unlock()
		if wasCurrent && m.onUnexpectedExit != nil {
			m.onUnexpectedExit()
		}
	}()

	for i := 0; i < 60; i++ {
		select {
		case <-exited:
			return "", "", fmt.Errorf("rclone diski bağlayamadı: %s", getLastErr())
		default:
		}
		if DriveExists(letter) {
			m.mu.Lock()
			m.mode = "rclone"
			m.cacheMode = cacheMode
			m.letter = letter
			m.mu.Unlock()
			return letter, "rclone", nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	_ = m.Unmount()
	return "", "", fmt.Errorf("sürücünün görünmesi zaman aşımına uğradı: %s", getLastErr())
}

func (m *Mounter) mountNetUse(letter string, port int, token string) (string, string, error) {
	c1 := exec.Command("sc", "start", "WebClient")
	c1.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = c1.Run()

	target := fmt.Sprintf("http://127.0.0.1:%d/%s/", port, token)
	c2 := exec.Command("net", "use", letter+":", target, "/persistent:no")
	c2.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := c2.CombinedOutput()
	if err != nil {
		return "", "", fmt.Errorf("yerleşik mod (net use) başarısız: %s", strings.TrimSpace(string(out)))
	}
	m.mu.Lock()
	m.mode = "netuse"
	m.letter = letter
	m.mu.Unlock()
	return letter, "netuse", nil
}

func (m *Mounter) Unmount() error {
	m.mu.Lock()
	letter := m.letter
	mode := m.mode
	cmd := m.cmd
	rcAddr := m.rcAddr
	rcPass := m.rcPass
	exitedCh := m.exitedCh
	m.cmd = nil
	m.mode = ""
	m.cacheMode = ""
	m.letter = ""
	m.rcAddr = ""
	m.rcPass = ""
	m.exitedCh = nil
	m.mu.Unlock()

	if mode == "netuse" && letter != "" {
		c := exec.Command("net", "use", letter+":", "/delete", "/y")
		c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		_ = c.Run()
	}
	if cmd != nil && cmd.Process != nil {
		// Try graceful WinFsp unmount via rclone RC core/quit first so no kernel zombie handles remain
		graceful := false
		if rcAddr != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+rcAddr+"/core/quit", strings.NewReader("{}"))
			if err == nil {
				req.Header.Set("Content-Type", "application/json")
				req.SetBasicAuth("teledisk", rcPass)
				if resp, rerr := http.DefaultClient.Do(req); rerr == nil {
					_ = resp.Body.Close()
				}
			}
			cancel()
			if exitedCh != nil {
				select {
				case <-exitedCh:
					graceful = true
				case <-time.After(4 * time.Second):
				}
			}
		}
		if !graceful {
			if m.logFn != nil {
				m.logFn("Uyarı: rclone zarif kapatma zaman aşımına uğradı, zorla sonlandırılıyor.")
			}
			_ = cmd.Process.Kill()
			c := exec.Command("taskkill", "/PID", fmt.Sprintf("%d", cmd.Process.Pid), "/T", "/F")
			c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			_ = c.Run()
		}
	}
	cleanupMountTraces(letter)
	return nil
}

package main

import (
	"context"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"teledisk/internal/autostart"
	"teledisk/internal/crypto"
	"teledisk/internal/index"
	"teledisk/internal/mount"
	"teledisk/internal/telegram"
	"teledisk/internal/webdav"
)

const (
	AppVersion       = "1.0.18"
	GitHubReleaseAPI = "https://api.github.com/repos/edizdar/TeleDisk/releases/latest"
)

type UpdateInfo struct {
	Available bool   `json:"available"`
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	URL       string `json:"url"`
}

type Config struct {
	APIID            int                  `json:"apiId,omitempty"`
	APIHashEnc       string               `json:"apiHashEnc,omitempty"`
	SessionEnc       string               `json:"sessionEnc,omitempty"`
	EncPassphraseEnc string               `json:"encPassphraseEnc,omitempty"`
	EncSalt          string               `json:"encSalt,omitempty"`
	EncFingerprint   string               `json:"encFingerprint,omitempty"`
	EncEnabled       bool                 `json:"encEnabled"`
	Channel          *telegram.ChannelRef `json:"channel,omitempty"`
	LastBackupMsgID  int                  `json:"lastBackupMsgId,omitempty"`
	Letter           string               `json:"letter,omitempty"`
	CacheDir         string               `json:"cacheDir,omitempty"`
	CacheMode        string               `json:"cacheMode,omitempty"` // "minimal" | "writes"
	CacheSizeGB      int                  `json:"cacheSizeGB,omitempty"`
	AutoMount        bool                 `json:"autoMount"`
	WizardDone       bool                 `json:"wizardDone"`
	Lang             string               `json:"lang,omitempty"`

	// Runtime-only decrypted secrets (never serialized)
	apiHash       string
	sessionData   []byte
	encPassphrase string
}

type QRState struct {
	DataURL string `json:"dataUrl"`
	Expires int64  `json:"expires"`
}

type MountedInfo struct {
	Letter    string `json:"letter"`
	Mode      string `json:"mode"`
	CacheMode string `json:"cacheMode,omitempty"`
}

type EncryptionInfo struct {
	Enabled        bool `json:"enabled"`
	HasKey         bool `json:"hasKey"`
	EncryptedFiles int  `json:"encryptedFiles"`
}

type DirectUploadState struct {
	Active       bool   `json:"active"`
	TotalFiles   int    `json:"totalFiles"`
	DoneFiles    int    `json:"doneFiles"`
	SkippedFiles int    `json:"skippedFiles"`
	CurrentFile  string `json:"currentFile"`
	CurrentDone  int64  `json:"currentDone"`
	CurrentTotal int64  `json:"currentTotal"`
}

type AppState struct {
	Version     string              `json:"version"`
	Update      *UpdateInfo         `json:"update"`
	Status      string              `json:"status"`
	WizardDone  bool                `json:"wizardDone"`
	Lang        string              `json:"lang"`
	HasAPI      bool                `json:"hasApi"`
	APIID       string              `json:"apiId"`
	User        *telegram.UserInfo  `json:"user"`
	QR          *QRState            `json:"qr"`
	Channel     string              `json:"channel"`
	Mounted     *MountedInfo        `json:"mounted"`
	Letter      string              `json:"letter"`
	CacheDir     string             `json:"cacheDir"`
	CacheMode    string             `json:"cacheMode"`
	CacheSizeGB  int                `json:"cacheSizeGB"`
	AutoMount   bool                `json:"autoMount"`
	AutoStart   bool                `json:"autoStart"`
	FreeLetters []string            `json:"freeLetters"`
	WinFsp      bool                `json:"winfsp"`
	HasRclone   bool                `json:"hasRclone"`
	Encryption  EncryptionInfo      `json:"encryption"`
	Stats        index.Stats        `json:"stats"`
	Activity     []webdav.Activity  `json:"activity"`
	DirectUpload *DirectUploadState `json:"directUpload"`
	Logs         []string           `json:"logs"`
	DataDir      string             `json:"dataDir"`
}

type App struct {
	ctx        context.Context
	mu         sync.Mutex
	dataDir    string
	configFile string
	logFile    string
	cfg        Config
	masterKey  []byte

	tg      *telegram.Client
	idx     *index.Store
	srv     *webdav.Server
	mounter *mount.Mounter
	token   string

	status   string
	user     *telegram.UserInfo
	qr       *QRState
	qrCancel context.CancelFunc
	logs     []string

	backupTimer      *time.Timer
	backingUp        bool
	quitting         bool
	updateInfo       *UpdateInfo
	directCancel     context.CancelFunc
	directState      *DirectUploadState
	pickingDirect    bool
	pendingIndexSalt string

	emitMu    sync.Mutex
	lastEmit  time.Time
	emitTimer *time.Timer
}

func NewApp() *App {
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		base = "."
	}
	dataDir := filepath.Join(base, "TeleDisk")
	_ = os.MkdirAll(dataDir, 0o755)
	a := &App{
		dataDir:    dataDir,
		configFile: filepath.Join(dataDir, "config.json"),
		logFile:    filepath.Join(dataDir, "teledisk.log"),
		status:     "bagli-degil",
	}
	a.loadConfig()
	a.idx = index.NewStore(filepath.Join(dataDir, "index.json"), func() {
		a.scheduleBackup()
		a.emitState()
	})
	cacheDir := a.cfg.CacheDir
	if cacheDir == "" {
		cacheDir = mount.BestCacheDir(filepath.Join(dataDir, "rclone-cache"))
	}
	a.mounter = mount.NewMounter(
		filepath.Join(dataDir, "bin"),
		cacheDir,
		a.log,
		func() {
			a.mu.Lock()
			if a.status == "baglandi" {
				a.status = "bagli"
			}
			a.mu.Unlock()
			a.log("Sürücü beklenmedik şekilde ayrıldı.")
			a.emitState()
		},
	)
	return a
}

func (a *App) WebviewDir() string {
	dir := filepath.Join(a.dataDir, "webview")
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

func (a *App) showMainWindow() {
	if a.ctx != nil {
		runtime.WindowUnminimise(a.ctx)
		runtime.WindowShow(a.ctx)
	}
}

func redactFileHint(p string) string {
	ext := strings.ToLower(filepath.Ext(p))
	if ext == "" {
		return "dosya"
	}
	return ext
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	autostart.RefreshIfEnabled()
	a.startTray()
	go a.resume()
	go func() {
		_, _ = a.CheckUpdates()
	}()
}

func (a *App) beforeClose(ctx context.Context) bool {
	a.mu.Lock()
	q := a.quitting
	a.mu.Unlock()
	if q {
		return false
	}
	runtime.WindowHide(ctx)
	return true
}

func (a *App) QuitFromTray() {
	a.mu.Lock()
	a.quitting = true
	a.mu.Unlock()
	a.stopTray()
	if a.ctx != nil {
		runtime.Quit(a.ctx)
	}
}

func (a *App) shutdown(_ context.Context) {
	a.CancelDirectUpload()
	a.mu.Lock()
	if a.qrCancel != nil {
		a.qrCancel()
		a.qrCancel = nil
	}
	if a.backupTimer != nil {
		a.backupTimer.Stop()
		a.backupTimer = nil
	}
	srv := a.srv
	tg := a.tg
	a.srv = nil
	a.tg = nil
	a.mu.Unlock()

	a.emitMu.Lock()
	if a.emitTimer != nil {
		a.emitTimer.Stop()
		a.emitTimer = nil
	}
	a.emitMu.Unlock()

	a.stopTray()
	_ = a.mounter.Unmount()
	if srv != nil {
		_ = srv.Close()
	}
	if a.idx != nil {
		_ = a.idx.SaveNow()
	}
	if tg != nil {
		tg.Disconnect()
	}
}

func (a *App) log(msg string) {
	line := fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), msg)
	a.mu.Lock()
	a.logs = append(a.logs, line)
	if len(a.logs) > 250 {
		a.logs = a.logs[len(a.logs)-250:]
	}
	a.mu.Unlock()
	if f, err := os.OpenFile(a.logFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		_, _ = f.WriteString(line + "\r\n")
		_ = f.Close()
	}
	a.emitState()
}

const emitMinInterval = 150 * time.Millisecond

func (a *App) emitState() {
	if a.ctx == nil {
		return
	}
	a.emitMu.Lock()
	elapsed := time.Since(a.lastEmit)
	if elapsed >= emitMinInterval {
		a.lastEmit = time.Now()
		if a.emitTimer != nil {
			a.emitTimer.Stop()
			a.emitTimer = nil
		}
		a.emitMu.Unlock()
		runtime.EventsEmit(a.ctx, "state", a.GetState())
		return
	}
	if a.emitTimer == nil {
		wait := emitMinInterval - elapsed
		a.emitTimer = time.AfterFunc(wait, func() {
			a.emitMu.Lock()
			a.emitTimer = nil
			a.lastEmit = time.Now()
			a.emitMu.Unlock()
			if a.ctx != nil {
				runtime.EventsEmit(a.ctx, "state", a.GetState())
			}
		})
	}
	a.emitMu.Unlock()
}

func (a *App) loadConfig() {
	a.cfg = Config{Letter: "T", CacheSizeGB: 10, AutoMount: true, Lang: "tr"}
	raw, err := os.ReadFile(a.configFile)
	if err != nil {
		return
	}
	_ = json.Unmarshal(raw, &a.cfg)
	if a.cfg.Letter == "" {
		a.cfg.Letter = "T"
	}
	if a.cfg.CacheSizeGB < 1 {
		a.cfg.CacheSizeGB = 10
	}
	if a.cfg.CacheMode != "writes" {
		a.cfg.CacheMode = "minimal"
	}
	if a.cfg.Lang == "" {
		a.cfg.Lang = "tr"
	}
	if a.cfg.APIHashEnc != "" {
		if s, err := crypto.UnprotectString(a.cfg.APIHashEnc); err == nil {
			a.cfg.apiHash = s
		}
	}
	if a.cfg.SessionEnc != "" {
		if s, err := crypto.UnprotectString(a.cfg.SessionEnc); err == nil {
			if b, err := base64.StdEncoding.DecodeString(s); err == nil {
				a.cfg.sessionData = b
			}
		}
	}
	if a.cfg.EncPassphraseEnc != "" {
		if s, err := crypto.UnprotectString(a.cfg.EncPassphraseEnc); err == nil {
			a.cfg.encPassphrase = s
			if a.cfg.EncSalt != "" {
				if mk, err := crypto.DeriveMasterKey(s, a.cfg.EncSalt); err == nil {
					a.masterKey = mk
				}
			}
		}
	}
}

func (a *App) saveConfigLocked() {
	out := a.cfg
	if a.cfg.apiHash != "" {
		if enc, err := crypto.ProtectString(a.cfg.apiHash); err == nil {
			out.APIHashEnc = enc
		}
	} else {
		out.APIHashEnc = ""
	}
	if len(a.cfg.sessionData) > 0 {
		if enc, err := crypto.ProtectString(base64.StdEncoding.EncodeToString(a.cfg.sessionData)); err == nil {
			out.SessionEnc = enc
		}
	} else {
		out.SessionEnc = ""
	}
	if a.cfg.encPassphrase != "" {
		if enc, err := crypto.ProtectString(a.cfg.encPassphrase); err == nil {
			out.EncPassphraseEnc = enc
		}
	} else {
		out.EncPassphraseEnc = ""
	}
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return
	}
	tmp := a.configFile + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		_ = os.Rename(tmp, a.configFile)
	}
}

func (a *App) hasAPILocked() bool {
	return a.cfg.APIID > 0 && len(a.cfg.apiHash) == 32
}

func (a *App) GetState() AppState {
	a.mu.Lock()
	defer a.mu.Unlock()
	letter, mode := a.mounter.Status()
	var mounted *MountedInfo
	if letter != "" {
		mounted = &MountedInfo{Letter: letter, Mode: mode, CacheMode: a.mounter.ActiveCacheMode()}
	}
	st := a.idx.Stats()
	chTitle := ""
	if a.cfg.Channel != nil {
		chTitle = a.cfg.Channel.Title
	}
	var acts []webdav.Activity
	if a.srv != nil {
		acts = a.srv.Activities()
	}
	apiIDStr := ""
	if a.cfg.APIID > 0 {
		apiIDStr = strconv.Itoa(a.cfg.APIID)
	}
	return AppState{
		Version:     AppVersion,
		Update:      a.updateInfo,
		Status:      a.status,
		WizardDone:  a.cfg.WizardDone,
		Lang:        a.cfg.Lang,
		HasAPI:      a.hasAPILocked(),
		APIID:       apiIDStr,
		User:        a.user,
		QR:          a.qr,
		Channel:     chTitle,
		Mounted:     mounted,
		Letter:      a.cfg.Letter,
		CacheDir:    a.mounter.CacheDir(),
		CacheMode:   a.cfg.CacheMode,
		CacheSizeGB: a.cfg.CacheSizeGB,
		AutoMount:   a.cfg.AutoMount,
		AutoStart:   autostart.IsEnabled(),
		FreeLetters: mount.FreeLetters(letter),
		WinFsp:      mount.WinFspInstalled(),
		HasRclone:   a.mounter.HasRclone(),
		Encryption: EncryptionInfo{
			Enabled:        a.cfg.EncEnabled && len(a.masterKey) == 32,
			HasKey:         len(a.masterKey) == 32,
			EncryptedFiles: st.Encrypted,
		},
		Stats:        st,
		Activity:     acts,
		DirectUpload: a.copyDirectStateLocked(),
		Logs:         append([]string(nil), a.logs...),
		DataDir:      a.dataDir,
	}
}

func (a *App) SetLang(lang string) {
	if lang != "tr" && lang != "en" {
		return
	}
	a.mu.Lock()
	a.cfg.Lang = lang
	a.saveConfigLocked()
	a.mu.Unlock()
	a.emitState()
}

var hex32Re = regexp.MustCompile(`^[a-fA-F0-9]{32}$`)

func (a *App) SaveAPI(apiIDStr, apiHash string) error {
	id, err := strconv.Atoi(strings.TrimSpace(apiIDStr))
	if err != nil || id <= 0 {
		return errors.New("API ID yalnızca pozitif rakamlardan oluşmalıdır")
	}
	hash := strings.TrimSpace(apiHash)
	if !hex32Re.MatchString(hash) {
		return errors.New("API Hash 32 karakterli hex dizisi olmalıdır")
	}
	a.mu.Lock()
	a.cfg.APIID = id
	a.cfg.apiHash = hash
	a.saveConfigLocked()
	a.mu.Unlock()
	a.log("Telegram API anahtarları kaydedildi.")
	return nil
}

func (a *App) newTGClient(useSavedSession bool) (*telegram.Client, error) {
	a.mu.Lock()
	if !a.hasAPILocked() {
		a.mu.Unlock()
		return nil, errors.New("önce Telegram API bilgilerini girin")
	}
	oldTG := a.tg
	a.tg = nil
	var initial []byte
	if useSavedSession {
		initial = append([]byte(nil), a.cfg.sessionData...)
	}
	apiID := a.cfg.APIID
	apiHash := a.cfg.apiHash
	a.mu.Unlock()

	if oldTG != nil {
		oldTG.Disconnect()
	}

	client := telegram.NewClient(apiID, apiHash, initial, func(sess []byte) {
		a.mu.Lock()
		a.cfg.sessionData = sess
		a.saveConfigLocked()
		a.mu.Unlock()
	}, a.log)

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	if err := client.Connect(ctx); err != nil {
		return nil, err
	}

	a.mu.Lock()
	a.tg = client
	a.mu.Unlock()
	return client, nil
}

func (a *App) resume() {
	a.mu.Lock()
	canResume := a.hasAPILocked() && len(a.cfg.sessionData) > 0
	if canResume {
		a.status = "baglaniyor"
	}
	a.mu.Unlock()
	a.emitState()
	if !canResume {
		return
	}
	a.log("Kayıtlı oturumla Telegram'a bağlanılıyor...")
	client, err := a.newTGClient(true)
	if err != nil {
		a.mu.Lock()
		a.status = "bagli-degil"
		a.mu.Unlock()
		a.log("Bağlantı hatası (oturumunuz korundu): " + err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ok, err := client.IsAuthorized(ctx)
	if err != nil {
		if telegram.IsPermanentAuthError(err) {
			a.mu.Lock()
			a.cfg.sessionData = nil
			a.saveConfigLocked()
			a.status = "bagli-degil"
			a.mu.Unlock()
			a.log("Telegram oturumu geçersiz. Lütfen tekrar giriş yapın.")
			return
		}
		a.mu.Lock()
		a.status = "bagli-degil"
		a.mu.Unlock()
		a.log("Telegram bağlantısı kurulamadı (ağ hatası — oturumunuz korundu): " + err.Error())
		return
	}
	if !ok {
		a.mu.Lock()
		a.cfg.sessionData = nil
		a.saveConfigLocked()
		a.status = "bagli-degil"
		a.mu.Unlock()
		a.log("Telegram oturumu geçersiz. Lütfen tekrar giriş yapın.")
		return
	}
	if err := a.afterLogin(); err != nil {
		a.mu.Lock()
		a.status = "bagli-degil"
		a.mu.Unlock()
		a.log("Oturum başlatma hatası: " + err.Error())
	}
}

func (a *App) StartQR() error {
	a.mu.Lock()
	if a.qrCancel != nil || a.status == "baglaniyor" {
		a.mu.Unlock()
		return nil
	}
	qrCtx, cancel := context.WithCancel(context.Background())
	a.qrCancel = cancel
	a.status = "qr-bekleniyor"
	a.mu.Unlock()
	a.emitState()

	go func() {
		defer func() {
			a.mu.Lock()
			a.qrCancel = nil
			a.qr = nil
			a.mu.Unlock()
			a.emitState()
		}()
		client, err := a.newTGClient(false)
		if err != nil {
			a.mu.Lock()
			if a.status == "qr-bekleniyor" {
				a.status = "bagli-degil"
			}
			a.mu.Unlock()
			a.log("QR başlatma hatası: " + err.Error())
			return
		}
		needPwd, err := client.QRLogin(qrCtx, func(dataURL string, expiresMs int64) {
			a.mu.Lock()
			a.qr = &QRState{DataURL: dataURL, Expires: expiresMs}
			a.mu.Unlock()
			a.emitState()
		})
		if err != nil {
			a.mu.Lock()
			if a.status == "qr-bekleniyor" {
				a.status = "bagli-degil"
			}
			a.mu.Unlock()
			if !errors.Is(err, context.Canceled) {
				a.log("QR giriş hatası: " + err.Error())
			}
			return
		}
		if needPwd {
			a.mu.Lock()
			a.status = "sifre-bekleniyor"
			a.mu.Unlock()
			a.emitState()
			return
		}
		if err := a.afterLogin(); err != nil {
			a.log("Giriş sonrası hata: " + err.Error())
		}
	}()
	return nil
}

func (a *App) CancelQR() {
	a.mu.Lock()
	if a.qrCancel != nil {
		a.qrCancel()
		a.qrCancel = nil
	}
	a.qr = nil
	if a.status == "qr-bekleniyor" {
		a.status = "bagli-degil"
	}
	a.mu.Unlock()
	a.emitState()
}

func (a *App) ResetLogin() {
	a.mu.Lock()
	if a.qrCancel != nil {
		a.qrCancel()
		a.qrCancel = nil
	}
	a.qr = nil
	if a.status == "qr-bekleniyor" || a.status == "kod-bekleniyor" || a.status == "sifre-bekleniyor" {
		a.status = "bagli-degil"
	}
	a.mu.Unlock()
	a.emitState()
}

func (a *App) SendCode(phone string) (bool, error) {
	a.CancelQR()
	clean := normalizePhone(phone)
	if clean == "" {
		return false, errors.New("geçersiz telefon numarası (örn: +90 555 123 4567)")
	}
	client, err := a.newTGClient(false)
	if err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	viaApp, err := client.SendCode(ctx, clean)
	if err != nil {
		return false, err
	}
	a.mu.Lock()
	a.status = "kod-bekleniyor"
	a.mu.Unlock()
	a.log("Doğrulama kodu gönderildi: " + clean)
	return viaApp, nil
}

func (a *App) SignIn(code string) (bool, error) {
	a.mu.Lock()
	client := a.tg
	a.mu.Unlock()
	if client == nil {
		return false, errors.New("önce doğrulama kodu isteyin")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	needPwd, err := client.SignIn(ctx, code)
	if err != nil {
		return false, err
	}
	if needPwd {
		a.mu.Lock()
		a.status = "sifre-bekleniyor"
		a.mu.Unlock()
		a.emitState()
		return true, nil
	}
	return false, a.afterLogin()
}

func (a *App) CheckPassword(password string) error {
	a.mu.Lock()
	client := a.tg
	a.mu.Unlock()
	if client == nil {
		return errors.New("aktif Telegram bağlantısı yok")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	if err := client.CheckPassword(ctx, password); err != nil {
		return err
	}
	return a.afterLogin()
}

func (a *App) afterLogin() error {
	a.mu.Lock()
	client := a.tg
	savedCh := a.cfg.Channel
	a.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	me, err := client.Me(ctx)
	if err != nil {
		return err
	}
	ch, created, err := client.EnsureChannel(ctx, savedCh)
	if err != nil {
		return err
	}

	a.mu.Lock()
	a.user = me
	a.qr = nil
	a.cfg.Channel = ch
	a.saveConfigLocked()
	a.mu.Unlock()

	a.log(fmt.Sprintf("Bağlandı: %s (Depo kanalı: %s)", me.Name, ch.Title))
	a.loadIndex(ctx, created)

	if err := a.startServer(); err != nil {
		return err
	}

	a.mu.Lock()
	a.status = "bagli"
	autoMount := a.cfg.WizardDone && a.cfg.AutoMount
	letter := a.cfg.Letter
	a.mu.Unlock()
	a.emitState()

	if autoMount {
		go func() {
			if _, err := a.Mount(letter); err != nil {
				a.log("Otomatik bağlama hatası: " + err.Error())
			}
		}()
	}
	return nil
}

func (a *App) loadIndex(ctx context.Context, fresh bool) {
	hasLocal := a.idx.Load()
	if fresh {
		if !hasLocal {
			_ = a.idx.SaveNow()
		}
		return
	}
	a.mu.Lock()
	known := 0
	if hasLocal {
		known = a.cfg.LastBackupMsgID
	}
	mk := a.masterKey
	tgClient := a.tg
	a.mu.Unlock()
	if tgClient == nil {
		return
	}

	msgID, snap, encSalt, same, err := tgClient.FindLatestIndex(ctx, known, mk)
	if encSalt != "" {
		a.mu.Lock()
		if a.cfg.EncSalt == "" {
			a.pendingIndexSalt = encSalt
		}
		a.mu.Unlock()
	}
	if err != nil {
		a.log("Telegram indeks yedeği okunamadı: " + err.Error())
		return
	}
	if snap != nil && !same && (!hasLocal || snap.Rev > a.idx.Rev()) {
		a.idx.FromSnapshot(snap)
		_ = a.idx.SaveNow()
		a.mu.Lock()
		a.cfg.LastBackupMsgID = msgID
		a.saveConfigLocked()
		a.mu.Unlock()
		a.log(fmt.Sprintf("İndeks Telegram'dan geri yüklendi (%d dosya).", a.idx.Stats().Files))
	}
}

func (a *App) startServer() error {
	a.mu.Lock()
	if a.srv != nil {
		a.mu.Unlock()
		return nil
	}
	tokBytes := make([]byte, 24)
	_, _ = rand.Read(tokBytes)
	a.token = hex.EncodeToString(tokBytes)
	srv := webdav.NewServer(
		a.idx,
		a.tg,
		filepath.Join(a.mounter.CacheDir(), "temp"),
		a.token,
		a.log,
		a.emitState,
		func() webdav.EncryptionState {
			a.mu.Lock()
			defer a.mu.Unlock()
			return webdav.EncryptionState{
				Enabled:   a.cfg.EncEnabled && len(a.masterKey) == 32,
				MasterKey: a.masterKey,
			}
		},
	)
	a.srv = srv
	a.mu.Unlock()

	port, err := srv.Start()
	if err != nil {
		return err
	}
	a.log(fmt.Sprintf("Yerel WebDAV sunucusu hazır: 127.0.0.1:%d", port))
	return nil
}

func (a *App) ConfigureEncryption(enabled bool, passphrase string) error {
	a.mu.Lock()
	needRestoreIndex := false
	if enabled {
		if passphrase != "" {
			if len(passphrase) < 6 {
				a.mu.Unlock()
				return errors.New("şifreleme parolası en az 6 karakter olmalıdır")
			}
			salt := a.cfg.EncSalt
			if salt == "" && a.pendingIndexSalt != "" {
				salt = a.pendingIndexSalt
			}
			if salt == "" {
				var err error
				salt, err = crypto.GenerateSaltHex(16)
				if err != nil {
					a.mu.Unlock()
					return err
				}
			}
			mk, err := crypto.DeriveMasterKey(passphrase, salt)
			if err != nil {
				a.mu.Unlock()
				return err
			}
			fp := crypto.KeyFingerprint(mk)
			if a.cfg.EncFingerprint != "" && a.cfg.EncFingerprint != fp {
				a.mu.Unlock()
				return errors.New("girilen parola mevcut şifreli dosyalarınızın anahtarıyla eşleşmiyor")
			}
			a.cfg.EncSalt = salt
			a.cfg.EncFingerprint = fp
			a.cfg.encPassphrase = passphrase
			a.masterKey = mk
			a.pendingIndexSalt = ""
			needRestoreIndex = a.tg != nil && a.idx.Rev() == 0
		}
		if len(a.masterKey) != 32 {
			a.mu.Unlock()
			return errors.New("şifrelemeyi açmak için bir parola belirleyin")
		}
		a.cfg.EncEnabled = true
		a.saveConfigLocked()
		a.mu.Unlock()
		a.log("AES-256-CTR uçtan uca şifreleme AKTİF.")
		if needRestoreIndex {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			a.loadIndex(ctx, false)
			cancel()
		}
	} else {
		a.cfg.EncEnabled = false
		a.saveConfigLocked()
		a.mu.Unlock()
		a.log("Yeni yüklemeler için şifreleme kapatıldı.")
	}
	a.emitState()
	return nil
}

func (a *App) PrepareComponents() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if !a.mounter.HasRclone() {
		if err := a.mounter.DownloadRclone(ctx); err != nil {
			return err
		}
		a.emitState()
	}
	if !mount.WinFspInstalled() {
		if err := a.mounter.InstallWinFsp(ctx); err != nil {
			return err
		}
		a.emitState()
	}
	return nil
}

func (a *App) Mount(letter string) (string, error) {
	a.mu.Lock()
	srv := a.srv
	token := a.token
	cacheGB := a.cfg.CacheSizeGB
	cacheMode := a.cfg.CacheMode
	if letter == "" {
		letter = a.cfg.Letter
	}
	a.mu.Unlock()
	if srv == nil {
		return "", errors.New("önce Telegram hesabınıza bağlanın")
	}
	l, mode, err := a.mounter.Mount(letter, srv.Port(), token, cacheGB, cacheMode)
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	a.cfg.Letter = l
	a.status = "baglandi"
	a.saveConfigLocked()
	a.mu.Unlock()
	a.log(fmt.Sprintf("%s: sürücüsü bağlandı (%s).", l, mode))
	a.emitState()
	return l, nil
}

func (a *App) Unmount() error {
	if err := a.mounter.Unmount(); err != nil {
		return err
	}
	a.mu.Lock()
	if a.status == "baglandi" {
		a.status = "bagli"
	}
	a.mu.Unlock()
	a.log("Sürücü bağlantısı kesildi.")
	a.emitState()
	return nil
}

func (a *App) OpenDrive() {
	l, _ := a.mounter.Status()
	if l != "" {
		_ = exec.Command("explorer.exe", l+`:\`).Start()
	}
}

func (a *App) OpenURL(urlStr string) {
	if strings.HasPrefix(urlStr, "https://") {
		_ = exec.Command("explorer.exe", urlStr).Start()
	}
}

func (a *App) OpenDataDir() {
	_ = exec.Command("explorer.exe", a.dataDir).Start()
}

func (a *App) SaveSettings(autoMount bool, autoStart bool, cacheSizeGB int, cacheDir string, cacheMode string) error {
	if cacheSizeGB < 1 {
		cacheSizeGB = 1
	}
	if cacheSizeGB > 500 {
		cacheSizeGB = 500
	}
	if cacheMode != "writes" {
		cacheMode = "minimal"
	}
	if err := autostart.SetEnabled(autoStart); err != nil {
		return fmt.Errorf("başlangıç ayarı kaydedilemedi: %w", err)
	}
	cacheDir = strings.TrimSpace(cacheDir)
	a.mu.Lock()
	mountChanged := a.cfg.CacheMode != cacheMode ||
		a.cfg.CacheSizeGB != cacheSizeGB ||
		(cacheDir != "" && a.cfg.CacheDir != cacheDir)
	a.cfg.AutoMount = autoMount
	a.cfg.CacheSizeGB = cacheSizeGB
	a.cfg.CacheMode = cacheMode
	if cacheDir != "" {
		a.cfg.CacheDir = cacheDir
		a.mounter.SetCacheDir(cacheDir)
		if a.srv != nil {
			a.srv.SetTempDir(filepath.Join(cacheDir, "temp"))
		}
	}
	a.saveConfigLocked()
	busyDirect := a.directState != nil && a.directState.Active
	srv := a.srv
	a.mu.Unlock()

	if mountChanged {
		mountedLetter, _ := a.mounter.Status()
		if mountedLetter != "" {
			if busyDirect || (srv != nil && srv.HasActiveUploads()) {
				a.log(fmt.Sprintf("Ayarlar kaydedildi (Yazma Modu: %s). Aktif yükleme bittiğinde sürücüyü ayırıp tekrar bağlayın.", cacheMode))
			} else {
				_ = a.Unmount()
				for i := 0; i < 10 && mount.DriveExists(mountedLetter); i++ {
					time.Sleep(200 * time.Millisecond)
				}
				if _, err := a.Mount(mountedLetter); err != nil {
					a.log("Ayarlar kaydedildi ancak sürücü yeniden bağlanamadı: " + err.Error())
				} else {
					a.log(fmt.Sprintf("Ayarlar kaydedildi ve %s: sürücüsü yeni ayarlarla (%s) yeniden bağlandı.", mountedLetter, cacheMode))
				}
			}
		} else {
			a.log(fmt.Sprintf("Ayarlar kaydedildi (Yazma Modu: %s).", cacheMode))
		}
	}
	a.emitState()
	return nil
}

func (a *App) PickCacheDir() (string, error) {
	if a.ctx == nil {
		return "", nil
	}
	return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title:            "Önbellek Klasörü Seçin / Select Cache Folder",
		DefaultDirectory: a.mounter.CacheDir(),
	})
}

func (a *App) ClearCache() error {
	a.mu.Lock()
	busyDirect := a.directState != nil && a.directState.Active
	srv := a.srv
	a.mu.Unlock()
	if busyDirect || (srv != nil && srv.HasActiveUploads()) {
		return errors.New("aktif yükleme devam ederken önbellek temizlenemez")
	}

	mountedLetter, _ := a.mounter.Status()
	if mountedLetter != "" {
		_ = a.Unmount()
	}

	if err := a.mounter.ClearCache(); err != nil {
		return err
	}
	// Aktif ve eski tüm önbellek / geçici klasörleri temizle
	_ = os.RemoveAll(filepath.Join(a.mounter.CacheDir(), "temp"))
	_ = os.RemoveAll(filepath.Join(a.dataDir, "cache", "vfs"))
	_ = os.RemoveAll(filepath.Join(a.dataDir, "cache", "vfsMeta"))
	_ = os.RemoveAll(filepath.Join(a.dataDir, "rclone-cache"))
	_ = os.RemoveAll(filepath.Join(a.dataDir, "temp"))

	// Geçici klasörleri yeniden oluştur (BackupIndex ve WebDAV için)
	_ = os.MkdirAll(filepath.Join(a.mounter.CacheDir(), "temp"), 0o755)
	_ = os.MkdirAll(filepath.Join(a.dataDir, "temp"), 0o755)

	// Eski sürüm WebView2 klasörlerini (%APPDATA%\TeleDisk-v*.exe) ve açık log geçmişini temizle
	if roaming := filepath.Dir(a.dataDir); roaming != "" {
		if matches, err := filepath.Glob(filepath.Join(roaming, "TeleDisk-v*.exe")); err == nil {
			for _, m := range matches {
				_ = os.RemoveAll(m)
			}
		}
	}
	a.mu.Lock()
	a.logs = nil
	a.mu.Unlock()
	_ = os.Remove(a.logFile)

	a.log("Yerel önbellek ve günlük izleri temizlendi.")
	if mountedLetter != "" {
		for i := 0; i < 10 && mount.DriveExists(mountedLetter); i++ {
			time.Sleep(200 * time.Millisecond)
		}
		if _, err := a.Mount(mountedLetter); err != nil {
			a.log("Önbellek temizlendi ancak sürücü yeniden bağlanamadı: " + err.Error())
		}
	}
	return nil
}

func (a *App) CheckUpdates() (*UpdateInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, GitHubReleaseAPI, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "TeleDisk/"+AppVersion)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var rel struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return nil, err
	}
	latest := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
	info := &UpdateInfo{
		Available: isNewerVersion(latest, AppVersion),
		Current:   "v" + AppVersion,
		Latest:    "v" + latest,
		URL:       rel.HTMLURL,
	}
	a.mu.Lock()
	a.updateInfo = info
	a.mu.Unlock()
	a.emitState()
	return info, nil
}

func isNewerVersion(latest, current string) bool {
	lp := strings.Split(latest, ".")
	cp := strings.Split(current, ".")
	for i := 0; i < 3; i++ {
		var lv, cv int
		if i < len(lp) {
			lv, _ = strconv.Atoi(lp[i])
		}
		if i < len(cp) {
			cv, _ = strconv.Atoi(cp[i])
		}
		if lv > cv {
			return true
		}
		if lv < cv {
			return false
		}
	}
	return false
}

func (a *App) FinishWizard() {
	a.mu.Lock()
	a.cfg.WizardDone = true
	a.saveConfigLocked()
	a.mu.Unlock()
	a.emitState()
}

func (a *App) scheduleBackup() {
	a.mu.Lock()
	if a.backupTimer != nil {
		a.backupTimer.Stop()
	}
	a.backupTimer = time.AfterFunc(20*time.Second, func() {
		_ = a.BackupNow()
	})
	a.mu.Unlock()
}

func (a *App) BackupNow() error {
	a.mu.Lock()
	if a.tg == nil || a.backingUp {
		a.mu.Unlock()
		return nil
	}
	a.backingUp = true
	oldID := a.cfg.LastBackupMsgID
	mk := a.masterKey
	encSalt := a.cfg.EncSalt
	tgClient := a.tg
	a.mu.Unlock()

	defer func() {
		a.mu.Lock()
		a.backingUp = false
		a.mu.Unlock()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	snap := a.idx.ToSnapshot()
	newID, err := tgClient.BackupIndex(ctx, snap, encSalt, mk)
	if err != nil {
		a.log("İndeks yedekleme hatası: " + err.Error())
		return err
	}
	a.mu.Lock()
	a.cfg.LastBackupMsgID = newID
	a.saveConfigLocked()
	a.mu.Unlock()
	if oldID != 0 && oldID != newID {
		_ = tgClient.DeleteMessages(ctx, []int{oldID})
	}
	a.log(fmt.Sprintf("İndeks Telegram'a yedeklendi (rev %d).", snap.Rev))
	return nil
}

func (a *App) Logout() error {
	a.CancelDirectUpload()
	a.mu.Lock()
	if a.backupTimer != nil {
		a.backupTimer.Stop()
		a.backupTimer = nil
	}
	srv := a.srv
	tg := a.tg
	a.srv = nil
	a.tg = nil
	a.mu.Unlock()

	_ = a.mounter.Unmount()
	if srv != nil {
		_ = srv.Close()
	}
	if tg != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = tg.Logout(ctx)
		cancel()
		tg.Disconnect()
	}
	a.mu.Lock()
	a.cfg.sessionData = nil
	a.cfg.Channel = nil
	a.cfg.LastBackupMsgID = 0
	a.cfg.WizardDone = false
	a.cfg.EncEnabled = false
	a.cfg.EncSalt = ""
	a.cfg.EncFingerprint = ""
	a.cfg.EncPassphraseEnc = ""
	a.cfg.encPassphrase = ""
	a.masterKey = nil
	a.pendingIndexSalt = ""
	a.saveConfigLocked()
	a.user = nil
	a.status = "bagli-degil"
	a.mu.Unlock()
	_ = os.Remove(filepath.Join(a.dataDir, "index.json"))
	a.idx.Reset()
	a.emitState()
	return nil
}

func (a *App) copyDirectStateLocked() *DirectUploadState {
	if a.directState == nil {
		return nil
	}
	cp := *a.directState
	return &cp
}

type directItem struct {
	srcPath    string
	remotePath string
}

func (a *App) UploadFiles(remoteDir string) error {
	if a.ctx == nil {
		return errors.New("uygulama hazır değil")
	}
	a.mu.Lock()
	if a.tg == nil {
		a.mu.Unlock()
		return errors.New("önce Telegram hesabınıza bağlanın")
	}
	if a.pickingDirect || (a.directState != nil && a.directState.Active) {
		a.mu.Unlock()
		return errors.New("zaten devam eden bir doğrudan yükleme var")
	}
	a.pickingDirect = true
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.pickingDirect = false
		a.mu.Unlock()
	}()

	files, err := runtime.OpenMultipleFilesDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Telegram'a Yüklenecek Dosyaları Seçin / Select Files to Upload",
	})
	if err != nil || len(files) == 0 {
		return err
	}
	baseDir := index.Norm(remoteDir)
	var items []directItem
	for _, f := range files {
		rp := index.Norm(baseDir + "/" + filepath.Base(f))
		items = append(items, directItem{srcPath: f, remotePath: rp})
	}
	a.startDirectBatch(items)
	return nil
}

func (a *App) UploadFolder(remoteDir string) error {
	if a.ctx == nil {
		return errors.New("uygulama hazır değil")
	}
	a.mu.Lock()
	if a.tg == nil {
		a.mu.Unlock()
		return errors.New("önce Telegram hesabınıza bağlanın")
	}
	if a.pickingDirect || (a.directState != nil && a.directState.Active) {
		a.mu.Unlock()
		return errors.New("zaten devam eden bir doğrudan yükleme var")
	}
	a.pickingDirect = true
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.pickingDirect = false
		a.mu.Unlock()
	}()

	dir, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Telegram'a Yüklenecek Klasörü Seçin / Select Folder to Upload",
	})
	if err != nil || dir == "" {
		return err
	}
	rootName := filepath.Base(dir)
	baseDir := index.Norm(remoteDir)
	var items []directItem
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil || d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		rel, rerr := filepath.Rel(dir, p)
		if rerr != nil {
			return nil
		}
		rp := index.Norm(baseDir + "/" + rootName + "/" + filepath.ToSlash(rel))
		items = append(items, directItem{srcPath: p, remotePath: rp})
		return nil
	})
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return errors.New("seçilen klasörde yüklenecek dosya bulunamadı")
	}
	a.startDirectBatch(items)
	return nil
}

func (a *App) CancelDirectUpload() {
	a.mu.Lock()
	cancel := a.directCancel
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *App) startDirectBatch(items []directItem) {
	ctx, cancel := context.WithCancel(context.Background())
	a.mu.Lock()
	if a.directState != nil && a.directState.Active {
		a.mu.Unlock()
		cancel()
		return
	}
	a.directCancel = cancel
	a.directState = &DirectUploadState{
		Active:     true,
		TotalFiles: len(items),
	}
	a.mu.Unlock()
	a.log(fmt.Sprintf("Doğrudan yükleme başlatıldı: %d dosya (0 MB yerel önbellek).", len(items)))

	go func() {
		defer func() {
			a.mu.Lock()
			a.directCancel = nil
			if a.directState != nil {
				a.directState.Active = false
			}
			a.mu.Unlock()
			a.emitState()
		}()

		uploadedCount := 0
		skippedCount := 0
		for _, it := range items {
			if ctx.Err() != nil {
				a.log("Doğrudan yükleme kullanıcı tarafından iptal edildi.")
				if uploadedCount > 0 {
					go func() { _ = a.BackupNow() }()
				}
				return
			}
			st, err := os.Stat(it.srcPath)
			if err != nil {
				a.log(fmt.Sprintf("Dosya okunamadı (%s): %v", redactFileHint(it.srcPath), err))
				continue
			}
			a.mu.Lock()
			a.directState.CurrentFile = filepath.Base(it.srcPath)
			a.directState.CurrentDone = 0
			a.directState.CurrentTotal = st.Size()
			a.mu.Unlock()
			a.emitState()

			const maxRetries = 30
			var skipped bool
			var upErr error
			backoff := 3 * time.Second
			for attempt := 0; attempt <= maxRetries; attempt++ {
				if ctx.Err() != nil {
					a.log("Doğrudan yükleme kullanıcı tarafından iptal edildi.")
					if uploadedCount > 0 {
						go func() { _ = a.BackupNow() }()
					}
					return
				}
				lastEmit := time.Now()
				skipped, upErr = a.streamDirectFile(ctx, it.srcPath, it.remotePath, func(done int64) {
					if time.Since(lastEmit) > 350*time.Millisecond {
						lastEmit = time.Now()
						a.mu.Lock()
						if a.directState != nil {
							a.directState.CurrentDone = done
						}
						a.mu.Unlock()
						a.emitState()
					}
				})
				if upErr == nil {
					break
				}
				// Only treat as cancelled when the batch context itself was cancelled by the user
				if ctx.Err() != nil {
					a.log("Doğrudan yükleme iptal edildi.")
					if uploadedCount > 0 {
						go func() { _ = a.BackupNow() }()
					}
					return
				}
				if errors.Is(upErr, os.ErrNotExist) || attempt == maxRetries {
					break
				}
				if attempt == 0 || (attempt+1)%5 == 0 {
					a.log(fmt.Sprintf("Bağlantı kesildi, %v sonra yeniden deneniyor (%d/%d — %s): %v", backoff, attempt+1, maxRetries, redactFileHint(it.srcPath), upErr))
				}
				a.mu.Lock()
				if a.directState != nil {
					a.directState.CurrentFile = fmt.Sprintf("%s (yeniden deneniyor %d/%d...)", filepath.Base(it.srcPath), attempt+1, maxRetries)
					a.directState.CurrentDone = 0
				}
				a.mu.Unlock()
				a.emitState()

				timer := time.NewTimer(backoff)
				select {
				case <-timer.C:
				case <-ctx.Done():
					timer.Stop()
					a.log("Doğrudan yükleme iptal edildi.")
					if uploadedCount > 0 {
						go func() { _ = a.BackupNow() }()
					}
					return
				}
				if backoff < 30*time.Second {
					backoff += 5 * time.Second
					if backoff > 30*time.Second {
						backoff = 30 * time.Second
					}
				}
			}
			if upErr != nil {
				a.log(fmt.Sprintf("Doğrudan yükleme hatası (%s): %v", redactFileHint(it.remotePath), upErr))
				continue
			}
			a.mu.Lock()
			a.directState.DoneFiles++
			a.directState.CurrentDone = st.Size()
			if skipped {
				skippedCount++
				a.directState.SkippedFiles = skippedCount
			} else {
				uploadedCount++
			}
			a.mu.Unlock()
			a.emitState()
		}
		a.log(fmt.Sprintf("Doğrudan yükleme tamamlandı: %d yüklendi, %d zaten mevcut (atlandı).", uploadedCount, skippedCount))
		if uploadedCount > 0 {
			go func() { _ = a.BackupNow() }()
		}
	}()
}

func (a *App) streamDirectFile(ctx context.Context, srcPath, remotePath string, onProgress func(done int64)) (bool, error) {
	st, err := os.Stat(srcPath)
	if err != nil {
		return false, err
	}
	size := st.Size()
	if ex := a.idx.Get(remotePath); ex != nil && ex.Type == "file" && ex.Size == size {
		return true, nil
	}
	if err := a.idx.MkdirAll(index.ParentOf(remotePath)); err != nil {
		return false, err
	}
	if size == 0 {
		_, err := a.idx.PutFile(remotePath, 0, nil, nil)
		return false, err
	}

	f, err := os.Open(srcPath)
	if err != nil {
		return false, err
	}
	defer f.Close()

	a.mu.Lock()
	encEnabled := a.cfg.EncEnabled && len(a.masterKey) == 32
	mk := a.masterKey
	tgClient := a.tg
	a.mu.Unlock()
	if tgClient == nil {
		return false, errors.New("Telegram bağlantısı kesildi")
	}

	var encMeta *crypto.FileEncMeta
	if encEnabled {
		encMeta, err = crypto.NewFileEncMeta()
		if err != nil {
			return false, err
		}
	}

	idBytes := make([]byte, 6)
	_, _ = rand.Read(idBytes)
	idHex := hex.EncodeToString(idBytes)
	baseName := index.BaseOf(remotePath)

	numParts := int((size + webdav.PartSize - 1) / webdav.PartSize)
	var parts []index.Part
	var sent int64

	for i := 0; i < numParts; i++ {
		off := int64(i) * webdav.PartSize
		partLen := size - off
		if partLen > webdav.PartSize {
			partLen = webdav.PartSize
		}
		var reader io.Reader = io.NewSectionReader(f, off, partLen)
		var partName, caption string
		if encMeta != nil {
			stream, serr := crypto.NewCTRStreamAt(mk, encMeta, off)
			if serr != nil {
				return false, serr
			}
			reader = cipher.StreamReader{S: stream, R: reader}
			partName = fmt.Sprintf("td_%s_p%03d.enc", idHex, i+1)
			caption = "🔒 TeleDisk AES-256"
			if numParts > 1 {
				caption = fmt.Sprintf("🔒 TeleDisk AES-256 (%d/%d)", i+1, numParts)
			}
		} else {
			partName = baseName
			if numParts > 1 {
				partName = fmt.Sprintf("%s.part%03d", baseName, i+1)
			}
			caption = fmt.Sprintf("📁 %s", remotePath)
		}

		baseSent := sent
		msgID, sz, uerr := tgClient.UploadStream(ctx, reader, partLen, partName, caption, func(done int64) {
			if onProgress != nil {
				onProgress(baseSent + done)
			}
		})
		if uerr != nil {
			if len(parts) > 0 {
				var rollback []int
				for _, pt := range parts {
					rollback = append(rollback, pt.MsgID)
				}
				_ = tgClient.DeleteMessages(context.Background(), rollback)
			}
			return false, uerr
		}
		sent += sz
		parts = append(parts, index.Part{MsgID: msgID, Size: sz})
	}

	oldParts, err := a.idx.PutFile(remotePath, size, parts, encMeta)
	if err != nil {
		return false, err
	}
	if len(oldParts) > 0 {
		used := a.idx.UsedMsgIDs()
		var delIDs []int
		for _, pt := range oldParts {
			if _, ok := used[pt.MsgID]; !ok {
				delIDs = append(delIDs, pt.MsgID)
			}
		}
		if len(delIDs) > 0 {
			_ = tgClient.DeleteMessages(context.Background(), delIDs)
		}
	}
	return false, nil
}

func normalizePhone(p string) string {
	s := strings.TrimSpace(p)
	hasPlus := strings.HasPrefix(s, "+") || strings.HasPrefix(s, "00")
	var d strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			d.WriteRune(r)
		}
	}
	num := d.String()
	if strings.HasPrefix(s, "00") && len(num) >= 2 {
		num = num[2:]
	}
	if !hasPlus {
		num = strings.TrimLeft(num, "0")
		if len(num) == 10 && strings.HasPrefix(num, "5") {
			num = "90" + num
		}
	}
	if len(num) < 8 {
		return ""
	}
	return "+" + num
}

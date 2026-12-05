package telegram

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	qrcode "github.com/skip2/go-qrcode"

	"teledisk/internal/crypto"
	"teledisk/internal/index"
)

const (
	ChannelTitle  = "TeleDisk Depo"
	ChannelMark   = "#teledisk-v1"
	IndexFileName = "teledisk-index.json"
	ChunkSize     = 512 * 1024 // 512 KiB aligned for Telegram upload.GetFile
)

type UserInfo struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Username string `json:"username"`
	Phone    string `json:"phone"`
}

type ChannelRef struct {
	ID    int64  `json:"id"`
	Hash  int64  `json:"hash"`
	Title string `json:"title"`
}

// MemorySessionStorage stores the gotd session in memory and notifies a callback on save.
type MemorySessionStorage struct {
	mu     sync.Mutex
	data   []byte
	onSave func([]byte)
}

func NewMemorySessionStorage(initial []byte, onSave func([]byte)) *MemorySessionStorage {
	return &MemorySessionStorage{data: append([]byte(nil), initial...), onSave: onSave}
}

func (m *MemorySessionStorage) LoadSession(_ context.Context) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.data) == 0 {
		return nil, session.ErrNotFound
	}
	return append([]byte(nil), m.data...), nil
}

func (m *MemorySessionStorage) StoreSession(_ context.Context, data []byte) error {
	m.mu.Lock()
	m.data = append([]byte(nil), data...)
	cb := m.onSave
	m.mu.Unlock()
	if cb != nil {
		cb(append([]byte(nil), data...))
	}
	return nil
}

type Client struct {
	apiID   int
	apiHash string
	storage *MemorySessionStorage
	logFn   func(string)

	client   *telegram.Client
	api      *tg.Client
	runCtx   context.Context
	cancel   context.CancelFunc
	done     chan struct{}
	qrNotify chan struct{}

	mu         sync.Mutex
	peer       *tg.InputPeerChannel
	channelRef *ChannelRef
	phone      string
	codeHash   string
	msgCache   map[int]*tg.Document
}

func NewClient(apiID int, apiHash string, initialSession []byte, onSaveSession func([]byte), logFn func(string)) *Client {
	c := &Client{
		apiID:    apiID,
		apiHash:  apiHash,
		storage:  NewMemorySessionStorage(initialSession, onSaveSession),
		logFn:    logFn,
		qrNotify: make(chan struct{}, 1),
		msgCache: make(map[int]*tg.Document),
	}
	dispatcher := tg.NewUpdateDispatcher()
	dispatcher.OnLoginToken(func(_ context.Context, _ tg.Entities, _ *tg.UpdateLoginToken) error {
		select {
		case c.qrNotify <- struct{}{}:
		default:
		}
		return nil
	})
	floodMW := telegram.MiddlewareFunc(func(next tg.Invoker) telegram.InvokeFunc {
		return func(ctx context.Context, input bin.Encoder, output bin.Decoder) error {
			var err error
			for attempt := 0; attempt < 6; attempt++ {
				err = next.Invoke(ctx, input, output)
				if err == nil {
					return nil
				}
				if wait, ok := tgerr.AsFloodWait(err); ok {
					if wait > 2*time.Minute {
						return err
					}
					if c.logFn != nil && wait >= 2*time.Second {
						c.logFn(fmt.Sprintf("Telegram hız sınırı (FLOOD_WAIT): %v bekleniyor...", wait))
					}
					timer := time.NewTimer(wait + time.Second)
					select {
					case <-timer.C:
						continue
					case <-ctx.Done():
						timer.Stop()
						return ctx.Err()
					}
				}
				return err
			}
			return err
		}
	})
	c.client = telegram.NewClient(apiID, apiHash, telegram.Options{
		SessionStorage: c.storage,
		UpdateHandler:  dispatcher,
		Middlewares:    []telegram.Middleware{floodMW},
		MaxRetries:     5,
		Device: telegram.DeviceConfig{
			DeviceModel:   "TeleDisk",
			SystemVersion: "Windows",
			AppVersion:    "1.0.14",
		},
	})
	return c
}

func (c *Client) Connect(ctx context.Context) error {
	c.runCtx, c.cancel = context.WithCancel(context.Background())
	c.done = make(chan struct{})
	ready := make(chan error, 1)

	go func() {
		defer close(c.done)
		err := c.client.Run(c.runCtx, func(innerCtx context.Context) error {
			c.api = c.client.API()
			ready <- nil
			<-innerCtx.Done()
			return nil
		})
		select {
		case ready <- err:
		default:
		}
	}()

	select {
	case err := <-ready:
		return err
	case <-ctx.Done():
		c.Disconnect()
		return ctx.Err()
	}
}

func (c *Client) Disconnect() {
	if c.cancel != nil {
		c.cancel()
	}
	if c.done != nil {
		select {
		case <-c.done:
		case <-time.After(3 * time.Second):
		}
	}
}

func (c *Client) IsAuthorized(ctx context.Context) (bool, error) {
	st, err := c.client.Auth().Status(ctx)
	if err != nil {
		return false, err
	}
	return st.Authorized, nil
}

func (c *Client) Me(ctx context.Context) (*UserInfo, error) {
	u, err := c.client.Self(ctx)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(u.FirstName + " " + u.LastName)
	return &UserInfo{
		ID:       u.ID,
		Name:     name,
		Username: u.Username,
		Phone:    u.Phone,
	}, nil
}

func (c *Client) SendCode(ctx context.Context, phone string) (bool, error) {
	sent, err := c.client.Auth().SendCode(ctx, phone, auth.SendCodeOptions{})
	if err != nil {
		return false, err
	}
	sc, ok := sent.(*tg.AuthSentCode)
	if !ok {
		return false, errors.New("beklenmeyen doğrulama yanıtı")
	}
	c.mu.Lock()
	c.phone = phone
	c.codeHash = sc.PhoneCodeHash
	c.mu.Unlock()
	_, viaApp := sc.Type.(*tg.AuthSentCodeTypeApp)
	return viaApp, nil
}

func (c *Client) SignIn(ctx context.Context, code string) (needPassword bool, err error) {
	c.mu.Lock()
	phone := c.phone
	hash := c.codeHash
	c.mu.Unlock()
	if phone == "" || hash == "" {
		return false, errors.New("önce doğrulama kodu isteyin")
	}
	_, err = c.client.Auth().SignIn(ctx, phone, strings.TrimSpace(code), hash)
	if errors.Is(err, auth.ErrPasswordAuthNeeded) {
		return true, nil
	}
	return false, err
}

func (c *Client) CheckPassword(ctx context.Context, password string) error {
	_, err := c.client.Auth().Password(ctx, password)
	return err
}

func (c *Client) QRLogin(ctx context.Context, onQR func(dataURL string, expiresMs int64)) (needPassword bool, err error) {
	export := func() (tg.AuthLoginTokenClass, error) {
		return c.api.AuthExportLoginToken(ctx, &tg.AuthExportLoginTokenRequest{
			APIID:   c.apiID,
			APIHash: c.apiHash,
		})
	}
	handle := func(res tg.AuthLoginTokenClass) (done bool, tok *tg.AuthLoginToken, err error) {
		switch v := res.(type) {
		case *tg.AuthLoginTokenSuccess:
			return true, nil, nil
		case *tg.AuthLoginTokenMigrateTo:
			if err := c.client.MigrateTo(ctx, v.DCID); err != nil {
				return false, nil, err
			}
			imp, err := c.api.AuthImportLoginToken(ctx, v.Token)
			if err != nil {
				return false, nil, err
			}
			if _, ok := imp.(*tg.AuthLoginTokenSuccess); ok {
				return true, nil, nil
			}
			return false, nil, nil
		case *tg.AuthLoginToken:
			return false, v, nil
		default:
			return false, nil, errors.New("beklenmeyen QR yanıtı")
		}
	}

	for {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		res, err := export()
		if err != nil {
			if tgerr.Is(err, "SESSION_PASSWORD_NEEDED") {
				return true, nil
			}
			return false, err
		}
		done, tok, err := handle(res)
		if err != nil {
			if tgerr.Is(err, "SESSION_PASSWORD_NEEDED") {
				return true, nil
			}
			return false, err
		}
		if done {
			return false, nil
		}
		loginURL := "tg://login?token=" + base64.RawURLEncoding.EncodeToString(tok.Token)
		png, err := qrcode.Encode(loginURL, qrcode.Medium, 260)
		if err == nil && onQR != nil {
			onQR("data:image/png;base64,"+base64.StdEncoding.EncodeToString(png), int64(tok.Expires)*1000)
		}

		wait := time.Until(time.Unix(int64(tok.Expires), 0)) - 2*time.Second
		if wait < 5*time.Second {
			wait = 5 * time.Second
		}
		if wait > 28*time.Second {
			wait = 28 * time.Second
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return false, ctx.Err()
		case <-c.qrNotify:
			timer.Stop()
		case <-timer.C:
		}
	}
}

func (c *Client) Logout(ctx context.Context) error {
	if c.api != nil {
		_, _ = c.api.AuthLogOut(ctx)
	}
	return nil
}

func (c *Client) EnsureChannel(ctx context.Context, saved *ChannelRef) (*ChannelRef, bool, error) {
	if saved != nil && saved.ID != 0 && saved.Hash != 0 {
		ch := &tg.InputChannel{ChannelID: saved.ID, AccessHash: saved.Hash}
		if _, err := c.api.ChannelsGetChannels(ctx, []tg.InputChannelClass{ch}); err == nil {
			c.setPeer(saved)
			return saved, false, nil
		}
	}
	// Mevcut kanalları tara
	res, err := c.api.MessagesGetDialogs(ctx, &tg.MessagesGetDialogsRequest{
		OffsetPeer: &tg.InputPeerEmpty{},
		Limit:      100,
	})
	if err == nil {
		var chats []tg.ChatClass
		switch d := res.(type) {
		case *tg.MessagesDialogs:
			chats = d.Chats
		case *tg.MessagesDialogsSlice:
			chats = d.Chats
		}
		for _, ch := range chats {
			chObj, ok := ch.(*tg.Channel)
			if !ok || !chObj.Creator || chObj.Title != ChannelTitle {
				continue
			}
			full, err := c.api.ChannelsGetFullChannel(ctx, &tg.InputChannel{
				ChannelID:  chObj.ID,
				AccessHash: chObj.AccessHash,
			})
			if err == nil {
				if fc, ok := full.FullChat.(*tg.ChannelFull); ok && strings.Contains(fc.About, ChannelMark) {
					ref := &ChannelRef{ID: chObj.ID, Hash: chObj.AccessHash, Title: chObj.Title}
					c.setPeer(ref)
					return ref, false, nil
				}
			}
		}
	}

	// Yeni özel kanal oluştur
	upd, err := c.api.ChannelsCreateChannel(ctx, &tg.ChannelsCreateChannelRequest{
		Broadcast: true,
		Title:     ChannelTitle,
		About:     "TeleDisk şifreli sanal disk deposu. Buradaki mesajları silmeyin. " + ChannelMark,
	})
	if err != nil {
		return nil, false, err
	}
	var chats []tg.ChatClass
	switch u := upd.(type) {
	case *tg.Updates:
		chats = u.Chats
	case *tg.UpdatesCombined:
		chats = u.Chats
	}
	for _, ch := range chats {
		if chObj, ok := ch.(*tg.Channel); ok {
			ref := &ChannelRef{ID: chObj.ID, Hash: chObj.AccessHash, Title: chObj.Title}
			c.setPeer(ref)
			return ref, true, nil
		}
	}
	return nil, false, errors.New("depo kanalı oluşturulamadı")
}

func (c *Client) setPeer(ref *ChannelRef) {
	c.mu.Lock()
	c.channelRef = ref
	c.peer = &tg.InputPeerChannel{ChannelID: ref.ID, AccessHash: ref.Hash}
	c.mu.Unlock()
}

type progressAdapter struct {
	fn func(int64)
}

func (p progressAdapter) Chunk(_ context.Context, state uploader.ProgressState) error {
	if p.fn != nil {
		p.fn(state.Uploaded)
	}
	return nil
}

func (c *Client) UploadStream(ctx context.Context, r io.Reader, size int64, displayName, caption string, onProgress func(done int64)) (int, int64, error) {
	u := uploader.NewUploader(c.api).WithPartSize(512 * 1024).WithThreads(4)
	if onProgress != nil {
		u = u.WithProgress(progressAdapter{fn: onProgress})
	}
	inputFile, err := u.Upload(ctx, uploader.NewUpload(displayName, r, size))
	if err != nil {
		return 0, 0, err
	}

	c.mu.Lock()
	peer := c.peer
	c.mu.Unlock()
	if peer == nil {
		return 0, 0, errors.New("depo kanalı hazır değil")
	}

	if len(caption) > 1000 {
		caption = caption[:1000]
	}
	var upd tg.UpdatesClass
	for attempt := 0; attempt < 6; attempt++ {
		upd, err = c.api.MessagesSendMedia(ctx, &tg.MessagesSendMediaRequest{
			Peer:     peer,
			Silent:   true,
			Message:  caption,
			RandomID: rand.Int63(),
			Media: &tg.InputMediaUploadedDocument{
				File:     inputFile,
				MimeType: "application/octet-stream",
				Attributes: []tg.DocumentAttributeClass{
					&tg.DocumentAttributeFilename{FileName: displayName},
				},
			},
		})
		if err == nil {
			break
		}
		if wait, ok := tgerr.AsFloodWait(err); ok {
			if c.logFn != nil {
				c.logFn(fmt.Sprintf("Telegram hız sınırı (FLOOD_WAIT): %v bekleniyor...", wait))
			}
			timer := time.NewTimer(wait + time.Second)
			select {
			case <-timer.C:
				continue
			case <-ctx.Done():
				timer.Stop()
				return 0, 0, ctx.Err()
			}
		}
		return 0, 0, err
	}
	if err != nil {
		return 0, 0, err
	}
	msgID := extractSentMsgID(upd)
	if msgID == 0 {
		return 0, 0, errors.New("yüklenen mesaj kimliği alınamadı")
	}
	return msgID, size, nil
}

func (c *Client) UploadFile(ctx context.Context, localPath, displayName, caption string, onProgress func(done int64)) (int, int64, error) {
	st, err := os.Stat(localPath)
	if err != nil {
		return 0, 0, err
	}
	f, err := os.Open(localPath)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	return c.UploadStream(ctx, f, st.Size(), displayName, caption, onProgress)
}

func extractSentMsgID(upd tg.UpdatesClass) int {
	switch u := upd.(type) {
	case *tg.Updates:
		for _, item := range u.Updates {
			if m, ok := item.(*tg.UpdateMessageID); ok {
				return m.ID
			}
			if m, ok := item.(*tg.UpdateNewChannelMessage); ok {
				if msg, ok := m.Message.(*tg.Message); ok {
					return msg.ID
				}
			}
		}
	case *tg.UpdateShortSentMessage:
		return u.ID
	}
	return 0
}

func (c *Client) DeleteMessages(ctx context.Context, ids []int) error {
	c.mu.Lock()
	ref := c.channelRef
	c.mu.Unlock()
	if ref == nil || len(ids) == 0 {
		return nil
	}
	ch := &tg.InputChannel{ChannelID: ref.ID, AccessHash: ref.Hash}
	for i := 0; i < len(ids); i += 100 {
		end := i + 100
		if end > len(ids) {
			end = len(ids)
		}
		slice := ids[i:end]
		if _, err := c.api.ChannelsDeleteMessages(ctx, &tg.ChannelsDeleteMessagesRequest{
			Channel: ch,
			ID:      slice,
		}); err != nil {
			return err
		}
		c.mu.Lock()
		for _, id := range slice {
			delete(c.msgCache, id)
		}
		c.mu.Unlock()
	}
	return nil
}

func (c *Client) getDoc(ctx context.Context, msgID int, fresh bool) (*tg.Document, error) {
	c.mu.Lock()
	if !fresh {
		if doc, ok := c.msgCache[msgID]; ok {
			c.mu.Unlock()
			return doc, nil
		}
	}
	ref := c.channelRef
	c.mu.Unlock()
	if ref == nil {
		return nil, errors.New("depo kanalı bağlı değil")
	}
	res, err := c.api.ChannelsGetMessages(ctx, &tg.ChannelsGetMessagesRequest{
		Channel: &tg.InputChannel{ChannelID: ref.ID, AccessHash: ref.Hash},
		ID:      []tg.InputMessageClass{&tg.InputMessageID{ID: msgID}},
	})
	if err != nil {
		return nil, err
	}
	var msgs []tg.MessageClass
	switch m := res.(type) {
	case *tg.MessagesChannelMessages:
		msgs = m.Messages
	case *tg.MessagesMessages:
		msgs = m.Messages
	case *tg.MessagesMessagesSlice:
		msgs = m.Messages
	}
	for _, mc := range msgs {
		msg, ok := mc.(*tg.Message)
		if !ok || msg.ID != msgID {
			continue
		}
		if md, ok := msg.Media.(*tg.MessageMediaDocument); ok {
			if doc, ok := md.Document.(*tg.Document); ok {
				c.mu.Lock()
				c.msgCache[msgID] = doc
				c.mu.Unlock()
				return doc, nil
			}
		}
	}
	return nil, fmt.Errorf("mesaj #%d bulunamadı", msgID)
}

func (c *Client) ReadRange(ctx context.Context, msgID int, start, end int64, dst io.Writer) error {
	if end < start {
		return nil
	}
	first := (start / ChunkSize) * ChunkSize
	for off := first; off <= end; off += ChunkSize {
		var chunk []byte
		var err error
		for attempt := 0; attempt < 5; attempt++ {
			doc, derr := c.getDoc(ctx, msgID, attempt > 0)
			if derr != nil {
				return derr
			}
			loc := &tg.InputDocumentFileLocation{
				ID:            doc.ID,
				AccessHash:    doc.AccessHash,
				FileReference: doc.FileReference,
			}
			res, gerr := c.api.UploadGetFile(ctx, &tg.UploadGetFileRequest{
				Location: loc,
				Offset:   off,
				Limit:    ChunkSize,
			})
			if gerr != nil {
				if wait, ok := tgerr.AsFloodWait(gerr); ok {
					if wait > 30*time.Second {
						wait = 30 * time.Second
					}
					select {
					case <-time.After(wait):
						continue
					case <-ctx.Done():
						return ctx.Err()
					}
				}
				if strings.Contains(gerr.Error(), "FILE_REFERENCE") {
					continue
				}
				err = gerr
				time.Sleep(time.Duration(attempt+1) * 400 * time.Millisecond)
				continue
			}
			if uf, ok := res.(*tg.UploadFile); ok {
				chunk = uf.Bytes
				err = nil
				break
			}
			err = errors.New("beklenmeyen dosya parçası yanıtı")
		}
		if err != nil {
			return err
		}
		s := start - off
		if s < 0 {
			s = 0
		}
		e := end - off + 1
		if e > int64(len(chunk)) {
			e = int64(len(chunk))
		}
		if s < e {
			if _, werr := dst.Write(chunk[s:e]); werr != nil {
				return werr
			}
		}
		if len(chunk) < ChunkSize {
			break
		}
	}
	return nil
}

func (c *Client) BackupIndex(ctx context.Context, snap index.Snapshot, tmpDir string, masterKey []byte) (int, error) {
	var data []byte
	var err error
	if len(masterKey) == 32 {
		data, err = crypto.EncryptIndexJSON(snap, masterKey)
	} else {
		data, err = json.Marshal(snap)
	}
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return 0, err
	}
	p := filepath.Join(tmpDir, IndexFileName)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		return 0, err
	}
	defer os.Remove(p)

	caption := fmt.Sprintf("%s indeks rev %d", ChannelMark, snap.Rev)
	if len(masterKey) == 32 {
		caption = fmt.Sprintf("%s şifreli indeks rev %d", ChannelMark, snap.Rev)
	}
	msgID, _, err := c.UploadFile(ctx, p, IndexFileName, caption, nil)
	if err != nil {
		return 0, err
	}
	c.mu.Lock()
	peer := c.peer
	c.mu.Unlock()
	if peer != nil {
		_, _ = c.api.MessagesUpdatePinnedMessage(ctx, &tg.MessagesUpdatePinnedMessageRequest{
			Peer:   peer,
			ID:     msgID,
			Silent: true,
		})
	}
	return msgID, nil
}

func (c *Client) FindLatestIndex(ctx context.Context, knownID int, masterKey []byte) (msgID int, snap *index.Snapshot, same bool, err error) {
	c.mu.Lock()
	peer := c.peer
	c.mu.Unlock()
	if peer == nil {
		return 0, nil, false, nil
	}
	res, err := c.api.MessagesSearch(ctx, &tg.MessagesSearchRequest{
		Peer:   peer,
		Q:      IndexFileName,
		Filter: &tg.InputMessagesFilterDocument{},
		Limit:  20,
	})
	if err != nil {
		return 0, nil, false, err
	}
	var msgs []tg.MessageClass
	switch m := res.(type) {
	case *tg.MessagesChannelMessages:
		msgs = m.Messages
	case *tg.MessagesMessages:
		msgs = m.Messages
	case *tg.MessagesMessagesSlice:
		msgs = m.Messages
	}
	var bestID int
	var bestSize int64
	for _, mc := range msgs {
		msg, ok := mc.(*tg.Message)
		if !ok {
			continue
		}
		md, ok := msg.Media.(*tg.MessageMediaDocument)
		if !ok {
			continue
		}
		doc, ok := md.Document.(*tg.Document)
		if !ok {
			continue
		}
		for _, attr := range doc.Attributes {
			if fn, ok := attr.(*tg.DocumentAttributeFilename); ok && fn.FileName == IndexFileName {
				if msg.ID > bestID {
					bestID = msg.ID
					bestSize = doc.Size
				}
			}
		}
	}
	if bestID == 0 {
		return 0, nil, false, nil
	}
	if knownID != 0 && bestID == knownID {
		return bestID, nil, true, nil
	}
	var buf bytes.Buffer
	if err := c.ReadRange(ctx, bestID, 0, bestSize-1, &buf); err != nil {
		return 0, nil, false, err
	}
	var out index.Snapshot
	if err := crypto.DecryptIndexJSON(buf.Bytes(), masterKey, &out); err != nil {
		return 0, nil, false, err
	}
	return bestID, &out, false, nil
}

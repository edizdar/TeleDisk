package webdav

import (
	"bytes"
	"context"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"teledisk/internal/crypto"
	"teledisk/internal/index"
)

const (
	PartSize           int64 = 1900 * 1024 * 1024 // < 2 GB Telegram limit
	FakeTotal          int64 = 1 << 50            // 1 PB
	memStreamThreshold int64 = 16 * 1024 * 1024   // 16 MiB in-RAM buffer for unknown-length chunked uploads
)

type StorageBackend interface {
	UploadFile(ctx context.Context, localPath, displayName, caption string, onProgress func(done int64)) (msgID int, size int64, err error)
	UploadStream(ctx context.Context, r io.Reader, size int64, displayName, caption string, onProgress func(done int64)) (msgID int, uploaded int64, err error)
	ReadRange(ctx context.Context, msgID int, start, end int64, dst io.Writer) error
	DeleteMessages(ctx context.Context, ids []int) error
}

type Activity struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Done    int64  `json:"done"`
	Total   int64  `json:"total"`
	Started int64  `json:"started"`
}

type EncryptionState struct {
	Enabled   bool
	MasterKey []byte
}

type Server struct {
	index         *index.Store
	storage       StorageBackend
	tmpMu  sync.RWMutex
	tmpDir string
	token  string
	logFn         func(string)
	onActivity    func()
	getEncryption func() EncryptionState

	httpSrv *http.Server
	ln      net.Listener
	port    int

	actMu  sync.Mutex
	active map[string]*Activity
}

func NewServer(idx *index.Store, storage StorageBackend, tmpDir, token string, logFn func(string), onActivity func(), getEnc func() EncryptionState) *Server {
	_ = os.MkdirAll(tmpDir, 0o755)
	return &Server{
		index:         idx,
		storage:       storage,
		tmpDir:        tmpDir,
		token:         token,
		logFn:         logFn,
		onActivity:    onActivity,
		getEncryption: getEnc,
		active:        make(map[string]*Activity),
	}
}

func (s *Server) Start() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	s.ln = ln
	s.port = ln.Addr().(*net.TCPAddr).Port
	s.httpSrv = &http.Server{
		Handler:           http.HandlerFunc(s.handle),
		ReadHeaderTimeout: 60 * time.Second,
	}
	go func() {
		_ = s.httpSrv.Serve(ln)
	}()
	return s.port, nil
}

func (s *Server) Port() int { return s.port }

func (s *Server) SetTempDir(dir string) {
	if dir == "" {
		return
	}
	_ = os.MkdirAll(dir, 0o755)
	s.tmpMu.Lock()
	s.tmpDir = dir
	s.tmpMu.Unlock()
}

func (s *Server) getTempDir() string {
	s.tmpMu.RLock()
	defer s.tmpMu.RUnlock()
	return s.tmpDir
}

func (s *Server) Close() error {
	if s.httpSrv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return s.httpSrv.Shutdown(ctx)
	}
	return nil
}

func (s *Server) Activities() []Activity {
	s.actMu.Lock()
	defer s.actMu.Unlock()
	out := make([]Activity, 0, len(s.active))
	for _, a := range s.active {
		out = append(out, *a)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Started != out[j].Started {
			return out[i].Started < out[j].Started
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (s *Server) HasActiveUploads() bool {
	s.actMu.Lock()
	defer s.actMu.Unlock()
	for _, a := range s.active {
		if strings.Contains(a.Type, "yükleniyor") || strings.Contains(a.Type, "uploading") ||
			strings.Contains(a.Type, "hazırlanıyor") || strings.Contains(a.Type, "preparing") {
			return true
		}
	}
	return false
}

func (s *Server) track(typ, name string, total int64) *Activity {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	a := &Activity{
		ID:      hex.EncodeToString(b),
		Type:    typ,
		Name:    name,
		Total:   total,
		Started: time.Now().UnixMilli(),
	}
	s.actMu.Lock()
	s.active[a.ID] = a
	s.actMu.Unlock()
	if s.onActivity != nil {
		s.onActivity()
	}
	return a
}

func (s *Server) untrack(a *Activity) {
	s.actMu.Lock()
	delete(s.active, a.ID)
	s.actMu.Unlock()
	if s.onActivity != nil {
		s.onActivity()
	}
}

func (s *Server) updateDone(a *Activity, done int64) {
	s.actMu.Lock()
	a.Done = done
	s.actMu.Unlock()
	if s.onActivity != nil {
		s.onActivity()
	}
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	urlPath := r.URL.Path
	hrefPrefix := ""
	if s.token != "" {
		prefix := "/" + s.token
		if r.Header.Get("Authorization") == "Bearer "+s.token {
			// Authenticated via Bearer header (rclone)
		} else if urlPath == prefix || strings.HasPrefix(urlPath, prefix+"/") {
			// Authenticated via secret URL prefix (Windows net use fallback)
			hrefPrefix = prefix
			urlPath = strings.TrimPrefix(urlPath, prefix)
			if urlPath == "" {
				urlPath = "/"
			}
		} else {
			w.Header().Set("WWW-Authenticate", "Bearer")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
	}
	w.Header().Set("DAV", "1,2")
	w.Header().Set("MS-Author-Via", "DAV")
	p := index.Norm(urlPath)

	switch r.Method {
	case http.MethodOptions:
		w.Header().Set("Allow", "OPTIONS, GET, HEAD, PUT, DELETE, PROPFIND, PROPPATCH, MKCOL, MOVE, COPY, LOCK, UNLOCK")
		w.WriteHeader(http.StatusOK)
	case "PROPFIND":
		s.handlePropfind(w, r, p, hrefPrefix)
	case "PROPPATCH":
		s.handleProppatch(w, r, p, hrefPrefix)
	case http.MethodGet, http.MethodHead:
		s.handleGet(w, r, p, hrefPrefix)
	case http.MethodPut:
		s.handlePut(w, r, p)
	case http.MethodDelete:
		s.handleDelete(w, r, p)
	case "MKCOL":
		s.handleMkcol(w, r, p)
	case "MOVE", "COPY":
		s.handleMoveCopy(w, r, p)
	case "LOCK":
		s.handleLock(w, r, p)
	case "UNLOCK":
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

var xmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "'", "&apos;", `"`, "&quot;")

func hrefOf(p string, isDir bool) string {
	segs := strings.Split(p, "/")
	for i, seg := range segs {
		segs[i] = url.PathEscape(seg)
	}
	res := strings.Join(segs, "/")
	if isDir && !strings.HasSuffix(res, "/") {
		res += "/"
	}
	return res
}

func mimeOf(p string) string {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".txt":
		return "text/plain"
	case ".html":
		return "text/html"
	case ".json":
		return "application/json"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".mp4":
		return "video/mp4"
	case ".mkv":
		return "video/x-matroska"
	case ".mp3":
		return "audio/mpeg"
	case ".pdf":
		return "application/pdf"
	case ".zip":
		return "application/zip"
	default:
		return "application/octet-stream"
	}
}

func (s *Server) propXML(nd *index.Node, hrefPrefix string) string {
	isDir := nd.Type == "dir"
	mtime := time.UnixMilli(nd.MTime).UTC().Format(http.TimeFormat)
	ctime := time.UnixMilli(nd.CTime).UTC().Format(time.RFC3339)
	name := index.BaseOf(nd.Path)
	if nd.Path == "/" {
		name = "TeleDisk"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "<D:displayname>%s</D:displayname><D:getlastmodified>%s</D:getlastmodified><D:creationdate>%s</D:creationdate>",
		xmlEscaper.Replace(name), mtime, ctime)
	if isDir {
		b.WriteString("<D:resourcetype><D:collection/></D:resourcetype>")
		if nd.Path == "/" {
			used := s.index.Stats().Bytes
			avail := FakeTotal - used
			if avail < 0 {
				avail = 0
			}
			fmt.Fprintf(&b, "<D:quota-used-bytes>%d</D:quota-used-bytes><D:quota-available-bytes>%d</D:quota-available-bytes>", used, avail)
		}
	} else {
		var ids []string
		for _, pt := range nd.Parts {
			ids = append(ids, strconv.Itoa(pt.MsgID))
		}
		fmt.Fprintf(&b, `<D:resourcetype/><D:getcontentlength>%d</D:getcontentlength><D:getcontenttype>%s</D:getcontenttype><D:getetag>"%s-%d"</D:getetag>`,
			nd.Size, mimeOf(nd.Path), strings.Join(ids, "-"), nd.Size)
	}
	b.WriteString("<D:supportedlock><D:lockentry><D:lockscope><D:exclusive/></D:lockscope><D:locktype><D:write/></D:locktype></D:lockentry></D:supportedlock>")
	return fmt.Sprintf("<D:response><D:href>%s</D:href><D:propstat><D:prop>%s</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>",
		xmlEscaper.Replace(hrefPrefix+hrefOf(nd.Path, isDir)), b.String())
}

func (s *Server) handlePropfind(w http.ResponseWriter, r *http.Request, p, hrefPrefix string) {
	_, _ = io.Copy(io.Discard, r.Body)
	nd := s.index.Get(p)
	if nd == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	depth := 1
	if r.Header.Get("Depth") == "0" {
		depth = 0
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?><D:multistatus xmlns:D="DAV:">`)
	b.WriteString(s.propXML(nd, hrefPrefix))
	if depth > 0 && nd.Type == "dir" {
		for _, c := range s.index.List(p) {
			cc := c
			b.WriteString(s.propXML(&cc, hrefPrefix))
		}
	}
	b.WriteString("</D:multistatus>")
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write([]byte(b.String()))
}

var propNameRe = regexp.MustCompile(`<(?:[\w-]+:)?(Win32\w+|getlastmodified|[\w-]+)\s*(?:xmlns[^>]*)?>`)

func (s *Server) handleProppatch(w http.ResponseWriter, r *http.Request, p, hrefPrefix string) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	nd := s.index.Get(p)
	if nd == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	seen := map[string]bool{"propertyupdate": true, "set": true, "prop": true, "remove": true}
	var props strings.Builder
	for _, m := range propNameRe.FindAllStringSubmatch(string(body), -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			fmt.Fprintf(&props, `<Z:%s xmlns:Z="urn:schemas-microsoft-com:"/>`, m[1])
		}
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	fmt.Fprintf(w, `<?xml version="1.0" encoding="utf-8"?><D:multistatus xmlns:D="DAV:"><D:response><D:href>%s</D:href><D:propstat><D:prop>%s</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`,
		xmlEscaper.Replace(hrefPrefix+hrefOf(nd.Path, nd.Type == "dir")), props.String())
}

type decryptWriter struct {
	w        io.Writer
	stream   cipher.Stream
	onBytes  func(int)
}

func (d *decryptWriter) Write(p []byte) (int, error) {
	out := p
	if d.stream != nil {
		out = make([]byte, len(p))
		d.stream.XORKeyStream(out, p)
	}
	n, err := d.w.Write(out)
	if d.onBytes != nil && n > 0 {
		d.onBytes(n)
	}
	return n, err
}

func (s *Server) handleGet(w http.ResponseWriter, r *http.Request, p, hrefPrefix string) {
	nd := s.index.Get(p)
	if nd == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if nd.Type == "dir" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodHead {
			return
		}
		fmt.Fprintf(w, "<!doctype html><meta charset='utf-8'><h3>%s</h3><ul>", xmlEscaper.Replace(nd.Path))
		for _, c := range s.index.List(p) {
			fmt.Fprintf(w, `<li><a href="%s">%s</a></li>`, xmlEscaper.Replace(hrefPrefix+hrefOf(c.Path, c.Type == "dir")), xmlEscaper.Replace(index.BaseOf(c.Path)))
		}
		_, _ = w.Write([]byte("</ul>"))
		return
	}

	size := nd.Size
	start, end := int64(0), size-1
	status := http.StatusOK
	if rng := r.Header.Get("Range"); rng != "" && size > 0 {
		if strings.HasPrefix(rng, "bytes=") {
			spec := strings.Split(strings.TrimPrefix(rng, "bytes="), ",")[0]
			parts := strings.SplitN(spec, "-", 2)
			if len(parts) == 2 {
				if parts[0] == "" {
					n, err := strconv.ParseInt(parts[1], 10, 64)
					if err == nil {
						start = size - n
						if start < 0 {
							start = 0
						}
					}
				} else {
					if v, err := strconv.ParseInt(parts[0], 10, 64); err == nil {
						start = v
					}
					if parts[1] != "" {
						if v, err := strconv.ParseInt(parts[1], 10, 64); err == nil && v < size {
							end = v
						}
					}
				}
				if start >= size || start > end {
					w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", size))
					w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
					return
				}
				status = http.StatusPartialContent
			}
		}
	}

	var decStream cipher.Stream
	if nd.Enc != nil && r.Method != http.MethodHead && size > 0 {
		enc := s.getEncryption()
		if len(enc.MasterKey) != 32 {
			http.Error(w, "Şifreli dosyayı okumak için TeleDisk içinde şifreleme parolasını girin.", http.StatusForbidden)
			return
		}
		var err error
		decStream, err = crypto.NewCTRStreamAt(enc.MasterKey, nd.Enc, start)
		if err != nil {
			if s.logFn != nil {
				s.logFn(fmt.Sprintf("Şifre çözme hatası (%s): %v", logFileHint(p), err))
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}

	contentLen := int64(0)
	if size > 0 {
		contentLen = end - start + 1
	}
	w.Header().Set("Content-Type", mimeOf(nd.Path))
	w.Header().Set("Content-Length", strconv.FormatInt(contentLen, 10))
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Last-Modified", time.UnixMilli(nd.MTime).UTC().Format(http.TimeFormat))
	if status == http.StatusPartialContent {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))
	}
	w.WriteHeader(status)
	if r.Method == http.MethodHead || size == 0 {
		return
	}

	act := s.track("indiriliyor", index.BaseOf(nd.Path), contentLen)
	defer s.untrack(act)

	var done int64
	lastEmit := time.Now()
	dw := &decryptWriter{
		w:      w,
		stream: decStream,
		onBytes: func(n int) {
			done += int64(n)
			if time.Since(lastEmit) > 500*time.Millisecond {
				lastEmit = time.Now()
				s.updateDone(act, done)
			}
		},
	}

	var partStart int64
	for _, pt := range nd.Parts {
		partEnd := partStart + pt.Size - 1
		if partEnd >= start && partStart <= end {
			ps := max64(start, partStart) - partStart
			pe := min64(end, partEnd) - partStart
			if err := s.storage.ReadRange(r.Context(), pt.MsgID, ps, pe, dw); err != nil {
				if s.logFn != nil {
					s.logFn(fmt.Sprintf("Okuma hatası (%s): %v", logFileHint(nd.Path), err))
				}
				return
			}
		}
		partStart += pt.Size
	}
}

func (s *Server) handlePut(w http.ResponseWriter, r *http.Request, p string) {
	if p == "/" {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	parent := s.index.Get(index.ParentOf(p))
	if parent == nil || parent.Type != "dir" {
		_, _ = io.Copy(io.Discard, r.Body)
		http.Error(w, "Üst klasör yok", http.StatusConflict)
		return
	}
	existing := s.index.Get(p)
	if existing != nil && existing.Type == "dir" {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	encState := s.getEncryption()
	var encMeta *crypto.FileEncMeta
	var encStream cipher.Stream
	if encState.Enabled && len(encState.MasterKey) == 32 {
		var err error
		encMeta, err = crypto.NewFileEncMeta()
		if err != nil {
			if s.logFn != nil {
				s.logFn(fmt.Sprintf("Şifreleme hatası (%s): %v", logFileHint(p), err))
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		encStream, err = crypto.NewCTRStreamAt(encState.MasterKey, encMeta, 0)
		if err != nil {
			if s.logFn != nil {
				s.logFn(fmt.Sprintf("Şifreleme hatası (%s): %v", logFileHint(p), err))
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}

	idBytes := make([]byte, 6)
	_, _ = rand.Read(idBytes)
	idHex := hex.EncodeToString(idBytes)
	name := index.BaseOf(p)

	// Fast path for 0-byte empty files (no temp file, no Telegram upload needed)
	if r.ContentLength == 0 {
		oldParts, err := s.index.PutFile(p, 0, nil, nil)
		if err != nil {
			if s.logFn != nil {
				s.logFn(fmt.Sprintf("İndeks yazma hatası (%s): %v", logFileHint(p), err))
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		s.deleteOrphans(r.Context(), oldParts)
		if existing != nil {
			w.WriteHeader(http.StatusNoContent)
		} else {
			w.WriteHeader(http.StatusCreated)
		}
		return
	}

	// Fast zero-temp streaming path for known Content-Length <= 1900 MB
	if r.ContentLength > 0 && r.ContentLength <= PartSize {
		upLabel := "yükleniyor"
		partName := name
		caption := fmt.Sprintf("📁 %s", p)
		var bodyReader io.Reader = io.LimitReader(r.Body, r.ContentLength)
		if encMeta != nil {
			upLabel = "şifreli yükleniyor"
			partName = fmt.Sprintf("td_%s_p001.enc", idHex)
			caption = "🔒 TeleDisk AES-256"
			bodyReader = cipher.StreamReader{S: encStream, R: bodyReader}
		}
		tUp := s.track(upLabel, name, r.ContentLength)
		msgID, sz, err := s.storage.UploadStream(r.Context(), bodyReader, r.ContentLength, partName, caption, func(done int64) {
			s.updateDone(tUp, done)
		})
		s.untrack(tUp)
		if err != nil {
			if s.logFn != nil {
				s.logFn(fmt.Sprintf("Yükleme hatası (%s): %v", logFileHint(p), err))
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		oldParts, err := s.index.PutFile(p, sz, []index.Part{{MsgID: msgID, Size: sz}}, encMeta)
		if err != nil {
			_ = s.storage.DeleteMessages(context.Background(), []int{msgID})
			if s.logFn != nil {
				s.logFn(fmt.Sprintf("İndeks yazma hatası (%s): %v", logFileHint(p), err))
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		s.deleteOrphans(r.Context(), oldParts)
		if existing != nil {
			w.WriteHeader(http.StatusNoContent)
		} else {
			w.WriteHeader(http.StatusCreated)
		}
		return
	}

	// Unknown-length chunked PUT (e.g. rclone PutStream in minimal mode):
	// Buffer up to 16 MiB in RAM so small files (photos, docs) upload with 0 disk temp files.
	var bodySrc io.Reader = r.Body
	if r.ContentLength < 0 {
		var memBuf bytes.Buffer
		n, readErr := io.Copy(&memBuf, io.LimitReader(r.Body, memStreamThreshold+1))
		if readErr != nil {
			if s.logFn != nil {
				s.logFn(fmt.Sprintf("Akış okuma hatası (%s): %v", logFileHint(p), readErr))
			}
			http.Error(w, readErr.Error(), http.StatusInternalServerError)
			return
		}
		if n == 0 {
			oldParts, err := s.index.PutFile(p, 0, nil, nil)
			if err != nil {
				if s.logFn != nil {
					s.logFn(fmt.Sprintf("İndeks yazma hatası (%s): %v", logFileHint(p), err))
				}
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			s.deleteOrphans(r.Context(), oldParts)
			if existing != nil {
				w.WriteHeader(http.StatusNoContent)
			} else {
				w.WriteHeader(http.StatusCreated)
			}
			return
		}
		if n <= memStreamThreshold {
			data := memBuf.Bytes()
			upLabel := "yükleniyor"
			partName := name
			caption := fmt.Sprintf("📁 %s", p)
			if encStream != nil {
				encStream.XORKeyStream(data, data)
				upLabel = "şifreli yükleniyor"
				partName = fmt.Sprintf("td_%s_p001.enc", idHex)
				caption = "🔒 TeleDisk AES-256"
			}
			tUp := s.track(upLabel, name, n)
			msgID, sz, err := s.storage.UploadStream(r.Context(), bytes.NewReader(data), n, partName, caption, func(done int64) {
				s.updateDone(tUp, done)
			})
			s.untrack(tUp)
			if err != nil {
				if s.logFn != nil {
					s.logFn(fmt.Sprintf("Yükleme hatası (%s): %v", logFileHint(p), err))
				}
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			oldParts, err := s.index.PutFile(p, sz, []index.Part{{MsgID: msgID, Size: sz}}, encMeta)
			if err != nil {
				_ = s.storage.DeleteMessages(context.Background(), []int{msgID})
				if s.logFn != nil {
					s.logFn(fmt.Sprintf("İndeks yazma hatası (%s): %v", logFileHint(p), err))
				}
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			s.deleteOrphans(r.Context(), oldParts)
			if existing != nil {
				w.WriteHeader(http.StatusNoContent)
			} else {
				w.WriteHeader(http.StatusCreated)
			}
			return
		}
		bodySrc = io.MultiReader(&memBuf, r.Body)
	}

	// Large (>16 MiB chunked or >1900 MiB known-length) part-by-part upload:
	// Keeps at most ONE part (<= 1900 MiB) on disk at a time and deletes each part immediately after upload.
	var parts []index.Part
	rollbackParts := func() {
		if len(parts) == 0 {
			return
		}
		var ids []int
		for _, pt := range parts {
			ids = append(ids, pt.MsgID)
		}
		_ = s.storage.DeleteMessages(context.Background(), ids)
	}

	upLabel := "yükleniyor"
	if encMeta != nil {
		upLabel = "şifreli yükleniyor"
	}
	tUp := s.track(upLabel, name, r.ContentLength)
	defer s.untrack(tUp)

	var total int64
	var sent int64
	buf := make([]byte, 256*1024)
	partIdx := 0

	uploadPartFile := func(fn string, partLen int64) error {
		defer os.Remove(fn)
		partIdx++
		var partName, caption string
		if encMeta != nil {
			partName = fmt.Sprintf("td_%s_p%03d.enc", idHex, partIdx)
			caption = fmt.Sprintf("🔒 TeleDisk AES-256 (%d)", partIdx)
		} else {
			partName = fmt.Sprintf("%s.part%03d", name, partIdx)
			if partIdx == 1 && partLen < PartSize {
				partName = name
			}
			caption = fmt.Sprintf("📁 %s", p)
		}
		baseSent := sent
		msgID, sz, err := s.storage.UploadFile(r.Context(), fn, partName, caption, func(done int64) {
			s.updateDone(tUp, baseSent+done)
		})
		if err != nil {
			return err
		}
		sent += sz
		parts = append(parts, index.Part{MsgID: msgID, Size: sz})
		return nil
	}

	var curFile *os.File
	var curPath string
	var curSize int64
	openPart := func() error {
		tmpDir := s.getTempDir()
		if err := os.MkdirAll(tmpDir, 0o755); err != nil {
			return err
		}
		fn := filepath.Join(tmpDir, fmt.Sprintf("%s.%d.part", idHex, partIdx))
		f, err := os.Create(fn)
		if err != nil {
			return err
		}
		curFile = f
		curPath = fn
		curSize = 0
		return nil
	}
	cleanupCur := func() {
		if curFile != nil {
			_ = curFile.Close()
			curFile = nil
		}
		if curPath != "" {
			_ = os.Remove(curPath)
			curPath = ""
		}
	}

	for {
		n, readErr := bodySrc.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			if encStream != nil {
				encStream.XORKeyStream(chunk, chunk)
			}
			off := 0
			for off < len(chunk) {
				if curFile == nil {
					if err := openPart(); err != nil {
						if s.logFn != nil {
							s.logFn(fmt.Sprintf("Yükleme hatası (%s): %v", logFileHint(p), err))
						}
						rollbackParts()
						http.Error(w, err.Error(), http.StatusInternalServerError)
						return
					}
				}
				take := int(min64(int64(len(chunk)-off), PartSize-curSize))
				if _, err := curFile.Write(chunk[off : off+take]); err != nil {
					if s.logFn != nil {
						s.logFn(fmt.Sprintf("Geçici yazma hatası (%s): %v", logFileHint(p), err))
					}
					cleanupCur()
					rollbackParts()
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
				curSize += int64(take)
				total += int64(take)
				off += take
				if curSize >= PartSize {
					_ = curFile.Close()
					fn, flen := curPath, curSize
					curFile = nil
					curPath = ""
					curSize = 0
					if err := uploadPartFile(fn, flen); err != nil {
						if s.logFn != nil {
							s.logFn(fmt.Sprintf("Yükleme hatası (%s): %v", logFileHint(p), err))
						}
						rollbackParts()
						http.Error(w, err.Error(), http.StatusInternalServerError)
						return
					}
				}
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			if s.logFn != nil {
				s.logFn(fmt.Sprintf("Akış okuma hatası (%s): %v", logFileHint(p), readErr))
			}
			cleanupCur()
			rollbackParts()
			http.Error(w, readErr.Error(), http.StatusInternalServerError)
			return
		}
	}
	if curFile != nil {
		_ = curFile.Close()
		fn, flen := curPath, curSize
		curFile = nil
		curPath = ""
		curSize = 0
		if flen > 0 {
			if err := uploadPartFile(fn, flen); err != nil {
				if s.logFn != nil {
					s.logFn(fmt.Sprintf("Yükleme hatası (%s): %v", logFileHint(p), err))
				}
				rollbackParts()
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
		} else {
			_ = os.Remove(fn)
		}
	}

	if total == 0 {
		encMeta = nil
	}
	oldParts, err := s.index.PutFile(p, total, parts, encMeta)
	if err != nil {
		rollbackParts()
		if s.logFn != nil {
			s.logFn(fmt.Sprintf("İndeks yazma hatası (%s): %v", logFileHint(p), err))
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.deleteOrphans(r.Context(), oldParts)
	if existing != nil {
		w.WriteHeader(http.StatusNoContent)
	} else {
		w.WriteHeader(http.StatusCreated)
	}
}

func (s *Server) deleteOrphans(ctx context.Context, parts []index.Part) {
	if len(parts) == 0 {
		return
	}
	used := s.index.UsedMsgIDs()
	var ids []int
	for _, pt := range parts {
		if _, stillUsed := used[pt.MsgID]; !stillUsed {
			ids = append(ids, pt.MsgID)
		}
	}
	if len(ids) > 0 {
		if err := s.storage.DeleteMessages(ctx, ids); err != nil && s.logFn != nil {
			s.logFn(fmt.Sprintf("Eski mesajlar silinemedi: %v", err))
		}
	}
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request, p string) {
	removed, err := s.index.Remove(p)
	if err != nil {
		writeIdxErr(w, err)
		return
	}
	s.deleteOrphans(r.Context(), removed)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMkcol(w http.ResponseWriter, r *http.Request, p string) {
	_, _ = io.Copy(io.Discard, r.Body)
	if err := s.index.Mkdir(p); err != nil {
		if errors.Is(err, index.ErrExists) {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if errors.Is(err, index.ErrNotFound) {
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeIdxErr(w, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func (s *Server) handleMoveCopy(w http.ResponseWriter, r *http.Request, p string) {
	destHdr := r.Header.Get("Destination")
	if destHdr == "" {
		http.Error(w, "Destination başlığı eksik", http.StatusBadRequest)
		return
	}
	u, err := url.Parse(destHdr)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	dstPath := u.Path
	if s.token != "" {
		prefix := "/" + s.token
		if dstPath == prefix || strings.HasPrefix(dstPath, prefix+"/") {
			dstPath = strings.TrimPrefix(dstPath, prefix)
			if dstPath == "" {
				dstPath = "/"
			}
		}
	}
	dst := index.Norm(dstPath)
	overwrite := strings.ToUpper(r.Header.Get("Overwrite")) != "F"
	existed := s.index.Get(dst) != nil
	var removed []index.Part
	if r.Method == "MOVE" {
		removed, err = s.index.Move(p, dst, overwrite)
	} else {
		removed, err = s.index.Copy(p, dst, overwrite)
	}
	if err != nil {
		writeIdxErr(w, err)
		return
	}
	s.deleteOrphans(r.Context(), removed)
	if existed {
		w.WriteHeader(http.StatusNoContent)
	} else {
		w.WriteHeader(http.StatusCreated)
	}
}

func (s *Server) handleLock(w http.ResponseWriter, r *http.Request, p string) {
	_, _ = io.Copy(io.Discard, r.Body)
	if s.index.Get(p) == nil {
		if parent := s.index.Get(index.ParentOf(p)); parent != nil && parent.Type == "dir" {
			_, _ = s.index.PutFile(p, 0, nil, nil)
		}
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	tok := "opaquelocktoken:" + hex.EncodeToString(b)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Lock-Token", "<"+tok+">")
	w.WriteHeader(http.StatusOK)
	fmt.Fprintf(w, `<?xml version="1.0" encoding="utf-8"?><D:prop xmlns:D="DAV:"><D:lockdiscovery><D:activelock><D:locktype><D:write/></D:locktype><D:lockscope><D:exclusive/></D:lockscope><D:depth>0</D:depth><D:timeout>Second-3600</D:timeout><D:locktoken><D:href>%s</D:href></D:locktoken></D:activelock></D:lockdiscovery></D:prop>`, tok)
}

func writeIdxErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, index.ErrNotFound):
		w.WriteHeader(http.StatusNotFound)
	case errors.Is(err, index.ErrExists):
		w.WriteHeader(http.StatusPreconditionFailed)
	case errors.Is(err, index.ErrIsDir):
		w.WriteHeader(http.StatusMethodNotAllowed)
	case errors.Is(err, index.ErrNotDir):
		w.WriteHeader(http.StatusConflict)
	case errors.Is(err, index.ErrPerm), errors.Is(err, index.ErrInvalid):
		w.WriteHeader(http.StatusForbidden)
	default:
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func logFileHint(p string) string {
	ext := strings.ToLower(filepath.Ext(p))
	if ext == "" {
		return "dosya"
	}
	return ext
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

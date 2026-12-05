package webdav

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"teledisk/internal/crypto"
	"teledisk/internal/index"
)

type mockStorage struct {
	mu    sync.Mutex
	next  int
	blobs map[int]struct {
		name string
		data []byte
	}
}

func (m *mockStorage) UploadStream(_ context.Context, r io.Reader, _ int64, displayName, _ string, _ func(int64)) (int, int64, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return 0, 0, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.next++
	id := m.next
	m.blobs[id] = struct {
		name string
		data []byte
	}{name: displayName, data: b}
	return id, int64(len(b)), nil
}

func (m *mockStorage) UploadFile(ctx context.Context, localPath, displayName, caption string, onProgress func(int64)) (int, int64, error) {
	b, err := os.ReadFile(localPath)
	if err != nil {
		return 0, 0, err
	}
	return m.UploadStream(ctx, bytes.NewReader(b), int64(len(b)), displayName, caption, onProgress)
}

func (m *mockStorage) ReadRange(_ context.Context, msgID int, start, end int64, dst io.Writer) error {
	m.mu.Lock()
	b := m.blobs[msgID].data
	m.mu.Unlock()
	_, err := dst.Write(b[start : end+1])
	return err
}

func (m *mockStorage) DeleteMessages(_ context.Context, ids []int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, id := range ids {
		delete(m.blobs, id)
	}
	return nil
}

func TestWebDAVEncryptedEndToEnd(t *testing.T) {
	dir := t.TempDir()
	idx := index.NewStore(filepath.Join(dir, "index.json"), nil)
	salt, _ := crypto.GenerateSaltHex(16)
	mk, _ := crypto.DeriveMasterKey("webdav-test-key", salt)
	store := &mockStorage{
		next: 100,
		blobs: make(map[int]struct {
			name string
			data []byte
		}),
	}
	token := "secret-bearer-token"
	srv := NewServer(idx, store, filepath.Join(dir, "tmp"), token, nil, nil, func() EncryptionState {
		return EncryptionState{Enabled: true, MasterKey: mk}
	})
	port, err := srv.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	do := func(method, path string, headers map[string]string, body []byte) (*http.Response, []byte) {
		var r io.Reader
		if body != nil {
			r = bytes.NewReader(body)
		}
		req, err := http.NewRequest(method, base+path, r)
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return resp, b
	}

	// 1. Unauthorized without token
	resp, _ := do("PROPFIND", "/", nil, nil)
	if resp.StatusCode != 401 {
		t.Fatalf("expected 401, got %d", resp.StatusCode)
	}

	auth := map[string]string{"Authorization": "Bearer " + token}

	// 2. MKCOL
	resp, _ = do("MKCOL", "/Belgeler", auth, nil)
	if resp.StatusCode != 201 {
		t.Fatalf("MKCOL expected 201, got %d", resp.StatusCode)
	}

	// 3. Encrypted PUT
	payload := bytes.Repeat([]byte("TeleDisk Go+Wails AES-256-CTR uçtan uca şifreleme testi! "), 25)
	resp, _ = do("PUT", "/Belgeler/gizli.txt", auth, payload)
	if resp.StatusCode != 201 {
		t.Fatalf("PUT expected 201, got %d", resp.StatusCode)
	}

	// Check stored blob is encrypted and anonymized
	for _, v := range store.blobs {
		if !strings.HasSuffix(v.name, ".enc") || strings.Contains(v.name, "gizli") {
			t.Fatalf("expected anonymized .enc filename, got %q", v.name)
		}
		if bytes.Equal(v.data, payload) {
			t.Fatal("stored Telegram blob was not encrypted")
		}
	}

	// 4. Full GET
	resp, got := do("GET", "/Belgeler/gizli.txt", auth, nil)
	if resp.StatusCode != 200 || !bytes.Equal(got, payload) {
		t.Fatalf("GET mismatch (status %d)", resp.StatusCode)
	}

	// 5. Partial Range GET
	rngHdr := map[string]string{"Authorization": "Bearer " + token, "Range": "bytes=17-123"}
	resp, got = do("GET", "/Belgeler/gizli.txt", rngHdr, nil)
	if resp.StatusCode != 206 || !bytes.Equal(got, payload[17:124]) {
		t.Fatalf("Range GET mismatch (status %d)", resp.StatusCode)
	}

	// 6. DELETE cleans up Telegram message
	resp, _ = do("DELETE", "/Belgeler/gizli.txt", auth, nil)
	if resp.StatusCode != 204 || len(store.blobs) != 0 {
		t.Fatalf("DELETE failed (status %d, blobs=%d)", resp.StatusCode, len(store.blobs))
	}
}

func TestWebDAVChunkedPutStream(t *testing.T) {
	dir := t.TempDir()
	tmpDir := filepath.Join(dir, "tmp")
	idx := index.NewStore(filepath.Join(dir, "index.json"), nil)
	salt, _ := crypto.GenerateSaltHex(16)
	mk, _ := crypto.DeriveMasterKey("chunked-stream-key", salt)
	store := &mockStorage{
		next: 200,
		blobs: make(map[int]struct {
			name string
			data []byte
		}),
	}
	token := "chunked-secret-token"
	srv := NewServer(idx, store, tmpDir, token, nil, nil, func() EncryptionState {
		return EncryptionState{Enabled: true, MasterKey: mk}
	})
	port, err := srv.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	payload := bytes.Repeat([]byte("Chunked PutStream streaming test payload — 0 cache backlog! "), 40)
	pr, pw := io.Pipe()
	go func() {
		_, _ = pw.Write(payload)
		_ = pw.Close()
	}()

	req, err := http.NewRequest(http.MethodPut, fmt.Sprintf("http://127.0.0.1:%d/streamed.bin", port), pr)
	if err != nil {
		t.Fatal(err)
	}
	req.ContentLength = -1 // Force HTTP/1.1 Transfer-Encoding: chunked (rclone PutStream)
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("chunked PUT expected 201, got %d", resp.StatusCode)
	}

	// Verify tmpDir has zero leftover temp files
	entries, err := os.ReadDir(tmpDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected 0 leftover temp files, found %d", len(entries))
	}

	// Verify GET returns exact decrypted plaintext
	getReq, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/streamed.bin", port), nil)
	getReq.Header.Set("Authorization", "Bearer "+token)
	getResp, err := http.DefaultClient.Do(getReq)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(getResp.Body)
	_ = getResp.Body.Close()
	if getResp.StatusCode != http.StatusOK || !bytes.Equal(got, payload) {
		t.Fatalf("chunked GET mismatch (status %d, len %d vs %d)", getResp.StatusCode, len(got), len(payload))
	}
}

func TestWebDAVZeroByteAndURLPrefixAuth(t *testing.T) {
	dir := t.TempDir()
	idx := index.NewStore(filepath.Join(dir, "index.json"), nil)
	salt, _ := crypto.GenerateSaltHex(16)
	mk, _ := crypto.DeriveMasterKey("prefix-test-key", salt)
	store := &mockStorage{
		next: 300,
		blobs: make(map[int]struct {
			name string
			data []byte
		}),
	}
	token := "urlprefixtok999"
	srv := NewServer(idx, store, filepath.Join(dir, "tmp"), token, nil, nil, func() EncryptionState {
		return EncryptionState{Enabled: true, MasterKey: mk}
	})
	port, err := srv.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	base := fmt.Sprintf("http://127.0.0.1:%d/%s", port, token)

	// 1. 0-byte known-length PUT
	req0, _ := http.NewRequest(http.MethodPut, base+"/empty0.txt", nil)
	req0.ContentLength = 0
	resp, err := http.DefaultClient.Do(req0)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("0-byte PUT failed: err=%v status=%d", err, resp.StatusCode)
	}
	_ = resp.Body.Close()
	if nd := idx.Get("/empty0.txt"); nd == nil || nd.Size != 0 || nd.Enc != nil {
		t.Fatalf("expected 0-byte node with nil Enc, got %#v", nd)
	}

	// 2. 0-byte chunked PUT (ContentLength = -1)
	pr, pw := io.Pipe()
	_ = pw.Close()
	reqC, _ := http.NewRequest(http.MethodPut, base+"/emptyChunk.txt", pr)
	reqC.ContentLength = -1
	resp, err = http.DefaultClient.Do(reqC)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("0-byte chunked PUT failed: err=%v status=%d", err, resp.StatusCode)
	}
	_ = resp.Body.Close()
	if nd := idx.Get("/emptyChunk.txt"); nd == nil || nd.Size != 0 || nd.Enc != nil {
		t.Fatalf("expected 0-byte chunked node with nil Enc, got %#v", nd)
	}

	// 3. PROPFIND with URL-prefix auth must emit /<token>/... hrefs
	pfReq, _ := http.NewRequest("PROPFIND", base+"/", nil)
	resp, err = http.DefaultClient.Do(pfReq)
	if err != nil || resp.StatusCode != http.StatusMultiStatus {
		t.Fatalf("PROPFIND failed: err=%v status=%d", err, resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	wantHref := fmt.Sprintf("<D:href>/%s/empty0.txt</D:href>", token)
	if !strings.Contains(string(body), wantHref) {
		t.Fatalf("PROPFIND missing token-prefixed href %q in: %s", wantHref, string(body))
	}

	// 4. MOVE with URL-prefix Destination
	mvReq, _ := http.NewRequest("MOVE", base+"/empty0.txt", nil)
	mvReq.Header.Set("Destination", base+"/renamed.txt")
	resp, err = http.DefaultClient.Do(mvReq)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("MOVE with URL-prefix failed: err=%v status=%d", err, resp.StatusCode)
	}
	_ = resp.Body.Close()
	if idx.Get("/renamed.txt") == nil || idx.Get("/empty0.txt") != nil {
		t.Fatalf("MOVE did not rename node cleanly")
	}
}

package index

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

func TestConcurrentSaveNow(t *testing.T) {
	f := filepath.Join(t.TempDir(), "index.json")
	st := NewStore(f, nil)

	const n = 16
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func(i int) {
			defer wg.Done()
			p := fmt.Sprintf("/file_%02d.bin", i)
			if _, err := st.PutFile(p, int64(i+1), []Part{{MsgID: i + 1, Size: int64(i + 1)}}, nil); err != nil {
				t.Errorf("PutFile(%s): %v", p, err)
			}
		}(i)
	}
	wg.Wait()

	reloaded := NewStore(f, nil)
	if !reloaded.Load() {
		t.Fatalf("failed to reload index.json")
	}
	if reloaded.Rev() < n {
		t.Fatalf("expected rev >= %d, got %d", n, reloaded.Rev())
	}
	for i := 0; i < n; i++ {
		p := fmt.Sprintf("/file_%02d.bin", i)
		if nd := reloaded.Get(p); nd == nil || nd.Size != int64(i+1) {
			t.Fatalf("missing or corrupted node %s: %#v", p, nd)
		}
	}
}

func TestMkdirAllNoOp(t *testing.T) {
	f := filepath.Join(t.TempDir(), "index.json")
	var changes atomic.Int32
	st := NewStore(f, func() { changes.Add(1) })

	if err := st.MkdirAll("/a/b"); err != nil {
		t.Fatalf("MkdirAll(/a/b): %v", err)
	}
	rev1 := st.Rev()
	ch1 := changes.Load()
	if rev1 == 0 || ch1 == 0 {
		t.Fatalf("expected rev and onChange to increment, got rev=%d changes=%d", rev1, ch1)
	}

	if err := st.MkdirAll("/a/b"); err != nil {
		t.Fatalf("second MkdirAll(/a/b): %v", err)
	}
	if err := st.MkdirAll("/"); err != nil {
		t.Fatalf("MkdirAll(/): %v", err)
	}
	if st.Rev() != rev1 || changes.Load() != ch1 {
		t.Fatalf("no-op MkdirAll bumped rev/onChange: rev %d->%d, changes %d->%d", rev1, st.Rev(), ch1, changes.Load())
	}
}

func TestCopySelfAndValidation(t *testing.T) {
	f := filepath.Join(t.TempDir(), "index.json")
	st := NewStore(f, nil)
	if _, err := st.PutFile("/a.txt", 42, []Part{{MsgID: 1, Size: 42}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := st.Mkdir("/dir"); err != nil {
		t.Fatal(err)
	}

	if _, err := st.Copy("/a.txt", "/a.txt", true); err != nil {
		t.Fatalf("self Copy failed: %v", err)
	}
	if nd := st.Get("/a.txt"); nd == nil || nd.Size != 42 {
		t.Fatalf("self Copy deleted or corrupted /a.txt: %#v", nd)
	}

	if _, err := st.Copy("/dir", "/dir/sub", true); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected ErrInvalid copying dir into self, got %v", err)
	}
	if _, err := st.Copy("/a.txt", "/missing/b.txt", true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound copying to missing parent, got %v", err)
	}
	if _, err := st.Copy("/", "/x", true); !errors.Is(err, ErrPerm) {
		t.Fatalf("expected ErrPerm copying root, got %v", err)
	}
	if _, err := st.Move("/", "/x", true); !errors.Is(err, ErrPerm) {
		t.Fatalf("expected ErrPerm moving root, got %v", err)
	}
}

func TestEncryptedIndexDiskFormat(t *testing.T) {
	f := filepath.Join(t.TempDir(), "index.json")
	st := NewStore(f, nil)
	if err := st.MkdirAll("/gizli-klasor"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.PutFile("/gizli-klasor/ozel-belge.pdf", 123, []Part{{MsgID: 9, Size: 123}}, nil); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(raw, dpapiIndexMagic) {
		t.Fatalf("expected index.json to start with %q", dpapiIndexMagic)
	}
	if bytes.Contains(raw, []byte("ozel-belge")) || bytes.Contains(raw, []byte("gizli-klasor")) {
		t.Fatalf("index.json leaked plaintext file/folder names on disk")
	}

	reloaded := NewStore(f, nil)
	if !reloaded.Load() {
		t.Fatalf("failed to load DPAPI-encrypted index.json")
	}
	if nd := reloaded.Get("/gizli-klasor/ozel-belge.pdf"); nd == nil || nd.Size != 123 {
		t.Fatalf("restored node mismatch: %#v", nd)
	}
}

package crypto

import (
	"bytes"
	"crypto/rand"
	"testing"
)

func TestAES256CTRRandomAccess(t *testing.T) {
	salt, err := GenerateSaltHex(16)
	if err != nil {
		t.Fatal(err)
	}
	mk, err := DeriveMasterKey("guclu-parola-2026", salt)
	if err != nil {
		t.Fatal(err)
	}
	meta, err := NewFileEncMeta()
	if err != nil {
		t.Fatal(err)
	}
	plain := make([]byte, 4096+37)
	_, _ = rand.Read(plain)

	encStream, err := NewCTRStreamAt(mk, meta, 0)
	if err != nil {
		t.Fatal(err)
	}
	cipherText := make([]byte, len(plain))
	encStream.XORKeyStream(cipherText, plain)
	if bytes.Equal(cipherText, plain) {
		t.Fatal("ciphertext must differ from plaintext")
	}

	ranges := [][2]int64{{0, 15}, {1, 17}, {15, 32}, {16, 63}, {137, 2059}, {4000, int64(len(plain) - 1)}}
	for _, r := range ranges {
		dec, err := NewCTRStreamAt(mk, meta, r[0])
		if err != nil {
			t.Fatal(err)
		}
		got := make([]byte, r[1]-r[0]+1)
		dec.XORKeyStream(got, cipherText[r[0]:r[1]+1])
		if !bytes.Equal(got, plain[r[0]:r[1]+1]) {
			t.Fatalf("range %d-%d mismatch", r[0], r[1])
		}
	}
}

func TestGCMIndexAndDPAPI(t *testing.T) {
	salt, _ := GenerateSaltHex(16)
	k1, _ := DeriveMasterKey("dogru-parola", salt)
	k2, _ := DeriveMasterKey("yanlis-parola", salt)

	sample := map[string]any{"app": "teledisk", "rev": float64(7)}
	enc, err := EncryptIndexJSON(sample, k1)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := DecryptIndexJSON(enc, k1, &out); err != nil {
		t.Fatal(err)
	}
	if out["app"] != "teledisk" {
		t.Fatalf("unexpected decoded payload: %v", out)
	}
	if err := DecryptIndexJSON(enc, k2, &out); err == nil {
		t.Fatal("expected error with wrong passphrase")
	}

	prot, err := ProtectString("super-gizli-oturum")
	if err != nil {
		t.Fatal(err)
	}
	unprot, err := UnprotectString(prot)
	if err != nil {
		t.Fatal(err)
	}
	if unprot != "super-gizli-oturum" {
		t.Fatalf("DPAPI roundtrip mismatch: %q", unprot)
	}
}

func TestIndexSaltExtraction(t *testing.T) {
	salt, _ := GenerateSaltHex(16)
	mk, _ := DeriveMasterKey("coklu-cihaz-parola", salt)
	sample := map[string]any{"app": "teledisk", "rev": float64(42)}

	enc, err := EncryptIndexJSONWithSalt(sample, mk, salt)
	if err != nil {
		t.Fatal(err)
	}
	if got := ExtractIndexSalt(enc); got != salt {
		t.Fatalf("ExtractIndexSalt = %q, want %q", got, salt)
	}
	var out map[string]any
	if err := DecryptIndexJSON(enc, mk, &out); err != nil {
		t.Fatal(err)
	}
	if out["rev"] != float64(42) {
		t.Fatalf("unexpected decoded payload: %v", out)
	}
	if got := ExtractIndexSalt([]byte(`{"app":"teledisk"}`)); got != "" {
		t.Fatalf("expected empty salt for plain JSON, got %q", got)
	}
}

func TestDPAPIBytes(t *testing.T) {
	plain := bytes.Repeat([]byte("TeleDisk-DPAPI-Byte-Test-1234567890!"), 2000)
	enc, err := ProtectBytes(plain)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(enc, plain) {
		t.Fatal("DPAPI encrypted bytes must differ from plaintext")
	}
	dec, err := UnprotectBytes(enc)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(dec, plain) {
		t.Fatalf("DPAPI byte roundtrip mismatch: len %d vs %d", len(dec), len(plain))
	}
}

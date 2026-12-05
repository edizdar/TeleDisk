package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"golang.org/x/crypto/hkdf"
	"golang.org/x/crypto/scrypt"
)

const (
	scryptN = 16384
	scryptR = 8
	scryptP = 1
)

// FileEncMeta holds per-file AES-256-CTR parameters (stored in index, never plaintext key).
type FileEncMeta struct {
	Alg  string `json:"alg"`
	IV   string `json:"iv"`
	Salt string `json:"salt"`
}

func GenerateSaltHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func DeriveMasterKey(passphrase, saltHex string) ([]byte, error) {
	if len(passphrase) == 0 {
		return nil, errors.New("şifreleme parolası boş olamaz")
	}
	salt, err := hex.DecodeString(saltHex)
	if err != nil {
		return nil, fmt.Errorf("geçersiz salt: %w", err)
	}
	return scrypt.Key([]byte(passphrase), salt, scryptN, scryptR, scryptP, 32)
}

func KeyFingerprint(masterKey []byte) string {
	m := hmac.New(sha256.New, masterKey)
	m.Write([]byte("teledisk-key-check-v1"))
	return hex.EncodeToString(m.Sum(nil))[:32]
}

func DeriveFileKey(masterKey []byte, fileSaltHex string) ([]byte, error) {
	salt, err := hex.DecodeString(fileSaltHex)
	if err != nil {
		return nil, err
	}
	r := hkdf.New(sha256.New, masterKey, salt, []byte("teledisk-file-v1"))
	key := make([]byte, 32)
	if _, err := io.ReadFull(r, key); err != nil {
		return nil, err
	}
	return key, nil
}

func NewFileEncMeta() (*FileEncMeta, error) {
	iv, err := GenerateSaltHex(16)
	if err != nil {
		return nil, err
	}
	salt, err := GenerateSaltHex(16)
	if err != nil {
		return nil, err
	}
	return &FileEncMeta{Alg: "aes-256-ctr", IV: iv, Salt: salt}, nil
}

// addCounter adds a 64-bit block offset to a 128-bit big-endian IV.
func addCounter(iv []byte, blockIndex uint64) []byte {
	hi := binary.BigEndian.Uint64(iv[0:8])
	lo := binary.BigEndian.Uint64(iv[8:16])
	newLo := lo + blockIndex
	if newLo < lo {
		hi++
	}
	out := make([]byte, 16)
	binary.BigEndian.PutUint64(out[0:8], hi)
	binary.BigEndian.PutUint64(out[8:16], newLo)
	return out
}

// NewCTRStreamAt creates an AES-256-CTR cipher.Stream positioned at an exact byte offset.
func NewCTRStreamAt(masterKey []byte, meta *FileEncMeta, byteOffset int64) (cipher.Stream, error) {
	if len(masterKey) != 32 {
		return nil, errors.New("şifreli dosyayı açmak için ana şifreleme parolası gerekiyor")
	}
	if meta == nil || meta.Alg != "aes-256-ctr" {
		return nil, errors.New("desteklenmeyen şifreleme algoritması")
	}
	if byteOffset < 0 {
		byteOffset = 0
	}
	fileKey, err := DeriveFileKey(masterKey, meta.Salt)
	if err != nil {
		return nil, err
	}
	ivBytes, err := hex.DecodeString(meta.IV)
	if err != nil || len(ivBytes) != 16 {
		return nil, errors.New("geçersiz IV")
	}
	block, err := aes.NewCipher(fileKey)
	if err != nil {
		return nil, err
	}
	blockIndex := uint64(byteOffset) >> 4
	intraOffset := int(uint64(byteOffset) & 15)
	counterIV := addCounter(ivBytes, blockIndex)
	stream := cipher.NewCTR(block, counterIV)
	if intraOffset > 0 {
		discard := make([]byte, intraOffset)
		stream.XORKeyStream(discard, discard)
	}
	return stream, nil
}

type encryptedIndexEnvelope struct {
	Format string `json:"format"`
	Alg    string `json:"alg"`
	Salt   string `json:"salt,omitempty"`
	IV     string `json:"iv"`
	Data   string `json:"data"`
}

// EncryptIndexJSON encrypts the index JSON with AES-256-GCM.
func EncryptIndexJSON(v any, masterKey []byte) ([]byte, error) {
	return EncryptIndexJSONWithSalt(v, masterKey, "")
}

// EncryptIndexJSONWithSalt encrypts the index JSON with AES-256-GCM and embeds
// the public key-derivation salt in the outer envelope for multi-device recovery.
func EncryptIndexJSONWithSalt(v any, masterKey []byte, saltHex string) ([]byte, error) {
	plain, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(masterKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	iv := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(iv); err != nil {
		return nil, err
	}
	sealed := gcm.Seal(nil, iv, plain, nil)
	env := encryptedIndexEnvelope{
		Format: "teledisk-index-gcm-v1",
		Alg:    "aes-256-gcm",
		Salt:   saltHex,
		IV:     hex.EncodeToString(iv),
		Data:   base64.StdEncoding.EncodeToString(sealed),
	}
	return json.Marshal(env)
}

// ExtractIndexSalt reads the public scrypt salt from an encrypted index envelope, if present.
func ExtractIndexSalt(raw []byte) string {
	var env encryptedIndexEnvelope
	if err := json.Unmarshal(raw, &env); err == nil && env.Format == "teledisk-index-gcm-v1" {
		return env.Salt
	}
	return ""
}

// DecryptIndexJSON decrypts an AES-256-GCM encrypted or plain JSON index buffer into dst.
func DecryptIndexJSON(raw []byte, masterKey []byte, dst any) error {
	var env encryptedIndexEnvelope
	if err := json.Unmarshal(raw, &env); err == nil && env.Format == "teledisk-index-gcm-v1" {
		if len(masterKey) != 32 {
			return errors.New("Telegram'daki indeks yedeği şifreli; açmak için şifreleme parolanızı girin")
		}
		iv, err := hex.DecodeString(env.IV)
		if err != nil {
			return err
		}
		sealed, err := base64.StdEncoding.DecodeString(env.Data)
		if err != nil {
			return err
		}
		block, err := aes.NewCipher(masterKey)
		if err != nil {
			return err
		}
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			return err
		}
		plain, err := gcm.Open(nil, iv, sealed, nil)
		if err != nil {
			return errors.New("şifreli indeks açılamadı: şifreleme parolası yanlış olabilir")
		}
		return json.Unmarshal(plain, dst)
	}
	return json.Unmarshal(raw, dst)
}

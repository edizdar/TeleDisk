//go:build windows

package crypto

import (
	"encoding/base64"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ProtectString encrypts a secret string for the current Windows user using DPAPI.
func ProtectString(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	data := []byte(plain)
	in := windows.DataBlob{
		Size: uint32(len(data)),
		Data: &data[0],
	}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, 0, &out); err != nil {
		return "", err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	enc := unsafe.Slice(out.Data, out.Size)
	cp := make([]byte, len(enc))
	copy(cp, enc)
	return base64.StdEncoding.EncodeToString(cp), nil
}

// UnprotectString decrypts a DPAPI-protected string for the current Windows user.
func UnprotectString(encoded string) (string, error) {
	if encoded == "" {
		return "", nil
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	if len(raw) == 0 {
		return "", nil
	}
	in := windows.DataBlob{
		Size: uint32(len(raw)),
		Data: &raw[0],
	}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, nil, 0, nil, 0, &out); err != nil {
		return "", err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	dec := unsafe.Slice(out.Data, out.Size)
	return string(dec), nil
}

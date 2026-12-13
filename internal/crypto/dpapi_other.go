//go:build !windows

package crypto

import "encoding/base64"

func ProtectString(plain string) (string, error) {
	return base64.StdEncoding.EncodeToString([]byte(plain)), nil
}

func UnprotectString(encoded string) (string, error) {
	b, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func ProtectBytes(plain []byte) ([]byte, error) {
	return append([]byte(nil), plain...), nil
}

func UnprotectBytes(raw []byte) ([]byte, error) {
	return append([]byte(nil), raw...), nil
}

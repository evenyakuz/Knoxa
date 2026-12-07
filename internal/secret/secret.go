package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
)

const prefix = "enc:v1:"

type Box struct{ aead cipher.AEAD }

func New(encoded string) (*Box, error) {
	key, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(key) != 32 {
		return nil, errors.New("KNOXA_MASTER_KEY must be a base64-encoded 32-byte key")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("initialize cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("initialize AEAD: %w", err)
	}
	return &Box{aead: aead}, nil
}
func IsEncrypted(value string) bool { return strings.HasPrefix(value, prefix) }
func (b *Box) Encrypt(id, plain string) (string, error) {
	if b == nil {
		return "", errors.New("secret encryption is not configured")
	}
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	ciphertext := b.aead.Seal(nonce, nonce, []byte(plain), []byte("knoxa:endpoint:"+id))
	return prefix + base64.StdEncoding.EncodeToString(ciphertext), nil
}
func (b *Box) Decrypt(id, value string) (string, error) {
	if b == nil || !IsEncrypted(value) {
		return "", errors.New("endpoint secret is not encrypted or key is missing")
	}
	data, err := base64.StdEncoding.Strict().DecodeString(strings.TrimPrefix(value, prefix))
	if err != nil || len(data) < b.aead.NonceSize()+b.aead.Overhead() {
		return "", errors.New("invalid encrypted secret")
	}
	nonce := data[:b.aead.NonceSize()]
	plain, err := b.aead.Open(nil, nonce, data[b.aead.NonceSize():], []byte("knoxa:endpoint:"+id))
	if err != nil {
		return "", errors.New("cannot decrypt endpoint secret")
	}
	return string(plain), nil
}

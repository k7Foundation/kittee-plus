package main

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

// Серверное шифрование чатов (средний уровень): AES-256-GCM,
// ключ хранится в variba.plist (ChatEncryptionKey, base64 32 байта).
// Шифруются тела сообщений в БД; старые открытые сообщения читаются как есть.
const chatEncPrefix = "enc:v1:"

func initChatCipher(keyB64 string) (cipher.AEAD, error) {
	keyB64 = strings.TrimSpace(keyB64)
	if keyB64 == "" {
		return nil, errors.New("ChatEncryptionKey is not configured in variba.plist")
	}
	key, err := base64.StdEncoding.DecodeString(keyB64)
	if err != nil {
		return nil, fmt.Errorf("ChatEncryptionKey must be base64: %w", err)
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("ChatEncryptionKey must decode to 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (s *server) encryptChatBody(plain string) (string, error) {
	if s.chatCipher == nil {
		return "", errors.New("chat encryption is not configured")
	}
	nonce := make([]byte, s.chatCipher.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := s.chatCipher.Seal(nonce, nonce, []byte(plain), nil)
	return chatEncPrefix + base64.RawStdEncoding.EncodeToString(sealed), nil
}

func (s *server) decryptChatBody(stored string) string {
	if !strings.HasPrefix(stored, chatEncPrefix) {
		return stored // обратная совместимость со старыми открытыми сообщениями
	}
	if s.chatCipher == nil {
		return stored
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(stored, chatEncPrefix))
	if err != nil {
		return stored
	}
	ns := s.chatCipher.NonceSize()
	if len(raw) < ns {
		return stored
	}
	plain, err := s.chatCipher.Open(nil, raw[:ns], raw[ns:], nil)
	if err != nil {
		return stored
	}
	return string(plain)
}

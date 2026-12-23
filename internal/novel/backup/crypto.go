package backup

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"

	"golang.org/x/crypto/pbkdf2"
)

// Backup packages can optionally be encrypted with a user password so the
// WebDAV file is useless without it. The format is a small custom binary header
// (magic / version / iterations / salt / nonce) followed by an AES-256-GCM
// ciphertext. The header bytes are bound to the ciphertext as additional
// authenticated data, so tampering with the salt or iteration count fails
// decryption instead of silently producing a wrong key.

const (
	cryptoMagic      = "MMEK" // mimao encrypted backup key package
	cryptoVersion    = 1
	cryptoIterations = 210_000 // PBKDF2-SHA256 work factor
	cryptoKeyLen     = 32      // AES-256
	cryptoSaltLen    = 16
)

var (
	// ErrEmptyPassword is returned when no password is supplied.
	ErrEmptyPassword = errors.New("备份密码不能为空")
	// ErrWrongPassword covers both a wrong password and a corrupted blob; GCM
	// cannot tell them apart, and saying so would leak information.
	ErrWrongPassword = errors.New("密码错误或备份文件已损坏")
	// ErrNotEncrypted is returned by Decrypt on input that is not a MMEK blob.
	ErrNotEncrypted = errors.New("不是加密备份")
)

// Encrypt seals data with password using AES-256-GCM under a PBKDF2-SHA256 key.
func Encrypt(data []byte, password string) ([]byte, error) {
	if password == "" {
		return nil, ErrEmptyPassword
	}
	salt := make([]byte, cryptoSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("生成随机盐失败：%w", err)
	}
	key := pbkdf2.Key([]byte(password), salt, cryptoIterations, cryptoKeyLen, sha256.New)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("生成随机数失败：%w", err)
	}
	header := encodeCryptoHeader(salt, nonce)
	sealed := gcm.Seal(nil, nonce, data, header)
	return append(header, sealed...), nil
}

// Decrypt reverses Encrypt. A wrong password or any tampering yields
// ErrWrongPassword.
func Decrypt(blob []byte, password string) ([]byte, error) {
	if password == "" {
		return nil, ErrEmptyPassword
	}
	if len(blob) < len(cryptoMagic) || string(blob[:len(cryptoMagic)]) != cryptoMagic {
		return nil, ErrNotEncrypted
	}
	pos := len(cryptoMagic)
	if pos >= len(blob) {
		return nil, ErrWrongPassword
	}
	if blob[pos] != cryptoVersion {
		return nil, fmt.Errorf("不支持的备份加密版本：%d", blob[pos])
	}
	pos++
	if pos+4 > len(blob) {
		return nil, ErrWrongPassword
	}
	iterations := binary.BigEndian.Uint32(blob[pos : pos+4])
	pos += 4
	if pos >= len(blob) {
		return nil, ErrWrongPassword
	}
	saltLen := int(blob[pos])
	pos++
	if pos+saltLen > len(blob) {
		return nil, ErrWrongPassword
	}
	salt := blob[pos : pos+saltLen]
	pos += saltLen
	if pos >= len(blob) {
		return nil, ErrWrongPassword
	}
	nonceLen := int(blob[pos])
	pos++
	if pos+nonceLen > len(blob) {
		return nil, ErrWrongPassword
	}
	nonce := blob[pos : pos+nonceLen]
	pos += nonceLen
	headerLen := pos

	key := pbkdf2.Key([]byte(password), salt, int(iterations), cryptoKeyLen, sha256.New)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if nonceLen != gcm.NonceSize() {
		return nil, ErrWrongPassword
	}
	plain, err := gcm.Open(nil, nonce, blob[headerLen:], blob[:headerLen])
	if err != nil {
		return nil, ErrWrongPassword
	}
	return plain, nil
}

// IsEncrypted reports whether blob looks like a MMEK encrypted package.
func IsEncrypted(blob []byte) bool {
	return len(blob) >= len(cryptoMagic) && string(blob[:len(cryptoMagic)]) == cryptoMagic
}

// EncryptDocument encodes doc and seals it with password.
func EncryptDocument(doc Document, password string) ([]byte, error) {
	text, err := doc.Encode()
	if err != nil {
		return nil, err
	}
	return Encrypt([]byte(text), password)
}

// DecryptDocument opens an encrypted backup package and decodes the document.
func DecryptDocument(blob []byte, password string) (Document, error) {
	plain, err := Decrypt(blob, password)
	if err != nil {
		return Document{}, err
	}
	return Decode(string(plain))
}

func encodeCryptoHeader(salt, nonce []byte) []byte {
	out := make([]byte, 0, len(cryptoMagic)+1+4+1+len(salt)+1+len(nonce))
	out = append(out, cryptoMagic...)
	out = append(out, byte(cryptoVersion))
	var iter [4]byte
	binary.BigEndian.PutUint32(iter[:], uint32(cryptoIterations))
	out = append(out, iter[:]...)
	out = append(out, byte(len(salt)))
	out = append(out, salt...)
	out = append(out, byte(len(nonce)))
	out = append(out, nonce...)
	return out
}

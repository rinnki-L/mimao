package backup_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/rinnki-L/mimao/internal/novel/backup"
)

func TestEncryptDecryptRoundTrip(t *testing.T) {
	plain := []byte("mimao 小说备份内容 · unicode ✓ · 0123456789")
	blob, err := backup.Encrypt(plain, "correct horse battery")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if !backup.IsEncrypted(blob) {
		t.Fatal("IsEncrypted should be true for a sealed blob")
	}
	if bytes.Contains(blob, plain) {
		t.Fatal("ciphertext must not contain plaintext")
	}

	got, err := backup.Decrypt(blob, "correct horse battery")
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("round trip mismatch: %q", got)
	}

	// Salt is random: sealing twice yields different bytes.
	blob2, _ := backup.Encrypt(plain, "correct horse battery")
	if bytes.Equal(blob, blob2) {
		t.Fatal("two Encrypt calls must use different salts/nonces")
	}
}

func TestEncryptWrongPassword(t *testing.T) {
	blob, err := backup.Encrypt([]byte("secret"), "right")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := backup.Decrypt(blob, "wrong"); !errors.Is(err, backup.ErrWrongPassword) {
		t.Fatalf("wrong password error = %v, want ErrWrongPassword", err)
	}
	if _, err := backup.Decrypt(blob, ""); !errors.Is(err, backup.ErrEmptyPassword) {
		t.Fatalf("empty password error = %v, want ErrEmptyPassword", err)
	}
	if _, err := backup.Encrypt([]byte("x"), ""); !errors.Is(err, backup.ErrEmptyPassword) {
		t.Fatalf("empty password encrypt error = %v, want ErrEmptyPassword", err)
	}
}

func TestDecryptTamperedOrForeign(t *testing.T) {
	blob, err := backup.Encrypt([]byte("payload"), "pw")
	if err != nil {
		t.Fatal(err)
	}
	// Flip a ciphertext byte.
	tampered := append([]byte(nil), blob...)
	tampered[len(tampered)-1] ^= 0xff
	if _, err := backup.Decrypt(tampered, "pw"); !errors.Is(err, backup.ErrWrongPassword) {
		t.Fatalf("tampered error = %v, want ErrWrongPassword", err)
	}
	// Not a backup package at all.
	if _, err := backup.Decrypt([]byte("just json"), "pw"); !errors.Is(err, backup.ErrNotEncrypted) {
		t.Fatalf("non-encrypted error = %v, want ErrNotEncrypted", err)
	}
}

func TestEncryptDecryptDocument(t *testing.T) {
	doc := backup.NewDocument()
	doc.Progress = []backup.Progress{{BookID: "b1", ChapterIndex: 7}}
	blob, err := backup.EncryptDocument(doc, "pw")
	if err != nil {
		t.Fatal(err)
	}
	got, err := backup.DecryptDocument(blob, "pw")
	if err != nil {
		t.Fatalf("DecryptDocument: %v", err)
	}
	if len(got.Progress) != 1 || got.Progress[0].BookID != "b1" || got.Progress[0].ChapterIndex != 7 {
		t.Fatalf("decoded document = %+v", got.Progress)
	}
}

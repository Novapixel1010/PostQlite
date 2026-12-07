package secrets

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadOrCreateKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "master.key")
	k1, err := LoadOrCreateKey(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(k1) != KeySize {
		t.Fatalf("key length %d", len(k1))
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("perm = %o, want 600", perm)
	}
	k2, err := LoadOrCreateKey(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(k1) != string(k2) {
		t.Fatal("key changed on reload")
	}

	bad := filepath.Join(t.TempDir(), "bad.key")
	os.WriteFile(bad, []byte("short"), 0o600)
	if _, err := LoadOrCreateKey(bad); err == nil {
		t.Fatal("expected error for wrong-size key")
	}
}

func TestEncryptDecrypt(t *testing.T) {
	key := make([]byte, KeySize)
	box, err := NewBox(key)
	if err != nil {
		t.Fatal(err)
	}
	ct, err := box.Encrypt("sk-live-123456", "x.api_key")
	if err != nil {
		t.Fatal(err)
	}
	if ct == "sk-live-123456" {
		t.Fatal("ciphertext equals plaintext")
	}
	pt, err := box.Decrypt(ct, "x.api_key")
	if err != nil || pt != "sk-live-123456" {
		t.Fatalf("roundtrip got %q, %v", pt, err)
	}
	if _, err := box.Decrypt(ct, "linkedin.token"); err == nil {
		t.Fatal("expected failure with different associated data")
	}
	ct2, _ := box.Encrypt("sk-live-123456", "x.api_key")
	if ct == ct2 {
		t.Fatal("nonce reuse: identical ciphertexts")
	}
	other := make([]byte, KeySize)
	other[0] = 1
	box2, _ := NewBox(other)
	if _, err := box2.Decrypt(ct, "x.api_key"); err == nil {
		t.Fatal("expected failure with wrong key")
	}
}

func TestMask(t *testing.T) {
	if got := Mask("short"); got != "••••••••" {
		t.Fatalf("got %q", got)
	}
	if got := Mask("sk-live-abcdefgh"); got != "••••••••efgh" {
		t.Fatalf("got %q", got)
	}
}

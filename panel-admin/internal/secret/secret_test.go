package secret

import (
	"bytes"
	"testing"
)

func TestAuthenticatedEncryption(t *testing.T) {
	b, err := New(bytes.Repeat([]byte{42}, 32))
	if err != nil {
		t.Fatal(err)
	}
	c := b.Seal([]byte("private credentials"), "user.credentials.v1")
	d := b.Seal([]byte("private credentials"), "user.credentials.v1")
	if bytes.Equal(c, d) || bytes.Contains(c, []byte("private credentials")) {
		t.Fatal("nonrandom or plaintext ciphertext")
	}
	p, err := b.Open(c, "user.credentials.v1")
	if err != nil || string(p) != "private credentials" {
		t.Fatal(err)
	}
	if _, err := b.Open(c, "node.settings.v1"); err == nil {
		t.Fatal("purpose substitution accepted")
	}
	c[len(c)-1] ^= 1
	if _, err := b.Open(c, "user.credentials.v1"); err == nil {
		t.Fatal("tamper accepted")
	}
	if _, err := b.Open([]byte{1}, "user.credentials.v1"); err == nil {
		t.Fatal("truncated ciphertext accepted")
	}
}

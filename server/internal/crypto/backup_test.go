package crypto

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestBackupKey(t *testing.T) {
	key, err := NewBackupKey()
	if err != nil {
		t.Fatal(err)
	}
	other, err := NewBackupKey()
	if err != nil {
		t.Fatal(err)
	}
	read, err := ReadBackupKey(strings.NewReader("# created: today\n# public key: " + key.Public() + "\n" + key.identity.String() + "\n"))
	if err != nil || read.Public() != key.Public() {
		t.Fatalf("a file of age-keygen: %v", err)
	}
	var stored bytes.Buffer
	out, err := EncryptBackup(&stored, key.Public())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := out.Write([]byte("a dump")); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	if in, err := read.Decrypt(bytes.NewReader(stored.Bytes())); err != nil {
		t.Error(err)
	} else if text, err := io.ReadAll(in); err != nil || string(text) != "a dump" {
		t.Errorf("%q %v", text, err)
	}
	if _, err := other.Decrypt(bytes.NewReader(stored.Bytes())); err == nil {
		t.Error("another key reads it")
	}
	for name, text := range map[string]string{"private key": key.identity.String(), "nothing": "", "the beginning": key.Public()[:62]} {
		if IsPublicBackupKey(text) {
			t.Errorf("%s counts as a public key", name)
		}
	}
	if _, err := ReadBackupKey(strings.NewReader(key.Public())); err == nil {
		t.Error("the public key counts as a private one")
	}
}

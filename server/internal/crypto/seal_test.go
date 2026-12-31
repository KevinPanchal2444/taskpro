package crypto

import (
	"bytes"
	"errors"
	"testing"
)

func TestSeal(t *testing.T) {
	key, other := bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32)
	sealed, err := Seal(key, "imports 1", "token")
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := Seal(key, "imports 1", "token"); bytes.Equal(sealed, again) || bytes.Contains(sealed, []byte("token")) {
		t.Error("the sealed secret tells something")
	}
	if secret, err := Unseal(key, "imports 1", sealed); secret != "token" || err != nil {
		t.Error(secret, err)
	}
	changed := bytes.Clone(sealed)
	changed[len(changed)-1] ^= 1
	for name, try := range map[string]func() (string, error){
		"another place": func() (string, error) { return Unseal(key, "imports 2", sealed) },
		"another key":   func() (string, error) { return Unseal(other, "imports 1", sealed) },
		"changed":       func() (string, error) { return Unseal(key, "imports 1", changed) },
		"empty":         func() (string, error) { return Unseal(key, "imports 1", nil) },
	} {
		if secret, err := try(); secret != "" || !errors.Is(err, ErrSealed) {
			t.Errorf("%s: %q %v", name, secret, err)
		}
	}
	if _, err := Seal([]byte("short"), "", ""); err == nil {
		t.Error("a short key is taken")
	}
}

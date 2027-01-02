package crypto

import (
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

var key = []byte("0123456789abcdef0123456789abcdef")

// Other keys would end all sessions of the apps and lock the server out of its database.
func TestKeysStayTheSame(t *testing.T) {
	for purpose, want := range map[Purpose]string{
		"token:refresh": "d7d880e8f7779201eca12f36c6f497d2e523266d09a7a74eae5505df443b7029", // gitleaks:allow, from the invented key above
		"retired:1":     "f157e51a92d589b596207bb35eaba3a59dbf398ffa83b66b39a4e6e6e0ab8c73", // gitleaks:allow, from the invented key above
		"token:access":  "a34e4f423429e58afa839969af0f331fd9963a3442f281c1a306aefef4d461cb", // gitleaks:allow, from the invented key above
	} {
		if got, err := Derive(key, purpose); err != nil || hex.EncodeToString(got) != want {
			t.Errorf("%s: %x, %v", purpose, got, err)
		}
	}
	seen := map[string]Purpose{}
	for _, purpose := range []Purpose{DatabaseApp, DatabaseAuth, DatabaseWorker, TokenRefresh, TokenAccess, LinkReset, LinkEmail, LinkEmailStop, LinkInvite, LinkSetup} {
		password, err := Password(key, purpose)
		if other, twice := seen[password]; twice || err != nil || len(password) != 43 {
			t.Errorf("%s: %d characters, same as %q, %v", purpose, len(password), other, err)
		}
		seen[password] = purpose
	}
}

func TestShortSecretKey(t *testing.T) {
	for _, short := range [][]byte{nil, key[:31]} {
		if _, err := Password(short, DatabaseApp); err == nil {
			t.Errorf("a secret key of %d bytes was accepted", len(short))
		}
	}
}

func TestLinks(t *testing.T) {
	id := uuid.MustParse("0198f3c1-7a52-7c11-9d0e-2b8f4c6a1e90")
	token, err := SignLink(key, LinkReset, id)
	if err != nil {
		t.Fatal(err)
	}
	// A change here would end all links that are on their way.
	if want := "0198f3c1-7a52-7c11-9d0e-2b8f4c6a1e90.5-1PBxejOWbY_tMwE2oxAabE7EpsWMOfWWSwyB5Ql50"; token != want { // gitleaks:allow, from the invented key above
		t.Errorf("the link became %s", token)
	}
	if got, err := OpenLink(key, LinkReset, token); err != nil || got != id {
		t.Errorf("%v, %v", got, err)
	}
	other := []byte("another key with 32 bytes, wrong")
	text, signature, _ := strings.Cut(token, ".")
	last := token[:len(token)-1] + string(token[len(token)-1]+1) // the same bytes for a careless decoder
	for name, try := range map[string]struct {
		key     []byte
		purpose Purpose
		token   string
	}{
		"another purpose":     {key, LinkEmail, token},
		"another key":         {other, LinkReset, token},
		"another id":          {key, LinkReset, "0198f3c1-7a52-7c11-9d0e-2b8f4c6a1e91." + signature},
		"cut off":             {key, LinkReset, token[:len(token)-1]},
		"only the id":         {key, LinkReset, text},
		"no signature":        {key, LinkReset, text + "."},
		"more at the end":     {key, LinkReset, token + "A"},
		"padding":             {key, LinkReset, token + "="},
		"more at the front":   {key, LinkReset, " " + token},
		"other spare bits":    {key, LinkReset, last},
		"id in large letters": {key, LinkReset, strings.ToUpper(text) + "." + signature},
		"id without dashes":   {key, LinkReset, strings.ReplaceAll(text, "-", "") + "." + signature},
		"empty":               {key, LinkReset, ""},
	} {
		if got, err := OpenLink(try.key, try.purpose, try.token); !errors.Is(err, ErrLink) || got != uuid.Nil {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
	if _, err := OpenLink(key[:31], LinkReset, token); err == nil || errors.Is(err, ErrLink) {
		t.Errorf("a short secret key is a fault of the server, not of the link: %v", err)
	}
}

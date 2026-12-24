package crypto

import (
	"encoding/hex"
	"testing"
)

var key = []byte("0123456789abcdef0123456789abcdef")

// Other keys would end all sessions of the apps and lock the server out of its database.
func TestKeysStayTheSame(t *testing.T) {
	for purpose, want := range map[Purpose]string{
		"token:refresh": "d7d880e8f7779201eca12f36c6f497d2e523266d09a7a74eae5505df443b7029", // gitleaks:allow, from the invented key above
		"token:access":  "a34e4f423429e58afa839969af0f331fd9963a3442f281c1a306aefef4d461cb", // gitleaks:allow, from the invented key above
	} {
		if got, err := Derive(key, purpose); err != nil || hex.EncodeToString(got) != want {
			t.Errorf("%s: %x, %v", purpose, got, err)
		}
	}
	seen := map[string]Purpose{}
	for _, purpose := range []Purpose{DatabaseApp, DatabaseAuth, DatabaseWorker, TokenRefresh, TokenAccess} {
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

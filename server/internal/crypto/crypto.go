// Package crypto is the only one that handles keys. All of them come from the one secret key of the installation.
package crypto

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
)

// Purpose keeps keys apart: a key that leaks in one place does not help in another.
type Purpose string

const (
	DatabaseApp    Purpose = "db:taskpro_app"
	DatabaseAuth   Purpose = "db:taskpro_auth"
	DatabaseWorker Purpose = "db:taskpro_worker"
	TokenRefresh   Purpose = "token:refresh"
	TokenAccess    Purpose = "token:access"
)

// Derive works out the 32 bytes for a purpose. The same secret key always gives the same.
func Derive(secretKey []byte, purpose Purpose) ([]byte, error) {
	if len(secretKey) != 32 {
		return nil, errors.New("the secret key must have 32 bytes")
	}
	return hkdf.Key(sha256.New, secretKey, nil, string(purpose), 32)
}

// Password is Derive as text, for a role of the database.
func Password(secretKey []byte, purpose Purpose) (string, error) {
	key, err := Derive(secretKey, purpose)
	return base64.RawURLEncoding.EncodeToString(key), err
}

// PasswordVerifier is what PostgreSQL stores for a password (SCRAM-SHA-256, RFC 5803). Sending this instead of
// the password keeps the password out of PostgreSQL's log.
func PasswordVerifier(password string) (string, error) {
	const rounds = 4096
	salt := make([]byte, 16)
	_, _ = rand.Read(salt) // never fails, it stops the program instead
	salted, err := pbkdf2.Key(sha256.New, password, salt, rounds, 32)
	if err != nil {
		return "", err
	}
	stored := sha256.Sum256(sign(salted, "Client Key"))
	encode := base64.StdEncoding.EncodeToString
	return fmt.Sprintf("SCRAM-SHA-256$%d:%s$%s:%s", rounds, encode(salt), encode(stored[:]), encode(sign(salted, "Server Key"))), nil
}

func sign(key []byte, text string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(text))
	return mac.Sum(nil)
}

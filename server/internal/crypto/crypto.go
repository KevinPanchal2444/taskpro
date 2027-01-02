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
	"strings"

	"github.com/google/uuid"
)

// Purpose keeps keys apart: a key that leaks in one place does not help in another.
type Purpose string

const (
	DatabaseApp    Purpose = "db:taskpro_app"
	DatabaseAuth   Purpose = "db:taskpro_auth"
	DatabaseWorker Purpose = "db:taskpro_worker"
	TokenRefresh   Purpose = "token:refresh"
	TokenAccess    Purpose = "token:access"
	LinkReset      Purpose = "link:reset"
	LinkEmail      Purpose = "link:email"
	LinkEmailStop  Purpose = "link:email-stop" // goes to the old address, which must not be able to confirm the new one
	LinkInvite     Purpose = "link:invite"
	LinkInviteCopy Purpose = "link:invite-copy" // shown for copying, so it does not prove that somebody reads the mail of the address
	LinkSetup      Purpose = "link:setup"
)

// Derive works out the 32 bytes for a purpose. The same secret key always gives the same.
func Derive(secretKey []byte, purpose Purpose) ([]byte, error) {
	if len(secretKey) != 32 {
		return nil, errors.New("the secret key must have 32 bytes")
	}
	return hkdf.Key(sha256.New, secretKey, nil, string(purpose), 32)
}

// Fingerprint recognises a secret key that is no longer in use. Nobody can work out the key or anything else of it.
func Fingerprint(secretKey []byte) ([]byte, error) { return Derive(secretKey, "retired:1") }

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

// SignLink makes the secret part of a mailed link: the id of a row and a signature. It is made when the mail is sent
// and stored nowhere, so whoever reads the database or the queue has no link.
func SignLink(secretKey []byte, purpose Purpose, id uuid.UUID) (string, error) {
	key, err := Derive(secretKey, purpose)
	if err != nil {
		return "", err
	}
	return id.String() + "." + base64.RawURLEncoding.EncodeToString(sign(key, id.String())), nil
}

// ErrLink means that a link was not made by SignLink with this key, purpose and id.
var ErrLink = errors.New("the link is not valid")

// OpenLink returns the id in what SignLink made. Whether the link was used or is too old stands in the row.
func OpenLink(secretKey []byte, purpose Purpose, token string) (uuid.UUID, error) {
	text, _, _ := strings.Cut(token, ".")
	id, err := uuid.Parse(text)
	if err != nil {
		return uuid.Nil, ErrLink
	}
	// Comparing the whole text refuses every other way to write the same id or signature.
	right, err := SignLink(secretKey, purpose, id)
	if err != nil {
		return uuid.Nil, err
	}
	if !hmac.Equal([]byte(token), []byte(right)) {
		return uuid.Nil, ErrLink
	}
	return id, nil
}

package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"errors"
)

// SealedSecrets is for what the server must be able to read again, such as the token for another program.
const SealedSecrets Purpose = "seal:1"

// ErrSealed means that something was not sealed by Seal with this key and for this place.
var ErrSealed = errors.New("the stored secret cannot be opened")

func sealer(secretKey []byte) (cipher.AEAD, error) {
	key, err := Derive(secretKey, SealedSecrets)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// Seal encrypts a secret for one place, such as "imports.credentials_sealed" and the id of the row. Whoever can write to
// the database cannot move it to another one, where somebody else could use it.
func Seal(secretKey []byte, place, secret string) ([]byte, error) {
	s, err := sealer(secretKey)
	if err != nil {
		return nil, err
	}
	return s.Seal(nil, nil, []byte(secret), []byte(place)), nil // #nosec G407 -- this kind makes a random nonce itself and takes none
}

// Unseal is the way back.
func Unseal(secretKey []byte, place string, sealed []byte) (string, error) {
	s, err := sealer(secretKey)
	if err != nil {
		return "", err
	}
	secret, err := s.Open(nil, nil, sealed, []byte(place))
	if err != nil {
		return "", ErrSealed
	}
	return string(secret), nil
}

package crypto

import (
	"bufio"
	"errors"
	"io"

	"filippo.io/age"
)

// BackupKey is a private key of age, with which an encrypted backup can be read. Its text is shown nowhere. It is of the
// kind that age-keygen 1.4 makes. The older kind, with short public keys, is deprecated: a quantum computer breaks it.
type BackupKey struct{ identity *age.HybridIdentity }

// NewBackupKey makes a key that only this process knows.
func NewBackupKey() (*BackupKey, error) {
	identity, err := age.GenerateHybridIdentity()
	return &BackupKey{identity}, err
}

// ReadBackupKey finds the first private key in lines as age-keygen writes them.
func ReadBackupKey(in io.Reader) (*BackupKey, error) {
	for lines := bufio.NewScanner(in); lines.Scan(); {
		if identity, err := age.ParseHybridIdentity(lines.Text()); err == nil {
			return &BackupKey{identity}, nil
		}
	}
	return nil, errors.New("no private key was given; it is one line that begins with AGE-SECRET-KEY-PQ-1")
}

// Public is the key that belongs to it and may be known.
func (k *BackupKey) Public() string { return k.identity.Recipient().String() }

// Decrypt reads what EncryptBackup wrote for this key. It refuses changed content.
func (k *BackupKey) Decrypt(in io.Reader) (io.Reader, error) { return age.Decrypt(in, k.identity) }

// IsPublicBackupKey finds typing mistakes too, because a key contains a checksum.
func IsPublicBackupKey(text string) bool {
	_, err := age.ParseHybridRecipient(text)
	return err == nil
}

// EncryptBackup returns a writer for content that each of the public keys opens. Close writes the end.
func EncryptBackup(out io.Writer, publicKeys ...string) (io.WriteCloser, error) {
	var recipients []age.Recipient
	for _, key := range publicKeys {
		recipient, err := age.ParseHybridRecipient(key)
		if err != nil {
			return nil, errors.New("this is not a public key of age")
		}
		recipients = append(recipients, recipient)
	}
	return age.Encrypt(out, recipients...)
}

package identity

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity/common"
)

// ShortestEver is the lowest length that an administrator can choose.
const ShortestEver = 8

// queue lets few passwords be computed at once, because each takes 19 MiB, and few wait.
type queue struct{ places, running chan struct{} }

func newQueue() queue { return queue{make(chan struct{}, 4+20), make(chan struct{}, 4)} }

// enter waits for a turn. Whoever gets one calls leave.
func (q queue) enter(ctx context.Context) (leave func(), err error) {
	select {
	case q.places <- struct{}{}:
	default:
		return nil, fmt.Errorf("%w: too many passwords to check", db.ErrBusy)
	}
	select {
	case q.running <- struct{}{}:
		return func() { <-q.running; <-q.places }, nil
	case <-ctx.Done():
		<-q.places
		return nil, ctx.Err()
	}
}

const (
	memory = 19 << 10 // in KiB
	rounds = 2
	lanes  = 1
)

var encode = base64.RawStdEncoding.EncodeToString

func hashPassword(password string) string {
	salt := random(16)
	return passwordText(salt, compute(password, salt, rounds, memory, lanes))
}

// compute gives its memory back before the next one begins. Without that the rest of up to four earlier passwords would
// still lie there, and twenty sign-ins at once would take more than 150 MB.
func compute(password string, salt []byte, t, m uint32, p uint8) []byte {
	key := argon2.IDKey([]byte(password), salt, t, m, p, 32)
	runtime.GC()
	return key
}

// noPassword takes as long to check as a real hash, and no password fits it.
func noPassword() string { return passwordText(random(16), random(32)) }

func passwordText(salt, key []byte) string {
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, memory, rounds, lanes, encode(salt), encode(key))
}

// fits uses the parameters of the stored text, so that old passwords still work after ours change.
func fits(password, stored string) (bool, error) {
	var version int
	var m, t uint32
	var p uint8
	var rest string
	_, err := fmt.Sscanf(stored, "$argon2id$v=%d$m=%d,t=%d,p=%d$%s", &version, &m, &t, &p, &rest)
	saltText, keyText, _ := strings.Cut(rest, "$")
	salt, err2 := base64.RawStdEncoding.DecodeString(saltText)
	key, err3 := base64.RawStdEncoding.DecodeString(keyText)
	if err := errors.Join(err, err2, err3); err != nil || version != argon2.Version || t == 0 || p == 0 || len(key) != 32 {
		return false, errors.New("a stored password has an unknown form")
	}
	return subtle.ConstantTimeCompare(compute(password, salt, t, m, p), key) == 1, nil
}

func random(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b) // never fails, it stops the program instead
	return b
}

// checkPassword refuses what an attacker tries first. Length counts most, so nothing is asked about kinds of characters.
func checkPassword(password string, shortest int, name, email string) error {
	refuse := func(code, message string) error { return Invalid{{"password", code, message}} }
	if utf8.RuneCountInString(password) < shortest {
		return refuse("too_short", fmt.Sprintf("Use at least %d characters. A few words are easy to remember", shortest))
	}
	lower, email, name := strings.ToLower(password), strings.ToLower(email), strings.ToLower(name)
	local, _, _ := strings.Cut(email, "@")
	words := []string{"taskpro", ""}
	for _, w := range append([]string{email, local}, strings.Fields(name)...) {
		if utf8.RuneCountInString(w) >= 3 {
			words = append(words, w, "")
		}
	}
	rest := strings.NewReplacer(words...).Replace(lower)
	switch {
	case utf8.RuneCountInString(rest) < ShortestEver:
		return refuse("contains_name", "This is little more than your name, your address or the name of this product")
	case isSequence(rest) || isRepeated(rest):
		return refuse("too_simple", "This is a simple sequence, or the same piece again and again")
	case slices.ContainsFunc([]string{lower, rest, strings.Trim(lower, digits), strings.Trim(rest, digits)}, common.Contains):
		return refuse("common", "Many people use this password, alone or with digits around it, so it is tried first")
	}
	return nil
}

const digits = "0123456789"

// isRepeated finds "passwordpassword": only then does a text stand in the middle of its double.
func isRepeated(password string) bool {
	return strings.Contains((password + password)[1:2*len(password)-1], password)
}

// isSequence finds "aaaaaaaa", "12345678" and "qwertyuiopasdfgh": at least three of four characters repeat the one
// before or are its neighbour in the alphabet, in the digits or on the keyboard.
func isSequence(password string) bool {
	const rows = "01234567890\x00abcdefghijklmnopqrstuvwxyz\x00qwertyuiop\x00asdfghjkl\x00zxcvbnm"
	characters := []rune(password)
	jumps := 0
	for i := 1; i < len(characters); i++ {
		a, b := string(characters[i-1]), string(characters[i])
		if a != b && !strings.Contains(rows, a+b) && !strings.Contains(rows, b+a) {
			jumps++
		}
	}
	return jumps*4 < len(characters)
}

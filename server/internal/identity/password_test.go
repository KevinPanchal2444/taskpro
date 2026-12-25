package identity

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
)

func TestHash(t *testing.T) {
	const password = "kettle orbit lantern"
	stored := hashPassword(password)
	if !strings.HasPrefix(stored, "$argon2id$v=19$m=19456,t=2,p=1$") || stored == hashPassword(password) {
		t.Errorf("stored as %s", stored)
	}
	for _, c := range []struct {
		password, stored string
		right, broken    bool
	}{
		{password, stored, true, false},
		{password + " ", stored, false, false},
		{"", stored, false, false},
		{"", noPassword(), false, false},
		// From the tests of Argon2's reference program, with less memory than ours.
		{"password", "$argon2id$v=19$m=256,t=2,p=1$c29tZXNhbHQ$nf65EOgLrQMR/uIPnA4rEsF5h7TKyQwu9U1bMCHGi/4", true, false},
		{password, "", false, true},
		{password, strings.Replace(stored, "v=19", "v=16", 1), false, true},
		{password, strings.Replace(stored, "t=2", "t=0", 1), false, true},
		{password, stored[:len(stored)-4], false, true},
	} {
		if right, err := fits(c.password, c.stored); right != c.right || err != nil != c.broken {
			t.Errorf("%q with %s: %t, %v", c.password, c.stored, right, err)
		}
	}
}

func TestCheckPassword(t *testing.T) {
	for password, want := range map[string]string{
		"kettle orbit lantern":         "",
		"correct horse battery staple": "",
		"taskpro kettle orbit":         "",
		"äöüäöüßéèêñçøåæ":              "", // 15 characters, more bytes
		"äöüäöüßéèêñçøå":               "too_short",
		"kettle orbit":                 "too_short",
		"":                             "too_short",
		"aaaaaaaaaaaaaaaa":             "too_simple",
		"123456789012345":              "too_simple",
		"9876543210987654":             "too_simple",
		"abcdefghijklmnop":             "too_simple",
		"QwertyuiopAsdfgh":             "too_simple",
		"1234567812345678":             "too_simple",
		"taskpro123456789":             "too_simple",
		"TaskproTaskpro!!":             "contains_name",
		"ann.smith@example.com":        "contains_name",
		"Smith-Annabel-Smith":          "contains_name",
		"annabel1234smith":             "contains_name",
		"football taskpro":             "", // the space makes another word of it
		"footballtaskpro":              "common",
		"passwordpassword":             "too_simple",
		"LetMeInLetMeInLetMeIn":        "too_simple",
		"abcabcabcabcabc":              "too_simple",
		"footballtaskprofootball":      "too_simple",
		"password7391846":              "common",
		"taskpro7391846football":       "common",
		"7391846Password":              "common",
		"2027password2027":             "common",
		"kettle orbit 739":             "",
		"739184620518394":              "",
	} {
		var got string
		if f, ok := errors.AsType[Invalid](checkPassword(password, 15, "Annabel Smith", "Ann.Smith@example.com")); ok {
			got = f[0].Code
		}
		if got != want {
			t.Errorf("%q: got %q, want %q", password, got, want)
		}
	}
	if checkPassword("football", 8, "", "") == nil || checkPassword("kettle-7", 8, "", "") != nil {
		t.Error("with 8 characters, a common password must be refused and another one accepted")
	}
}

func TestQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := newQueue()
		var mu sync.Mutex
		running, most, done, busy := 0, 0, 0, 0
		for range 30 {
			go func() {
				leave, err := q.enter(t.Context())
				mu.Lock()
				defer mu.Unlock()
				if errors.Is(err, db.ErrBusy) {
					busy++
					return
				}
				running++
				most = max(most, running)
				mu.Unlock()
				time.Sleep(time.Second)
				mu.Lock()
				running--
				done++
				leave()
			}()
		}
		synctest.Wait()
		mu.Lock()
		if busy != 6 {
			t.Errorf("%d of 30 were refused at once, want 6", busy)
		}
		mu.Unlock()
		ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
		defer cancel()
		time.Sleep(time.Second)
		synctest.Wait() // four are done, so there is a place to wait
		if _, err := q.enter(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("waiting did not end with the request: %v", err)
		}
		time.Sleep(time.Minute)
		mu.Lock()
		defer mu.Unlock()
		if most != 4 || done != 24 || len(q.places) != 0 || len(q.running) != 0 {
			t.Errorf("%d at once, %d done, %d places taken", most, done, len(q.places))
		}
	})
}

func TestCheckName(t *testing.T) {
	for name, fits := range map[string]bool{
		"A": true, "Änn B.": true, "李": true, "123": true, "?": true, strings.Repeat("ä", 10): true,
		"👩\u200d💻": true, "❤\ufe0f": true, "e\u0301": true, "می\u200cخواهم": true, "שלום": true, "A\u200bB": true,
		"": false, strings.Repeat("ä", 11): false, "a\nb": false, "a\x00b": false, "a\u0085b": false, "a\u2028b": false, "a\u2029b": false,
		" ": false, "\u00a0": false, "\u200b": false, "\u2060\u2060": false, "\u200d": false, "\ufe0f": false, "\u0301": false, "\u3164": false, "\u2800": false, "\U000e0041": false,
		"\u202egnitset": false, "a\u2066b": false, "\u200fשלום": true, "\u200f": false,
	} {
		var faults Invalid
		if faults.CheckName("name", name, 10); (faults == nil) != fits {
			t.Errorf("%+q: %v, want %t", name, faults, fits)
		}
	}
}

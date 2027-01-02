package identity

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"image/color"
	"strings"
	"time"

	"github.com/boombuler/barcode/qr"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/hotp"
	"github.com/pquerna/otp/totp"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/mail"
)

const (
	codeLength    = 30 * time.Second
	wrongCodes    = 5  // for one password; then it is asked again
	wrongCodesDay = 20 // for an account, from anywhere. A new password does not set this back, and a recovery code still works
	recoveryCodes = 10
)

// Secret is what an authenticator app needs.
type Secret struct {
	Text    string // to type
	Address string // for an app on the same device
	QR      string // the address as a path of SVG, in squares of 1 × 1
	Size    int    // of the picture, in such squares
}

// counterNow is the number of the code that is shown at a moment.
func counterNow(now time.Time) int64 { return now.Unix() / int64(codeLength/time.Second) }

func codeOf(secret string, counter int64) (string, error) {
	return hotp.GenerateCodeCustom(secret, uint64(counter), hotp.ValidateOpts{Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1}) // #nosec G115 -- after 1970
}

// counterOf finds which code somebody has typed: the one of now, or that before or after it, because clocks differ.
func counterOf(secret, code string, now time.Time) (counter int64, right bool, err error) {
	for _, c := range []int64{counterNow(now), counterNow(now) - 1, counterNow(now) + 1} {
		want, err := codeOf(secret, c)
		if err != nil {
			return 0, false, err
		}
		if subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return c, true, nil
		}
	}
	return 0, false, nil
}

// SecondStepPlace is for which row the secret of somebody is sealed.
func SecondStepPlace(user uuid.UUID) string { return "auth.totp.secret_sealed " + user.String() }

// offer makes a new secret for somebody who has no second step yet. It counts only after a first code.
func (a *Accounts) offer(ctx context.Context, tx *db.Tx, user uuid.UUID, email string) (s Secret, err error) {
	name, err := tx.InstallationName(ctx)
	if err != nil {
		return s, err
	}
	// A colon would end the name in the address for the app.
	key, err := totp.Generate(totp.GenerateOpts{Issuer: strings.ReplaceAll(name, ":", " "), AccountName: email})
	if err != nil {
		return s, err
	}
	sealed, err := crypto.Seal(a.secretKey, SecondStepPlace(user), key.Secret())
	if err != nil {
		return s, err
	}
	n, err := tx.OfferTotp(ctx, gen.OfferTotpParams{UserID: user, SecretSealed: sealed})
	if err != nil {
		return s, err
	}
	if n == 0 {
		return s, Invalid{{"code", "on", "The second step is on already. Switch it off first, if you want to use another app"}}
	}
	s = Secret{Text: key.Secret(), Address: key.URL()}
	s.QR, s.Size, err = drawQR(s.Address)
	return s, err
}

// drawQR draws only the dark squares, each row in as few pieces as possible.
func drawQR(text string) (path string, size int, err error) {
	code, err := qr.Encode(text, qr.M, qr.Auto)
	if err != nil {
		return "", 0, err
	}
	var b strings.Builder
	size = code.Bounds().Dx()
	for y := range size {
		for x := 0; x < size; x++ {
			from := x
			for x < size && code.At(x, y) == color.Black {
				x++
			}
			if x > from {
				fmt.Fprintf(&b, "M%d %dh%dv1h-%dz", from, y, x-from, x-from)
			}
		}
	}
	return b.String(), size, nil
}

// firstCode switches the second step on with a first code, and gives the recovery codes. All sessions but one end: nobody
// was asked for a code in them, and with the password they could switch the second step off again. A change of the address
// that was begun ends too, because it needed no more than the password.
func (a *Accounts) firstCode(ctx context.Context, tx *db.Tx, c Client, now time.Time, user, keep uuid.UUID, sealed []byte, code string) ([]string, error) {
	secret, err := crypto.Unseal(a.secretKey, SecondStepPlace(user), sealed)
	if err != nil {
		return nil, Invalid{{"code", "again", "This set-up cannot go on. Please begin it again"}}
	}
	counter, right, err := counterOf(secret, plainCode(code), now)
	if err != nil {
		return nil, err
	}
	if !right {
		return nil, errWrongCode
	}
	n, err := tx.ActivateTotp(ctx, gen.ActivateTotpParams{UserID: user, SecretSealed: sealed, Counter: counter, Now: now})
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, errWrongCode // another window has begun the set-up anew
	}
	if _, err := tx.EndOtherSessions(ctx, gen.EndOtherSessionsParams{UserID: user, Keep: keep, Now: &now}); err != nil {
		return nil, err
	}
	if err := tx.EndAddressChange(ctx, gen.EndAddressChangeParams{UserID: user, Now: &now}); err != nil {
		return nil, err
	}
	if err := record(ctx, tx, c, now, "second_step_on", &user, nil); err != nil {
		return nil, err
	}
	if err := tx.Queue(ctx, mail.Job{Mail: mail.SecondStepOn, ID: user}); err != nil {
		return nil, err
	}
	return newRecoveryCodes(ctx, tx, user)
}

var errWrongCode = Invalid{{"code", "wrong", "This code is not right, or it was used already. Wait for the next one in your app"}}

// newRecoveryCodes takes the place of all older ones. They are 80 random bits each, so a hash without salt is enough.
func newRecoveryCodes(ctx context.Context, tx *db.Tx, user uuid.UUID) (codes []string, err error) {
	var hashes [][]byte
	for range recoveryCodes {
		text := strings.ToLower(rand.Text()[:16])
		codes = append(codes, text[:4]+"-"+text[4:8]+"-"+text[8:12]+"-"+text[12:])
		hashes = append(hashes, hash(text))
	}
	if err := tx.RemoveRecoveryCodes(ctx, user); err != nil {
		return nil, err
	}
	return codes, tx.AddRecoveryCodes(ctx, gen.AddRecoveryCodesParams{UserID: user, Hashes: hashes})
}

// plainCode is a code without what people or apps put between its parts.
func plainCode(typed string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' || r == '\u00a0' {
			return -1
		}
		return r
	}, strings.ToLower(strings.TrimSpace(typed)))
}

// pending finds the session of somebody who has entered only the password. ErrRefused: there is none, or it took too long.
func (a *Accounts) pending(ctx context.Context, tx *db.Tx, c Client, now time.Time) (gen.PendingSessionRow, error) {
	p, err := tx.PendingSession(ctx, gen.PendingSessionParams{TokenHash: hash(c.Token), Now: now})
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !p.Active && !p.Required { // or it was switched off meanwhile
		return p, ErrRefused
	}
	return p, err
}

// BeginAtSignIn gives a secret to somebody who has to set up the second step before they are signed in.
func (a *Accounts) BeginAtSignIn(ctx context.Context, c Client) (s Secret, err error) {
	err = a.db.Auth(ctx, func(tx *db.Tx) error {
		p, err := a.pending(ctx, tx, c, a.now())
		if err != nil {
			return err
		}
		s, err = a.offer(ctx, tx, p.UserID, p.Email)
		return err
	})
	return s, err
}

// GiveUp forgets a password that was entered without a code after it.
func (a *Accounts) GiveUp(ctx context.Context, c Client) error {
	now := a.now()
	return a.db.AuthQuery(ctx, func(q *gen.Queries) error {
		return q.EndPendingSession(ctx, gen.EndPendingSessionParams{TokenHash: hash(c.Token), Now: &now})
	})
}

// EnterCode is the second step of the sign-in: a code of the app, or a recovery code. The session goes on with the token
// that this returns. Whoever had to set up the second step first also gets the recovery codes.
func (a *Accounts) EnterCode(ctx context.Context, c Client, typed string) (token string, codes []string, err error) {
	now, code := a.now(), plainCode(typed)
	isRecovery := len(code) > 6
	var p gen.PendingSessionRow
	var tries tries
	var inARow, inSession int32
	// As with passwords, a try counts as wrong before it is looked at.
	err = a.db.Auth(ctx, func(tx *db.Tx) (err error) {
		if p, err = a.pending(ctx, tx, c, now); err != nil {
			return err
		}
		tries = triesOf(p.Email, c.IP)
		if inARow, err = tries.count(ctx, tx, now); err != nil {
			return err
		}
		if !isRecovery {
			if _, err = add(ctx, tx, codesOfDay(p.UserID), now, upTo(wrongCodesDay, forgotten, now)); err != nil {
				if _, closed := errors.AsType[TooMany](err); closed {
					err = Invalid{{"code", "closed", "There were too many wrong codes for this account. Use one of your recovery codes, or try again tomorrow"}}
				}
				return err
			}
		}
		inSession, err = add(ctx, tx, codesOfSession(p.ID), now, func(c *gen.LockThrottleRow) { c.Hits++; c.WindowStart = now })
		return err
	})
	if err != nil {
		return "", nil, err
	}
	var secret string
	var counter int64
	right := inSession <= wrongCodes
	if right && p.Active && !isRecovery {
		if secret, err = crypto.Unseal(a.secretKey, SecondStepPlace(p.UserID), p.SecretSealed); err != nil {
			return "", nil, Invalid{{"code", "sealed", "The server cannot check codes of your app any more. Use one of your recovery codes, or ask your administrator"}}
		}
		if counter, right, err = counterOf(secret, code, now); err != nil {
			return "", nil, err
		}
	}
	if right {
		err = a.db.Auth(ctx, func(tx *db.Tx) (err error) {
			// The counters before the person, as at the sign-in. Otherwise the two could wait for each other.
			if err := tries.forgive(ctx, tx); err != nil {
				return err
			}
			for _, key := range []string{codesOfDay(p.UserID), codesOfSession(p.ID)} {
				if err := tx.ClearThrottle(ctx, key); err != nil {
					return err
				}
			}
			if _, err := tx.LockPerson(ctx, p.UserID); err != nil {
				return err
			}
			var n int64 = 1
			kind := "sign_in"
			switch {
			case !p.Active:
				codes, err = a.firstCode(ctx, tx, c, now, p.UserID, p.ID, p.SecretSealed, code)
			case isRecovery:
				kind = "recovery_code_used"
				n, err = tx.UseRecoveryCode(ctx, gen.UseRecoveryCodeParams{UserID: p.UserID, CodeHash: hash(code), Now: now})
			default:
				n, err = tx.UseTotp(ctx, gen.UseTotpParams{UserID: p.UserID, Counter: counter})
			}
			if err != nil {
				return err
			}
			if n == 0 {
				return errWrongCode
			}
			token = newToken()
			n, err = tx.CompleteSession(ctx, gen.CompleteSessionParams{ID: p.ID, OldTokenHash: hash(c.Token), TokenHash: hash(token), Now: now, TokenExpiresAt: now.Add(unusedLength)})
			if err != nil {
				return err
			}
			if n == 0 {
				return ErrRefused // it has ended, or another window was faster
			}
			return record(ctx, tx, c, now, kind, &p.UserID, &p.ID)
		})
		fault, isInvalid := errors.AsType[Invalid](err)
		if !isInvalid || fault[0].Code != "wrong" {
			if err != nil {
				return "", nil, err
			}
			return token, codes, nil
		}
	}
	stored := ""
	if p.PasswordHash != nil {
		stored = *p.PasswordHash
	}
	if err := a.failed(ctx, c, now, tries, inARow, &p.UserID, stored, "code_failed"); err != nil {
		return "", nil, err
	}
	if inSession >= wrongCodes {
		if err := a.GiveUp(context.WithoutCancel(ctx), c); err != nil {
			return "", nil, err
		}
		return "", nil, Invalid{{"code", "again", "There were too many wrong codes. Please begin again with your password"}}
	}
	return "", nil, errWrongCode
}

func codesOfDay(user uuid.UUID) string        { return "codes:" + user.String() }
func codesOfSession(session uuid.UUID) string { return "codes-session:" + session.String() }

// SecondStep is how the second step of somebody stands.
type SecondStep = gen.SecondStepOfRow

// SecondStepOf tells whether the second step is on, and how many recovery codes are left.
func (a *Accounts) SecondStepOf(ctx context.Context, user uuid.UUID) (s SecondStep, err error) {
	err = a.db.AuthQuery(ctx, func(q *gen.Queries) (err error) {
		s, err = q.SecondStepOf(ctx, user)
		return err
	})
	return s, err
}

// sure runs something about the second step for somebody who has just confirmed, and who was not thrown out a moment ago.
func (a *Accounts) sure(ctx context.Context, s Session, then func(tx *db.Tx, now time.Time) error) error {
	if err := a.Confirmed(s); err != nil {
		return err
	}
	return a.db.Auth(ctx, func(tx *db.Tx) error {
		if _, err := tx.LockPerson(ctx, s.UserID); err != nil {
			return err
		}
		alive, err := tx.SessionAlive(ctx, s.ID)
		if err != nil {
			return err
		}
		if !alive {
			return ErrRefused
		}
		return then(tx, a.now())
	})
}

// BeginSecondStep gives a secret for an authenticator app. The one from a set-up that was not finished stops working.
func (a *Accounts) BeginSecondStep(ctx context.Context, s Session) (secret Secret, err error) {
	err = a.sure(ctx, s, func(tx *db.Tx, _ time.Time) error {
		p, err := tx.ProfileOf(ctx, s.UserID)
		if err != nil {
			return err
		}
		if !p.HasPassword {
			return Invalid{{"code", "no_password", "This account has no password, so nobody would be asked for the code. Your organisation looks after the second step"}}
		}
		secret, err = a.offer(ctx, tx, s.UserID, s.Email)
		return err
	})
	return secret, err
}

// ActivateSecondStep switches it on with a first code, which shows that the app has the right secret.
func (a *Accounts) ActivateSecondStep(ctx context.Context, c Client, s Session, code string) (codes []string, err error) {
	err = a.sure(ctx, s, func(tx *db.Tx, now time.Time) error {
		sealed, err := tx.OfferedTotp(ctx, s.UserID)
		if errors.Is(err, pgx.ErrNoRows) {
			return Invalid{{"code", "again", "This set-up cannot go on. Please begin it again"}}
		}
		if err != nil {
			return err
		}
		codes, err = a.firstCode(ctx, tx, c, now, s.UserID, s.ID, sealed, code)
		return err
	})
	return codes, err
}

// RemoveSecondStep switches it off. The recovery codes stop working too.
func (a *Accounts) RemoveSecondStep(ctx context.Context, c Client, s Session) error {
	return a.sure(ctx, s, func(tx *db.Tx, now time.Time) error {
		if err := removeSecondStep(ctx, tx, s.UserID); err != nil {
			return err
		}
		return record(ctx, tx, c, now, "second_step_off", &s.UserID, nil)
	})
}

// removeSecondStep leaves it to the caller to record who did it.
func removeSecondStep(ctx context.Context, tx *db.Tx, user uuid.UUID) error {
	n, err := tx.RemoveTotp(ctx, user)
	if err != nil {
		return err
	}
	if n == 0 {
		return access.ErrHidden
	}
	if err := tx.RemoveRecoveryCodes(ctx, user); err != nil {
		return err
	}
	return tx.Queue(ctx, mail.Job{Mail: mail.SecondStepOff, ID: user})
}

// NewRecoveryCodes takes the place of all older codes.
func (a *Accounts) NewRecoveryCodes(ctx context.Context, c Client, s Session) (codes []string, err error) {
	err = a.sure(ctx, s, func(tx *db.Tx, now time.Time) error {
		active, err := tx.TotpActive(ctx, s.UserID)
		if err != nil {
			return err
		}
		if !active {
			return access.ErrHidden
		}
		if codes, err = newRecoveryCodes(ctx, tx, s.UserID); err != nil {
			return err
		}
		return record(ctx, tx, c, now, "recovery_codes_new", &s.UserID, nil)
	})
	return codes, err
}

// ResetSecondStep switches it off for somebody who has lost the phone and the recovery codes, for whoever runs the server.
func (a *Accounts) ResetSecondStep(ctx context.Context, email string) error {
	return a.db.Auth(ctx, func(tx *db.Tx) error {
		user, err := tx.PersonOfAddress(ctx, normal(email))
		if errors.Is(err, pgx.ErrNoRows) {
			return errors.New("no account has this address; check how it is written")
		}
		if err != nil {
			return err
		}
		if err := tx.ClearThrottle(ctx, codesOfDay(user)); err != nil { // the counter before the person, as in EnterCode
			return err
		}
		if _, err := tx.LockPerson(ctx, user); err != nil {
			return err
		}
		err = removeSecondStep(ctx, tx, user)
		if errors.Is(err, access.ErrHidden) {
			return errors.New("this account has no second step")
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, commandLine, a.now(), "second_step_off", &user, nil)
	})
}

package identity

import (
	"context"
	"encoding/hex"
	"errors"
	netmail "net/mail"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/net/idna"

	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/mail"
)

// ErrTaken means that another account has the address. Only somebody who can read its mail gets to know this.
var ErrTaken = errors.New("another account has this address")

const (
	resetLength   = time.Hour
	addressLength = 24 * time.Hour
	forgotWindow  = time.Hour
	forgotAddress = 3
	forgotNetwork = 20
	changesWindow = time.Hour
	changesMost   = 5 // of the address, for a person
)

// link is one kind of mailed link: the purpose in auth.email_tokens and the key of its signature.
type link struct {
	purpose string
	key     crypto.Purpose
}

var (
	resetLink   = link{"reset_password", crypto.LinkReset}
	confirmLink = link{"change_email", crypto.LinkEmail}
	stopLink    = link{"stop_email_change", crypto.LinkEmailStop}
)

// linkEnded is the only answer to a link that does not work, whatever the reason.
func linkEnded() error {
	return Invalid{{"token", "ended", "This link does not work any more. Ask for a new one"}}
}

// ForgotPassword mails a link for a new password. Whether somebody has the address shows neither in the answer nor in
// the time: without an account, a job is queued too, and its mail turns out to be about nothing. Without a mail server
// it only counts, because a new link would reach nobody and would end the one that PasswordLink made.
func (a *Accounts) ForgotPassword(ctx context.Context, c Client, email string, mails bool) error {
	email = normal(email)
	now, id := a.now(), uuid.New()
	return a.db.Auth(ctx, func(tx *db.Tx) error {
		// This also makes a second request for the same address wait, so that only one link stays.
		if _, err := add(ctx, tx, "forgot:"+hex.EncodeToString(hash(email)), now, upTo(forgotAddress, forgotWindow, now)); err != nil {
			return err
		}
		if _, err := add(ctx, tx, "forgot-network:"+Network(c.IP), now, upTo(forgotNetwork, forgotWindow, now)); err != nil {
			return err
		}
		if !mails {
			return nil
		}
		_, err := tx.AddResetLink(ctx, gen.AddResetLinkParams{ID: id, Email: email, Now: now, ExpiresAt: now.Add(resetLength)})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		return tx.Queue(ctx, mail.Job{Mail: mail.ResetPassword, ID: id})
	})
}

// PasswordLink returns the secret part of a link for a new password, for whoever runs the server.
func (a *Accounts) PasswordLink(ctx context.Context, email string) (token string, err error) {
	now, id := a.now(), uuid.New()
	err = a.db.Auth(ctx, func(tx *db.Tx) error {
		user, err := tx.AddResetLink(ctx, gen.AddResetLinkParams{ID: id, Email: normal(email), Now: now, ExpiresAt: now.Add(resetLength)})
		if errors.Is(err, pgx.ErrNoRows) {
			return errors.New("no active account has this address")
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, commandLine, now, "password_link", &user, nil)
	})
	if err != nil {
		return "", err
	}
	return crypto.SignLink(a.secretKey, resetLink.key, id)
}

// ResetPassword sets a new password with a mailed link and ends all sessions. It does not sign in.
func (a *Accounts) ResetPassword(ctx context.Context, c Client, token, password string) error {
	id, err := a.open(resetLink, token)
	if err != nil {
		return err
	}
	now := a.now()
	var who gen.PersonOfLinkRow
	var shortest int32
	err = a.db.Auth(ctx, func(tx *db.Tx) (err error) {
		if who, err = personOf(ctx, tx, resetLink, id, now); err != nil {
			return err
		}
		shortest, err = tx.ShortestPassword(ctx)
		return err
	})
	if err != nil {
		return err
	}
	if err := checkPassword(password, int(shortest), who.Name, who.Email); err != nil {
		return err
	}
	stored, err := a.hashInTurn(ctx, password)
	if err != nil {
		return err
	}
	return a.db.Auth(ctx, func(tx *db.Tx) error {
		// The counters before the person, as at the sign-in. Otherwise the two could wait for each other.
		tries := triesOf(who.Email, c.IP)
		for _, key := range []string{tries.here, tries.account} {
			if err := tx.ClearThrottle(ctx, key); err != nil {
				return err
			}
		}
		if _, err := use(ctx, tx, resetLink, id, now); err != nil {
			return err
		}
		if err := tx.SetPassword(ctx, gen.SetPasswordParams{ID: who.ID, PasswordHash: stored, Now: now}); err != nil {
			return err
		}
		// Also a change of the address: whoever began it could otherwise take the account after this.
		if err := tx.EndLinks(ctx, gen.EndLinksParams{UserID: who.ID, Now: &now}); err != nil {
			return err
		}
		if _, err := tx.EndOtherSessions(ctx, gen.EndOtherSessionsParams{UserID: who.ID, Keep: uuid.Nil, Now: &now}); err != nil {
			return err
		}
		// A provider could have made the account before its person came. Whoever reads the mails of the address has it now.
		if err := tx.RemoveIdentities(ctx, who.ID); err != nil {
			return err
		}
		if err := record(ctx, tx, c, now, "password_reset", &who.ID, nil); err != nil {
			return err
		}
		// Whoever had the account until now could have made one.
		return endTokens(ctx, tx, c, now, who.ID, who.ID)
	})
}

// ChangeAddress mails a link to the new address that confirms it, and one to the old address that stops the change.
// It does not say if another account has the new address. Whoever reads its mail finds out with the link.
func (a *Accounts) ChangeAddress(ctx context.Context, c Client, s Session, email string) error {
	if err := a.Confirmed(s); err != nil {
		return err
	}
	email = normal(email)
	refuse := func(code, message string) error { return Invalid{{"email", code, message}} }
	if !isAddress(email) {
		return refuse("invalid", notAddress)
	}
	now, confirm, stop := a.now(), uuid.New(), uuid.New()
	return a.db.Auth(ctx, func(tx *db.Tx) error {
		present, err := tx.LockPerson(ctx, s.UserID)
		if err != nil {
			return err
		}
		// Somebody who was thrown out a moment ago must not take the account with them.
		alive, err := tx.SessionAlive(ctx, s.ID)
		if err != nil {
			return err
		}
		if !alive {
			return ErrRefused
		}
		if email == present {
			return refuse("unchanged", "This is your address already")
		}
		// Otherwise the mails to strangers could bring the mail server onto the lists of senders of spam.
		if _, err := add(ctx, tx, "address-change:"+s.UserID.String(), now, upTo(changesMost, changesWindow, now)); err != nil {
			return err
		}
		if err := tx.EndAddressChange(ctx, gen.EndAddressChangeParams{UserID: s.UserID, Now: &now}); err != nil {
			return err
		}
		if err := tx.AddAddressChange(ctx, gen.AddAddressChangeParams{ConfirmID: confirm, StopID: stop, UserID: s.UserID, NewEmail: &email, Now: now, ExpiresAt: now.Add(addressLength)}); err != nil {
			return err
		}
		for _, job := range []mail.Job{{Mail: mail.ConfirmAddress, ID: confirm}, {Mail: mail.AddressChanging, ID: stop}} {
			if err := tx.Queue(ctx, job); err != nil {
				return err
			}
		}
		return record(ctx, tx, c, now, "address_change_started", &s.UserID, nil)
	})
}

// ConfirmAddress makes the new address count. ErrTaken: another account got it first; the link stays as it was.
func (a *Accounts) ConfirmAddress(ctx context.Context, c Client, token string) error {
	return a.withLink(ctx, confirmLink, token, func(tx *db.Tx, now time.Time, who gen.PersonOfLinkRow) error {
		err := tx.ChangeAddress(ctx, gen.ChangeAddressParams{ID: who.ID, Email: *who.NewEmail, Now: now})
		if code, _ := db.Refused(err); code == "23505" { // not unique
			return ErrTaken
		}
		if err != nil {
			return err
		}
		// Also a link for a new password that went to the old address.
		if err := tx.EndLinks(ctx, gen.EndLinksParams{UserID: who.ID, Now: &now}); err != nil {
			return err
		}
		return record(ctx, tx, c, now, "address_changed", &who.ID, nil)
	})
}

// StopAddressChange ends the change with the link from the old address. A link for a new password goes on working,
// because the same mail advises to set one.
func (a *Accounts) StopAddressChange(ctx context.Context, c Client, token string) error {
	return a.withLink(ctx, stopLink, token, func(tx *db.Tx, now time.Time, who gen.PersonOfLinkRow) error {
		if err := tx.EndAddressChange(ctx, gen.EndAddressChangeParams{UserID: who.ID, Now: &now}); err != nil {
			return err
		}
		return record(ctx, tx, c, now, "address_change_stopped", &who.ID, nil)
	})
}

// withLink uses up a link and runs then. If that fails, the link still works.
func (a *Accounts) withLink(ctx context.Context, l link, token string, then func(*db.Tx, time.Time, gen.PersonOfLinkRow) error) error {
	id, err := a.open(l, token)
	if err != nil {
		return err
	}
	now := a.now()
	return a.db.Auth(ctx, func(tx *db.Tx) error {
		who, err := use(ctx, tx, l, id, now)
		if err != nil {
			return err
		}
		return then(tx, now, who)
	})
}

// open checks the signature, so that an invented link costs no query.
func (a *Accounts) open(l link, token string) (uuid.UUID, error) {
	id, err := crypto.OpenLink(a.secretKey, l.key, token)
	if errors.Is(err, crypto.ErrLink) {
		return id, linkEnded()
	}
	return id, err
}

func personOf(ctx context.Context, tx *db.Tx, l link, id uuid.UUID, now time.Time) (gen.PersonOfLinkRow, error) {
	who, err := tx.PersonOfLink(ctx, gen.PersonOfLinkParams{ID: id, Purpose: l.purpose, Now: now})
	if errors.Is(err, pgx.ErrNoRows) {
		return who, linkEnded()
	}
	return who, err
}

func use(ctx context.Context, tx *db.Tx, l link, id uuid.UUID, now time.Time) (gen.PersonOfLinkRow, error) {
	who, err := personOf(ctx, tx, l, id, now)
	if err != nil {
		return who, err
	}
	n, err := tx.UseLink(ctx, gen.UseLinkParams{ID: id, Now: &now})
	if err == nil && n == 0 {
		return who, linkEnded()
	}
	return who, err
}

const notAddress = "This is not a mail address; expected something like ann@example.com"

func isAddress(email string) bool {
	parsed, err := netmail.ParseAddress(email)
	return err == nil && !strings.HasSuffix(email, "@deleted.invalid") && // what app.forget_person gives to deleted accounts
		parsed.Address == email && len(email) <= longestAddress && isASCII(email[strings.LastIndex(email, "@")+1:])
}

func isASCII(text string) bool {
	return !strings.ContainsFunc(text, func(r rune) bool { return r > unicode.MaxASCII })
}

const longestAddress = 254

// normal is how addresses are stored. PostgreSQL refuses the character 0 in a text. The domain gets the form that
// browsers and mail servers use (münchen.example is xn--mnchen-3ya.example). One that cannot exist stays, for isAddress to refuse.
func normal(email string) string {
	email = strings.TrimSpace(strings.ReplaceAll(strings.ToLower(email), "\x00", ""))
	at := strings.LastIndex(email, "@")
	if at < 0 || len(email) > longestAddress { // is refused anyway, and a long domain would cost time
		return email
	}
	domain := email[at+1:]
	if isASCII(domain) { // idna refuses some that exist, and even some of its own answers
		return email
	}
	domain, err := idna.Lookup.ToASCII(domain)
	if err != nil {
		return email
	}
	return email[:at+1] + domain
}

// Address returns a mail address as it is stored, and whether it is one.
func Address(typed string) (email string, ok bool) {
	email = normal(typed)
	return email, isAddress(email)
}

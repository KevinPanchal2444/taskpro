package identity

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // the container has no list of time zones
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/mail"
)

var (
	// ErrWrongPassword does not say whether the account exists. The session, if there is one, goes on.
	ErrWrongPassword = errors.New("wrong address or password")
	// ErrUnconfirmed asks for the password again before something sensitive.
	ErrUnconfirmed = errors.New("the last confirmation is too old")
)

// Invalid names the fields that need another look.
type Invalid []struct{ Field, Code, Message string }

func (Invalid) Error() string { return "a field is not valid" }

// Refuse adds a field.
func (i *Invalid) Refuse(field, code, message string) {
	*i = append(*i, struct{ Field, Code, Message string }{field, code, message})
}

const (
	// SessionLength is how long a browser stays signed in at most.
	SessionLength = 30 * 24 * time.Hour
	unusedLength  = 7 * 24 * time.Hour
	confirmLength = 10 * time.Minute
	stepLength    = 10 * time.Minute // from the password to the code
	writeEvery    = 5 * time.Minute  // otherwise every request would be a write
)

var languages = []string{"en"}

// Accounts signs people in with a password and looks after their accounts and sessions.
type Accounts struct {
	// For single sign-on: the client that asks providers, and the address of this installation.
	Outside *http.Client
	URL     string

	db        *db.DB
	secretKey []byte
	queue     queue
	asking    chan struct{}    // one for each request that asks a provider
	nobody    string           // compared when there is no password, so that this takes as long
	now       func() time.Time // all moments in the database come from here; tests set it
}

// NewAccounts needs the secret key of the installation for the links in mails.
func NewAccounts(database *db.DB, secretKey []byte) *Accounts {
	return &Accounts{db: database, secretKey: secretKey, queue: newQueue(), asking: make(chan struct{}, 16), nobody: noPassword(), now: time.Now}
}

// Client is where a request comes from.
type Client struct {
	IP        netip.Addr // behind a proxy that is trusted, the forwarded one
	UserAgent string
	Token     string // of the session that the browser has; a new one takes its place
}

// Session is a signed-in browser, as the database knew it when the request began.
type Session = gen.SessionOfTokenRow

// Started is a session that has begun with a password.
type Started struct {
	Token string // for the cookie
	Needs string // what is missing before anybody is signed in: nothing, or NeedsCode, or NeedsSetUp
}

// What a session still needs after the password.
const (
	NeedsCode  = "code"   // of the authenticator app, or a recovery code
	NeedsSetUp = "set_up" // the installation demands a second step, and the person has none yet
)

// SignIn starts a session. The answer to a wrong password is ErrWrongPassword, the same and after the same time as for an
// address without an account.
func (a *Accounts) SignIn(ctx context.Context, c Client, email, password string) (s Started, err error) {
	err = a.check(ctx, c, email, password, "sign_in_failed", func(tx *db.Tx, now time.Time, who gen.PasswordOfRow) (err error) {
		s, err = start(ctx, tx, c, now, who.ID, *who.PasswordHash, "sign_in")
		return err
	})
	if err != nil {
		return Started{}, err
	}
	return s, nil
}

// start begins a session for somebody whose password was right, and records why under the name kind.
func start(ctx context.Context, tx *db.Tx, c Client, now time.Time, user uuid.UUID, passwordHash, kind string) (s Started, err error) {
	s.Token = newToken()
	agent := c.agent()
	// Before the question whether there is a second step. Otherwise somebody who signs in while it is being switched on
	// would wait and then go on with the old answer.
	if _, err := tx.LockPerson(ctx, user); err != nil {
		return Started{}, err
	}
	session, err := tx.StartSession(ctx, gen.StartSessionParams{
		TokenHash: hash(s.Token), Now: now, TokenExpiresAt: now.Add(unusedLength), StepExpiresAt: now.Add(stepLength), ExpiresAt: now.Add(SessionLength),
		Ip: c.ip(), UserAgent: agent, DeviceName: Device(agent), UserID: user, PasswordHash: passwordHash,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Started{}, ErrWrongPassword // it was changed at this moment
	}
	if err != nil {
		return Started{}, err
	}
	if c.Token != "" {
		if err := tx.EndSessionOfToken(ctx, gen.EndSessionOfTokenParams{TokenHash: hash(c.Token), Now: &now}); err != nil {
			return Started{}, err
		}
	}
	if session.NeedsTotp {
		s.Needs = NeedsSetUp
		if session.HasCode {
			s.Needs = NeedsCode
		}
		if kind == "sign_in" {
			kind = "password_right" // whoever reads this and was it not knows that somebody has the password
		}
	}
	return s, record(ctx, tx, c, now, kind, &user, &session.ID)
}

// Confirm asks for the password again and is valid for ten minutes. Wrong ones count like those at the sign-in. The
// session goes on with the token that this returns, and the old one stops at once.
func (a *Accounts) Confirm(ctx context.Context, c Client, s Session, password string) (token string, err error) {
	err = a.check(ctx, c, s.Email, password, "confirm_failed", func(tx *db.Tx, now time.Time, _ gen.PasswordOfRow) (err error) {
		token, err = renew(ctx, tx, c, now, s)
		return err
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

// renew gives a session a new token after its person has entered the password.
func renew(ctx context.Context, tx *db.Tx, c Client, now time.Time, s Session) (string, error) {
	token := newToken()
	n, err := tx.RenewSession(ctx, gen.RenewSessionParams{ID: s.ID, OldTokenHash: hash(c.Token), TokenHash: hash(token), Now: now})
	if err == nil && n == 0 {
		err = ErrRefused // it has ended, or another request has just renewed it
	}
	return token, err
}

// Confirmed returns ErrUnconfirmed if a sensitive action needs the password first.
func (a *Accounts) Confirmed(s Session) error {
	if a.now().Sub(s.ConfirmedAt) > confirmLength {
		return ErrUnconfirmed
	}
	return nil
}

// check compares a password and runs then if it is right.
func (a *Accounts) check(ctx context.Context, c Client, email, password, failure string, then func(*db.Tx, time.Time, gen.PasswordOfRow) error) error {
	leave, err := a.queue.enter(ctx)
	if err != nil {
		return err
	}
	defer leave()
	email = normal(email)
	now, tries := a.now(), triesOf(email, c.IP)
	var who gen.PasswordOfRow
	var inARow int32
	err = a.db.Auth(ctx, func(tx *db.Tx) (err error) {
		if inARow, err = tries.count(ctx, tx, now); err != nil {
			return err
		}
		who, err = tx.PasswordOf(ctx, email)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	})
	if err != nil {
		return err
	}
	exists := who.PasswordHash != nil
	stored := a.nobody
	if exists {
		stored = *who.PasswordHash
	}
	right, err := fits(password, stored)
	if err != nil {
		return err
	}
	if right && exists {
		return a.db.Auth(ctx, func(tx *db.Tx) error {
			forgive := tries.forgive
			if who.HasCode && failure == "sign_in_failed" {
				forgive = tries.takeBack // whoever has only the password could otherwise guess codes without end
			}
			if err := forgive(ctx, tx); err != nil {
				return err
			}
			return then(tx, now, who)
		})
	}
	var user *uuid.UUID
	if exists {
		user = &who.ID
	}
	if err := a.failed(ctx, c, now, tries, inARow, user, stored, failure); err != nil {
		return err
	}
	return ErrWrongPassword
}

// failed writes down a wrong password or code. After too many in a row the password, which is stored like this, stops working.
func (a *Accounts) failed(ctx context.Context, c Client, now time.Time, tries tries, inARow int32, user *uuid.UUID, stored, failure string) error {
	// Also for somebody who has hung up already. Otherwise a guesser could keep the tries out of the list.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return a.db.Auth(ctx, func(tx *db.Tx) error {
		if inARow >= wrongInARow {
			if err := tx.ClearThrottle(ctx, tries.account); err != nil {
				return err
			}
			if user != nil {
				// Not in the counters, because those are lost after a crash and cleaned away after a day.
				n, err := tx.StopPassword(ctx, gen.StopPasswordParams{ID: *user, PasswordHash: stored, Now: now})
				if err != nil {
					return err
				}
				if n == 1 {
					if err := record(ctx, tx, c, now, "password_stopped", user, nil); err != nil {
						return err
					}
					if err := tx.Queue(ctx, mail.Job{Mail: mail.PasswordStopped, ID: *user}); err != nil {
						return err
					}
				}
			}
		}
		return record(ctx, tx, c, now, failure, user, nil)
	})
}

// Session finds the session of a cookie. Every request calls it. ErrRefused means that nobody is signed in.
func (a *Accounts) Session(ctx context.Context, token string) (s Session, err error) {
	now := a.now()
	err = a.db.AuthQuery(ctx, func(q *gen.Queries) (err error) {
		if s, err = q.SessionOfToken(ctx, gen.SessionOfTokenParams{TokenHash: hash(token), Now: now}); err != nil {
			return err
		}
		if now.Sub(s.LastSeenAt) < writeEvery {
			return nil
		}
		return q.TouchSession(ctx, gen.TouchSessionParams{ID: s.ID, Now: now, TokenExpiresAt: now.Add(unusedLength)})
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrRefused
	}
	return s, err
}

// SignOut ends the session that is in use.
func (a *Accounts) SignOut(ctx context.Context, s Session) error {
	now := a.now()
	return a.db.AuthQuery(ctx, func(q *gen.Queries) error {
		_, err := q.EndSession(ctx, gen.EndSessionParams{ID: s.ID, UserID: s.UserID, Now: &now})
		return err
	})
}

// Sessions lists where the account is signed in, in browsers and apps.
func (a *Accounts) Sessions(ctx context.Context, s Session) (list []gen.SessionsOfRow, err error) {
	err = a.db.AuthQuery(ctx, func(q *gen.Queries) (err error) {
		list, err = q.SessionsOf(ctx, gen.SessionsOfParams{UserID: s.UserID, Current: s.ID, Now: a.now()})
		return err
	})
	return list, err
}

// EndSession ends one session of the same person. The answer for one of somebody else is access.ErrHidden.
func (a *Accounts) EndSession(ctx context.Context, c Client, s Session, id uuid.UUID) error {
	now := a.now()
	return a.db.Auth(ctx, func(tx *db.Tx) error {
		n, err := tx.EndSession(ctx, gen.EndSessionParams{ID: id, UserID: s.UserID, Now: &now})
		if err != nil {
			return err
		}
		if n == 0 {
			return access.ErrHidden
		}
		return record(ctx, tx, c, now, "session_ended", &s.UserID, &id)
	})
}

// EndOtherSessions ends all sessions of the person except the one in use.
func (a *Accounts) EndOtherSessions(ctx context.Context, c Client, s Session) error {
	now := a.now()
	return a.db.Auth(ctx, func(tx *db.Tx) error {
		// Otherwise a change of the password, which ends them too, could wait for this and this for it.
		if _, err := tx.LockPerson(ctx, s.UserID); err != nil {
			return err
		}
		n, err := tx.EndOtherSessions(ctx, gen.EndOtherSessionsParams{UserID: s.UserID, Keep: s.ID, Now: &now})
		if err != nil || n == 0 {
			return err
		}
		return record(ctx, tx, c, now, "sessions_ended", &s.UserID, nil)
	})
}

// ChangePassword sets a new password and ends all sessions except the one in use, and all links that were mailed before.
// It always asks for the present password. As after Confirm, the session goes on with the token that this returns.
func (a *Accounts) ChangePassword(ctx context.Context, c Client, s Session, present, password string) (token string, err error) {
	var shortest int32
	var name string
	err = a.db.Auth(ctx, func(tx *db.Tx) (err error) {
		if shortest, err = tx.ShortestPassword(ctx); err != nil {
			return err
		}
		p, err := tx.ProfileOf(ctx, s.UserID)
		name = p.Name
		return err
	})
	if err != nil {
		return "", err
	}
	if err := checkPassword(password, int(shortest), name, s.Email); err != nil {
		return "", err
	}
	stored, err := a.hashInTurn(ctx, password)
	if err != nil {
		return "", err
	}
	err = a.check(ctx, c, s.Email, present, "confirm_failed", func(tx *db.Tx, now time.Time, _ gen.PasswordOfRow) (err error) {
		// This comes first, because it makes other changes and new sessions of this person wait.
		if err := tx.SetPassword(ctx, gen.SetPasswordParams{ID: s.UserID, PasswordHash: stored, Now: now}); err != nil {
			return err
		}
		// Somebody who was thrown out by a change a moment ago must not change it back.
		if token, err = renew(ctx, tx, c, now, s); err != nil {
			return err
		}
		if err := tx.EndLinks(ctx, gen.EndLinksParams{UserID: s.UserID, Now: &now}); err != nil {
			return err
		}
		if _, err := tx.EndOtherSessions(ctx, gen.EndOtherSessionsParams{UserID: s.UserID, Keep: s.ID, Now: &now}); err != nil {
			return err
		}
		return record(ctx, tx, c, now, "password_changed", &s.UserID, nil)
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

func (a *Accounts) hashInTurn(ctx context.Context, password string) (string, error) {
	leave, err := a.queue.enter(ctx)
	if err != nil {
		return "", err
	}
	defer leave()
	return hashPassword(password), nil
}

// Profile is what somebody sees about their own account.
type Profile struct {
	gen.ProfileOfRow
	Workspaces []gen.WorkspacesOfRow
}

func (a *Accounts) Profile(ctx context.Context, user uuid.UUID) (p Profile, err error) {
	err = a.db.Auth(ctx, func(tx *db.Tx) (err error) {
		if p.ProfileOfRow, err = tx.ProfileOf(ctx, user); err != nil {
			return err
		}
		p.Workspaces, err = tx.WorkspacesOf(ctx, user)
		return err
	})
	return p, err
}

// SetAvatar notes under which key the picture of a person lies in the storage. An empty key: they have none any more. The
// nightly cleaning removes the one from before.
func (a *Accounts) SetAvatar(ctx context.Context, user uuid.UUID, key string, content []byte) error {
	set := gen.SetAvatarParams{ID: user, Now: a.now()}
	if key != "" {
		sum := sha256.Sum256(content)
		set.Key, set.Sha256 = &key, sum[:]
	}
	return a.db.AuthQuery(ctx, func(q *gen.Queries) error { return q.SetAvatar(ctx, set) })
}

const longestName = 100

// CheckName refuses a name of a person or a workspace that others could not read: with more than one line, with nothing
// to see, or with signs that turn the text around it. Spaces around it are taken away before.
func (i *Invalid) CheckName(field, name string, longest int) {
	n := utf8.RuneCountInString(name)
	forbidden := func(r rune) bool {
		// Without the marks U+061C, U+200E and U+200F, which come along when a Hebrew or Arabic name is copied.
		return unicode.In(r, unicode.Cc, unicode.Zl, unicode.Zp) || r >= '\u202a' && r <= '\u202e' || r >= '\u2066' && r <= '\u2069'
	}
	// Marks and joiners belong to a letter or an emoji. The last two are letters and a symbol by their class, but empty.
	visible := func(r rune) bool {
		return unicode.In(r, unicode.L, unicode.N, unicode.P, unicode.S) && !unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r) && r != '\u2800'
	}
	if n > longest || strings.ContainsFunc(name, forbidden) || !strings.ContainsFunc(name, visible) {
		i.Refuse(field, "invalid", fmt.Sprintf("This needs 1 to %d characters in one line, with something to see and no signs that change the direction of the text", longest))
	}
}

// ProfileChange leaves unchanged what is nil.
type ProfileChange struct{ Name, Language, TimeZone *string }

func (a *Accounts) ChangeProfile(ctx context.Context, user uuid.UUID, change ProfileChange) error {
	var faults Invalid
	if change.Name != nil {
		name := strings.TrimSpace(*change.Name)
		faults.CheckName("name", name, longestName)
		change.Name = &name
	}
	if change.Language != nil && !slices.Contains(languages, *change.Language) {
		faults.Refuse("locale", "unknown", "This language does not exist here")
	}
	if z := change.TimeZone; z != nil {
		// Go also knows "" and "Local", which mean something else on each computer.
		if _, err := time.LoadLocation(*z); err != nil || *z == "" || *z == "Local" {
			faults.Refuse("timezone", "unknown", "This time zone does not exist; expected a name like Europe/Berlin")
		}
	}
	if faults != nil {
		return faults
	}
	return a.db.AuthQuery(ctx, func(q *gen.Queries) error {
		return q.ChangeProfile(ctx, gen.ChangeProfileParams{ID: user, Name: change.Name, Locale: change.Language, Timezone: change.TimeZone, Now: a.now()})
	})
}

// SecurityEvents lists what happened to the account, the newest first. For the next page, before is the last id of the
// one before; for the first page it is uuid.Max.
func (a *Accounts) SecurityEvents(ctx context.Context, user, before uuid.UUID, limit int32) (list []gen.SecurityEventsOfRow, err error) {
	err = a.db.AuthQuery(ctx, func(q *gen.Queries) (err error) {
		list, err = EventsOf(ctx, q, user, before, limit)
		return err
	})
	return list, err
}

// EventsOf is SecurityEvents for a query that is under way.
func EventsOf(ctx context.Context, q *gen.Queries, user, before uuid.UUID, limit int32) ([]gen.SecurityEventsOfRow, error) {
	list, err := q.SecurityEventsOf(ctx, gen.SecurityEventsOfParams{UserID: user, Before: before, Most: limit})
	for i := range list {
		if list[i].ByOther { // where an administrator sits is not for the person
			list[i].Ip, list[i].UserAgent = nil, nil
		}
	}
	return list, err
}

func record(ctx context.Context, tx *db.Tx, c Client, now time.Time, kind string, user, session *uuid.UUID) error {
	agent := c.agent()
	return tx.AddSecurityEvent(ctx, gen.AddSecurityEventParams{Now: now, Kind: kind, UserID: user, Session: session, Ip: c.ip(), UserAgent: &agent})
}

func (c Client) ip() *netip.Addr {
	ip := c.IP.Unmap().WithZone("")
	return &ip
}

// agent is what the browser says about itself. It can be long and need not be text.
func (c Client) agent() string {
	return strings.ToValidUTF8(c.UserAgent[:min(len(c.UserAgent), 300)], "")
}

// Device makes a name like "Firefox on Windows" from what a browser says about itself.
func Device(userAgent string) string {
	// The order counts: most browsers also name those whose pages they understand.
	first := func(names ...string) string {
		for i := 0; i < len(names); i += 2 {
			if strings.Contains(userAgent, names[i]) {
				return names[i+1]
			}
		}
		return ""
	}
	browser := first("Edg", "Edge", "OPR/", "Opera", "SamsungBrowser/", "Samsung Internet", "Firefox/", "Firefox",
		"FxiOS/", "Firefox", "CriOS/", "Chrome", "Chrome/", "Chrome", "Safari/", "Safari")
	system := first("iPhone", "iPhone", "iPad", "iPad", "Android", "Android", "Windows", "Windows", "Macintosh", "Mac",
		"CrOS", "ChromeOS", "Linux", "Linux")
	if browser != "" && system != "" {
		return browser + " on " + system
	}
	return browser + system
}

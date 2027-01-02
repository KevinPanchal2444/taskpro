package identity

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/net/idna"
	"golang.org/x/oauth2"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/outbound"
)

const (
	longestProviderName = 60
	mostDomains         = 50
	clocksApart         = 2 * time.Minute
)

// everybodys are the entries of Entra ID that stand for all directories of the world: three names, and the number of the
// directory with all private accounts. Anybody could make a directory there, give an account the address of a colleague,
// and be let in.
var everybodys = []string{"common", "organizations", "consumers", "9188040d-6c67-4c5b-b112-36a304b66dad"}

// Provider is what an administrator sets. Issuer and ClientID stay as they are once it exists: with others, the same number
// of a person could mean somebody else.
type Provider struct {
	Name, Issuer, ClientID string
	ClientSecret           string // empty in a change: as it was
	Domains                []string
	Vouches                bool // only the administrator's organisation gives out addresses there
	CreatesAccounts        bool
	DefaultWorkspace       *uuid.UUID
	Enabled                bool
}

// providerPlace names the address too, so that the secret can never be sent to another one.
func providerPlace(p gen.AuthIdentityProvider) string {
	return "identity_providers.client_secret_sealed " + p.ID.String() + " " + p.Issuer
}

func (p *Provider) check() error {
	var faults Invalid
	p.Name = strings.TrimSpace(p.Name)
	faults.CheckName("name", p.Name, longestProviderName)
	domains := []string{}
	for _, typed := range p.Domains {
		d := normalDomain(strings.TrimPrefix(strings.TrimSpace(typed), "@"))
		if d == "" {
			continue
		}
		if !isAddress("x@"+d) || !strings.Contains(d, ".") {
			faults.Refuse("email_domains", "invalid", fmt.Sprintf("“%s” is not a domain; expected something like example.com", typed))
		}
		if !slices.Contains(domains, d) {
			domains = append(domains, d)
		}
	}
	if len(domains) > mostDomains {
		faults.Refuse("email_domains", "too_many", fmt.Sprintf("At most %d domains", mostDomains))
	}
	if p.CreatesAccounts && len(domains) == 0 {
		faults.Refuse("email_domains", "required", "Accounts are made only for addresses of these domains, so name at least one")
	}
	if p.Domains = domains; faults != nil {
		return faults
	}
	return nil
}

// checkConnection checks what cannot be changed later.
func (p *Provider) checkConnection() error {
	var faults Invalid
	// Many copy the whole address of the description.
	p.Issuer = strings.TrimSuffix(strings.TrimSpace(p.Issuer), "/.well-known/openid-configuration")
	u, err := url.Parse(p.Issuer)
	if _, wrong := outbound.ReadAddress(p.Issuer); err != nil || wrong != nil || u.Scheme != "https" {
		faults.Refuse("issuer", "invalid", "Expected an address with https, such as https://login.example.com")
	} else if first, _, _ := strings.Cut(strings.TrimPrefix(u.Path, "/"), "/"); slices.Contains(everybodys, strings.ToLower(first)) {
		faults.Refuse("issuer", "everybody", "With this address, people of every organisation in the world could sign in. Put the number of your own directory in the place of “"+first+"”")
	}
	if p.ClientID = strings.TrimSpace(p.ClientID); p.ClientID == "" {
		faults.Refuse("client_id", "required", "Copy it from the provider")
	}
	if p.ClientSecret = strings.TrimSpace(p.ClientSecret); p.ClientSecret == "" {
		faults.Refuse("client_secret", "required", "Copy it from the provider")
	}
	if faults != nil {
		return faults
	}
	return nil
}

func normalDomain(domain string) string {
	domain = strings.ToLower(domain)
	if isASCII(domain) {
		return domain
	}
	if ascii, err := idna.Lookup.ToASCII(domain); err == nil {
		return ascii
	}
	return domain
}

func (a *Accounts) provider(ctx context.Context, id uuid.UUID) (p gen.AuthIdentityProvider, err error) {
	err = a.db.AuthQuery(ctx, func(q *gen.Queries) (err error) { p, err = q.Provider(ctx, id); return err })
	if errors.Is(err, pgx.ErrNoRows) {
		err = access.ErrHidden
	}
	return p, err
}

// Providers lists them for the administrator, each with the number of the people who are connected.
func (a *Accounts) Providers(ctx context.Context) (list []gen.ProvidersRow, err error) {
	err = a.db.AuthQuery(ctx, func(q *gen.Queries) (err error) { list, err = q.Providers(ctx); return err })
	return list, err
}

// WorkspaceOfProvider is the one that new people of a provider join, or nil.
func (a *Accounts) WorkspaceOfProvider(ctx context.Context, id uuid.UUID) (*uuid.UUID, error) {
	p, err := a.provider(ctx, id)
	return p.DefaultWorkspaceID, err
}

// AddProvider returns the id of a new one.
func (a *Accounts) AddProvider(ctx context.Context, c Client, s Session, p Provider) (uuid.UUID, error) {
	if err := a.Confirmed(s); err != nil { // before anything is said about what was typed
		return uuid.Nil, err
	}
	if err := errors.Join(p.check(), p.checkConnection()); err != nil {
		return uuid.Nil, joined(err)
	}
	row := gen.AuthIdentityProvider{ID: uuid.New(), Issuer: p.Issuer}
	sealed, err := crypto.Seal(a.secretKey, providerPlace(row), p.ClientSecret)
	if err != nil {
		return uuid.Nil, err
	}
	return row.ID, a.administer(ctx, s, func(tx *db.Tx, now time.Time, _ InstanceSettings) error {
		if err := tx.AddProvider(ctx, gen.AddProviderParams{ID: row.ID, Name: p.Name, Issuer: p.Issuer, ClientID: p.ClientID, ClientSecretSealed: sealed, EmailDomains: p.Domains,
			VouchesForAddresses: p.Vouches, CreatesAccounts: p.CreatesAccounts, DefaultWorkspaceID: p.DefaultWorkspace, Enabled: p.Enabled, Now: now}); err != nil {
			return err
		}
		return record(ctx, tx, c, now, "provider_added", &s.UserID, nil)
	})
}

// joined makes one list of the faults of two checks.
func joined(err error) error {
	var all Invalid
	for _, one := range err.(interface{ Unwrap() []error }).Unwrap() {
		faults, _ := errors.AsType[Invalid](one)
		all = append(all, faults...)
	}
	return all
}

// ChangeProvider changes all but the address and the client id. change gets the present values, without the secret.
func (a *Accounts) ChangeProvider(ctx context.Context, c Client, s Session, id uuid.UUID, change func(*Provider) error) error {
	return a.administer(ctx, s, func(tx *db.Tx, now time.Time, is InstanceSettings) error {
		row, err := tx.ProviderToChange(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return access.ErrHidden
		}
		if err != nil {
			return err
		}
		p := Provider{Name: row.Name, Domains: row.EmailDomains, Vouches: row.VouchesForAddresses, CreatesAccounts: row.CreatesAccounts, DefaultWorkspace: row.DefaultWorkspaceID, Enabled: row.Enabled}
		if err := change(&p); err != nil {
			return err
		}
		if err := p.check(); err != nil {
			return err
		}
		if secret := strings.TrimSpace(p.ClientSecret); secret != "" {
			if row.ClientSecretSealed, err = crypto.Seal(a.secretKey, providerPlace(row), secret); err != nil {
				return err
			}
		}
		n, err := tx.ChangeProvider(ctx, gen.ChangeProviderParams{ID: id, Name: p.Name, ClientSecretSealed: row.ClientSecretSealed, EmailDomains: p.Domains,
			VouchesForAddresses: p.Vouches, CreatesAccounts: p.CreatesAccounts, DefaultWorkspaceID: p.DefaultWorkspace, Enabled: p.Enabled, Now: now})
		if err == nil && n == 0 {
			err = access.ErrHidden
		}
		if err != nil {
			return err
		}
		if row.Enabled && !p.Enabled {
			if err := keepsOne(ctx, tx, is); err != nil {
				return err
			}
		}
		return record(ctx, tx, c, now, "provider_changed", &s.UserID, nil)
	})
}

// keepsOne refuses to go on without a provider that is switched on, as long as passwords are switched off.
func keepsOne(ctx context.Context, tx *db.Tx, is InstanceSettings) error {
	if is.PasswordSignIn {
		return nil
	}
	if exists, err := tx.AnyProvider(ctx); err != nil || exists {
		return err
	}
	return Invalid{{"enabled", "last_provider", "Passwords are switched off, so this provider is the only way in for most people. Let people sign in with a password first"}}
}

// RemoveProvider also disconnects everybody from it. Whoever has no password then needs "Forgot password".
func (a *Accounts) RemoveProvider(ctx context.Context, c Client, s Session, id uuid.UUID) error {
	return a.administer(ctx, s, func(tx *db.Tx, now time.Time, is InstanceSettings) error {
		row, err := tx.ProviderToChange(ctx, id)
		if err != nil {
			return db.Found(err)
		}
		if _, err := tx.RemoveProvider(ctx, id); err != nil {
			return err
		}
		if row.Enabled {
			if err := keepsOne(ctx, tx, is); err != nil {
				return err
			}
		}
		return record(ctx, tx, c, now, "provider_removed", &s.UserID, nil)
	})
}

// Tried is one thing that a test of a provider looked at. An empty Problem means that it is in order.
type Tried struct{ What, Problem, Detail string }

// TryProvider asks a provider for everything that can be known without a person who signs in. It stops at the first thing
// without which the others cannot be tried.
func (a *Accounts) TryProvider(ctx context.Context, id uuid.UUID) ([]Tried, error) {
	p, err := a.provider(ctx, id)
	if err != nil {
		return nil, err
	}
	ctx, done, err := a.outside(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	var theirs time.Time
	client := ctx.Value(oauth2.HTTPClient).(*http.Client)
	client.Transport = watched{client.Transport, &theirs}
	c, err := a.connect(ctx, p)
	if err != nil {
		problem, detail := why(err)
		return []Tried{{"address", problem, detail}}, nil
	}
	tried := []Tried{{What: "address"}, {What: "keys"}, {What: "times"}, {What: "secret"}}
	tried[1].Problem, tried[1].Detail = tryKeys(ctx, c)
	if apart := a.now().Sub(theirs).Abs(); !theirs.IsZero() && apart > clocksApart {
		tried[2].Problem, tried[2].Detail = "apart", apart.Round(time.Second).String()
	}
	tried[3].Problem, tried[3].Detail = trySecret(ctx, c)
	return tried, nil
}

// watched notes the time that a server writes into its answer.
type watched struct {
	http.RoundTripper
	at *time.Time
}

func (w watched) RoundTrip(r *http.Request) (*http.Response, error) {
	a, err := w.RoundTripper.RoundTrip(r)
	if err == nil {
		if at, err := http.ParseTime(a.Header.Get("Date")); err == nil {
			*w.at = at
		}
	}
	return a, err
}

func tryKeys(ctx context.Context, c connection) (problem, detail string) {
	var says struct {
		Keys string `json:"jwks_uri"`
	}
	if err := c.Claims(&says); err != nil {
		return why(err)
	}
	r, err := http.NewRequestWithContext(ctx, "GET", says.Keys, nil)
	if err != nil {
		return why(err)
	}
	answer, err := ctx.Value(oauth2.HTTPClient).(*http.Client).Do(r) // #nosec G704 -- the client refuses internal addresses
	if err != nil {
		return why(err)
	}
	defer func() { _ = answer.Body.Close() }()
	var set struct {
		Keys []struct {
			Kind string `json:"kty"`
			Use  string `json:"use"`
		} `json:"keys"`
	}
	if answer.StatusCode != http.StatusOK || json.NewDecoder(answer.Body).Decode(&set) != nil {
		return "no_keys", ""
	}
	for _, key := range set.Keys {
		if key.Use != "enc" && slices.Contains([]string{"RSA", "EC", "OKP"}, key.Kind) {
			return "", ""
		}
	}
	return "no_keys", ""
}

// trySecret sends a code that cannot exist. A provider that knows the secret complains about the code.
func trySecret(ctx context.Context, c connection) (problem, detail string) {
	_, err := c.Exchange(ctx, "a-code-that-does-not-exist", oauth2.VerifierOption(oauth2.GenerateVerifier()))
	said, ok := errors.AsType[*oauth2.RetrieveError](err)
	switch {
	case err == nil:
		return "strange", ""
	case !ok:
		return why(err)
	case said.ErrorCode == "invalid_grant":
		return "", ""
	case said.ErrorCode == "invalid_client" || said.ErrorCode == "unauthorized_client" || said.Response.StatusCode == http.StatusUnauthorized:
		return "wrong_secret", ""
	}
	return "unknown", tokenFault(said.ErrorCode)
}

// why turns what went wrong while asking a provider into a word for which the web app has a sentence, and a detail that
// names nobody.
func why(err error) (problem, detail string) {
	other, _ := errors.AsType[*oidc.IssuerMismatchError](err)
	_, old := errors.AsType[*oidc.TokenExpiredError](err)
	_, certificate := errors.AsType[*tls.CertificateVerificationError](err)
	_, network := errors.AsType[*url.Error](err)
	switch {
	case errors.Is(err, outbound.ErrBlocked):
		return "blocked", ""
	case other != nil:
		return "other_name", other.Discovered
	case old:
		return "expired", ""
	case certificate:
		return "certificate", ""
	case errors.Is(err, context.DeadlineExceeded):
		return "slow", ""
	case errors.Is(err, crypto.ErrSealed):
		return "sealed", ""
	case network:
		return "no_answer", ""
	}
	return "no_description", ""
}

// reason is why as a text for the log.
func reason(err error) string {
	problem, detail := why(err)
	return strings.TrimSpace(problem + " " + detail)
}

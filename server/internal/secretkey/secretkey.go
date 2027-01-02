// Package secretkey gives an installation another secret key.
package secretkey

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
	"github.com/KevinPanchal2444/taskpro/server/internal/imports"
	"github.com/KevinPanchal2444/taskpro/server/internal/webhooks"
)

// kind is one sort of stored secrets.
type kind struct {
	name string
	all  func(context.Context, *gen.Queries) ([]sealed, error)
	save func(context.Context, *gen.Queries, fresh) error
}

type sealed struct {
	id    uuid.UUID
	place string
	value []byte // nil: there is none
}

// fresh are the secrets of one kind, sealed with the new key.
type fresh struct {
	Ids    []uuid.UUID
	Sealed [][]byte
}

var kinds = []kind{
	{"providers for single sign-on", func(ctx context.Context, q *gen.Queries) (all []sealed, err error) {
		rows, err := q.SealedProviders(ctx)
		for _, r := range rows {
			all = append(all, sealed{r.ID, identity.ProviderPlace(gen.AuthIdentityProvider{ID: r.ID, Issuer: r.Issuer}), r.ClientSecretSealed})
		}
		return all, err
	}, func(ctx context.Context, q *gen.Queries, f fresh) error {
		return q.SealProviders(ctx, gen.SealProvidersParams(f))
	}},
	{"second steps", func(ctx context.Context, q *gen.Queries) (all []sealed, err error) {
		rows, err := q.SealedSecondSteps(ctx)
		for _, r := range rows {
			all = append(all, sealed{r.UserID, identity.SecondStepPlace(r.UserID), r.SecretSealed})
		}
		return all, err
	}, func(ctx context.Context, q *gen.Queries, f fresh) error {
		return q.SealSecondSteps(ctx, gen.SealSecondStepsParams(f))
	}},
	{"webhooks", func(ctx context.Context, q *gen.Queries) (all []sealed, err error) {
		rows, err := q.SealedWebhooks(ctx)
		for _, r := range rows {
			all = append(all, sealed{r.ID, webhooks.SecretPlace(r.ID), r.SecretSealed})
		}
		return all, err
	}, func(ctx context.Context, q *gen.Queries, f fresh) error {
		return q.SealWebhooks(ctx, gen.SealWebhooksParams(f))
	}},
	{"earlier secrets of webhooks", func(ctx context.Context, q *gen.Queries) (all []sealed, err error) {
		rows, err := q.SealedWebhooks(ctx)
		for _, r := range rows {
			all = append(all, sealed{r.ID, webhooks.SecretPlace(r.ID), r.OldSecretSealed})
		}
		return all, err
	}, func(ctx context.Context, q *gen.Queries, f fresh) error {
		return q.SealOldOfWebhooks(ctx, gen.SealOldOfWebhooksParams(f))
	}},
	{"imports from Jira", func(ctx context.Context, q *gen.Queries) (all []sealed, err error) {
		rows, err := q.SealedImports(ctx)
		for _, r := range rows {
			all = append(all, sealed{r.ID, imports.SecretPlace(r.ID, r.Address), r.CredentialsSealed})
		}
		return all, err
	}, func(ctx context.Context, q *gen.Queries, f fresh) error {
		return q.SealImports(ctx, gen.SealImportsParams(f))
	}},
}

// Opens counts the stored secrets that the key opens.
func Opens(ctx context.Context, owner *db.Owner, key []byte) (opened, all int, err error) {
	err = owner.Inside(ctx, owner.Name(), func(q *gen.Queries) error {
		for _, k := range kinds {
			rows, err := k.all(ctx, q)
			if err != nil {
				return err
			}
			for _, s := range rows {
				if s.value == nil {
					continue
				}
				all++
				if _, err := crypto.Unseal(key, s.place, s.value); err == nil {
					opened++
				} else if !errors.Is(err, crypto.ErrSealed) {
					return err
				}
			}
		}
		return nil
	})
	return opened, all, err
}

// Change gives the installation the secret key in the place of old. Everything changes or nothing. It can be repeated: if
// an earlier try has got through, it only says so.
func Change(ctx context.Context, owner *db.Owner, old, key []byte, out io.Writer) error {
	if bytes.Equal(old, key) {
		return errors.New("the new secret key is the same as the one in TASKPRO_SECRET_KEY, so nothing was changed")
	}
	const first = "docker compose run --rm migrate"
	newest, err := db.Newest(db.Migrations())
	if err != nil {
		return err
	}
	if version, err := owner.Version(ctx); err != nil {
		return err
	} else if version != newest {
		return errors.New("the database does not fit this version of Taskpro, so nothing was changed. Bring it up to date first: " + first)
	}
	// The passwords alone do not tell it: after a restore they are those of before, and the secrets are older.
	replaced, err := owner.KeyRetired(ctx, old)
	if err != nil {
		return err
	}
	try := old
	if replaced != nil {
		try = key
	}
	fits, err := owner.KeyFits(ctx, try)
	switch {
	case err != nil:
		return err
	case replaced != nil && fits:
		_, err := fmt.Fprint(out, "The installation has this secret key already.\n"+next)
		return err
	case replaced != nil:
		return errors.New("the key in TASKPRO_SECRET_KEY was replaced before by another one, so nothing was changed. Put that one into taskpro.env")
	case !fits:
		return errors.New("the database does not belong to the key in TASKPRO_SECRET_KEY, so nothing was changed. Put the key into taskpro.env with which the server ran last. If you have just restored a backup, put in the key from the time of that backup, and run this first: " + first)
	}
	said := "The secret key was changed.\n"
	if err := owner.ChangeKey(ctx, old, key, func(q *gen.Queries) error {
		for _, k := range kinds {
			all, err := k.all(ctx, q)
			if err != nil {
				return err
			}
			var anew fresh
			lost := 0
			for _, s := range all {
				if s.value == nil {
					continue
				}
				secret, err := crypto.Unseal(old, s.place, s.value)
				if errors.Is(err, crypto.ErrSealed) {
					// After a restore the server may have run with the new key already. Everything else is of no use to anybody.
					if _, err := crypto.Unseal(key, s.place, s.value); err != nil {
						lost++
					}
					continue
				}
				if err != nil {
					return err
				}
				value, err := crypto.Seal(key, s.place, secret)
				if err != nil {
					return err
				}
				anew.Ids, anew.Sealed = append(anew.Ids, s.id), append(anew.Sealed, value)
			}
			if err := k.save(ctx, q, anew); err != nil {
				return err
			}
			if len(anew.Ids) > 0 {
				said += fmt.Sprintf("  %s: %d stored with the new key\n", k.name, len(anew.Ids))
			}
			if lost > 0 {
				said += fmt.Sprintf("  %s: %d could not be opened with the old key either, so they did not work before\n", k.name, lost)
			}
		}
		return nil
	}); err != nil {
		return err
	}
	_, err = fmt.Fprint(out, said+next)
	return err
}

const next = `Before you start anything:
1. Put the new key behind TASKPRO_SECRET_KEY= in taskpro.env, and into the second place where you keep it.
2. docker compose up -d
Links from before do not work any more, in mails or handed over: for a new password, for another address, invitations, and the address of the first set-up. Make those again.
Keep the old key as long as you have backups from before, because their stored secrets open only with it.
`

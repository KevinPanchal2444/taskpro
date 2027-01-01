package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/url"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
	"github.com/KevinPanchal2444/taskpro/server/internal/mail"
)

// setupAddress is where the first account is made. It is empty once that has happened.
func setupAddress(ctx context.Context, settings Settings, accounts *identity.Accounts) (string, error) {
	token, err := accounts.SetupToken(ctx)
	if err != nil || token == "" {
		return "", err
	}
	return settings.URL + "/setup#" + token, nil
}

// logSetup shows the address at each start. It is the only secret in the log, and worth nothing after the set-up.
func logSetup(ctx context.Context, settings Settings, database *db.DB, log *slog.Logger) error {
	address, err := setupAddress(ctx, settings, identity.NewAccounts(database, []byte(settings.SecretKey.Reveal())))
	if err != nil {
		return fmt.Errorf("cannot tell whether the set-up is still open: %w", err)
	}
	if address != "" {
		log.Info("open this address to create the first account", "address", address)
	}
	return nil
}

// atMachine is for the commands of whoever runs the server.
func atMachine(ctx context.Context, env []string, do func(Settings, *identity.Accounts) error) error {
	settings, _, err := Load(env)
	if err != nil {
		return err
	}
	database, err := openDatabase(ctx, settings, slog.New(slog.DiscardHandler))
	if err != nil {
		return err
	}
	defer database.Close()
	return do(settings, identity.NewAccounts(database, []byte(settings.SecretKey.Reveal())))
}

// SetupLink shows the address for the first set-up again.
func SetupLink(ctx context.Context, env []string, out io.Writer) error {
	return atMachine(ctx, env, func(settings Settings, accounts *identity.Accounts) error {
		address, err := setupAddress(ctx, settings, accounts)
		if err != nil {
			return err
		}
		if address == "" {
			return fmt.Errorf("the set-up is complete, so there is no address for it any more. Sign in at %s", settings.URL)
		}
		if err := accounts.RecordSetupLink(ctx); err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, address)
		return err
	})
}

// PasswordLink shows a link for a new password, for when mail does not work.
func PasswordLink(ctx context.Context, env []string, address string, out io.Writer) error {
	return atMachine(ctx, env, func(settings Settings, accounts *identity.Accounts) error {
		installation, err := url.Parse(settings.URL)
		if err != nil {
			return err
		}
		token, err := accounts.PasswordLink(ctx, address)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "This link sets a new password for %s, once and within an hour:\n%s\n", address, mail.Link(installation, mail.ResetPassword, token))
		return err
	})
}

// MakeAdmin makes somebody instance administrator, if the only one has left.
func MakeAdmin(ctx context.Context, env []string, address string, out io.Writer) error {
	return atMachine(ctx, env, func(_ Settings, accounts *identity.Accounts) error {
		if err := accounts.MakeAdmin(ctx, address); err != nil {
			return err
		}
		_, err := fmt.Fprintf(out, "%s is now an instance administrator.\n", address)
		return err
	})
}

// ResetSecondStep switches off the second step of somebody who has lost the phone and the recovery codes.
func ResetSecondStep(ctx context.Context, env []string, address string, out io.Writer) error {
	return atMachine(ctx, env, func(_ Settings, accounts *identity.Accounts) error {
		if err := accounts.ResetSecondStep(ctx, address); err != nil {
			return err
		}
		_, err := fmt.Fprintf(out, "%s signs in with the password alone now.\n", address)
		return err
	})
}

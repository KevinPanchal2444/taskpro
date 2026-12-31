package imports

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
	"github.com/KevinPanchal2444/taskpro/server/internal/outbound"
	"github.com/KevinPanchal2444/taskpro/server/internal/storage"
	"github.com/KevinPanchal2444/taskpro/server/internal/workspaces"
)

// ErrRunning is for a change of an import that is at work.
var ErrRunning = errors.New("the import is running")

// lock keeps an import still for a change. It answers the state.
func lock(ctx context.Context, tx *db.Tx, id uuid.UUID) (string, error) {
	is, err := tx.LockImport(ctx, id)
	if err != nil {
		return "", db.Found(err)
	}
	if is.State == "running" {
		return is.State, ErrRunning
	}
	return is.State, nil
}

// SetContent gives an import its file, or a newer one. The settings stay as far as they fit.
func (s *Service) SetContent(ctx context.Context, tx *db.Tx, id uuid.UUID, key, name string) error {
	if _, err := lock(ctx, tx, id); err != nil {
		return err
	}
	i, err := tx.ShowImport(ctx, id)
	if err != nil {
		return db.Found(err)
	}
	if i.Source == "jira" {
		return identity.Invalid{{Field: "source", Code: "invalid", Message: "Jira is asked at its address and sends no file"}}
	}
	if err := tx.SetImportContent(ctx, gen.SetImportContentParams{ID: id, Key: &key, Name: &name}); err != nil {
		return err
	}
	var o Options
	var m Mapping
	if err := errors.Join(json.Unmarshal(i.Options, &o), json.Unmarshal(i.Mapping, &m)); err != nil {
		return err
	}
	if i.ContentKey == nil { // nothing was chosen yet
		o.Format = Format{}
	}
	return s.Configure(ctx, tx, id, o, m)
}

// secretPlace names the address too, so that the token can never be opened for another one.
func secretPlace(id uuid.UUID, address string) string {
	return "imports.credentials_sealed " + id.String() + " " + address
}

// SetToken keeps the token for Jira, sealed. Nobody can read it again but the import.
func (s *Service) SetToken(ctx context.Context, tx *db.Tx, id uuid.UUID, token string) error {
	if token = strings.TrimSpace(token); token == "" || strings.ContainsFunc(token, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return identity.Invalid{{Field: "token", Code: "invalid", Message: "Copy the token as Jira shows it"}}
	}
	i, err := tx.ShowImport(ctx, id)
	if err != nil {
		return db.Found(err)
	}
	var o Options
	if err := json.Unmarshal(i.Options, &o); err != nil {
		return err
	}
	sealed, err := crypto.Seal(s.SecretKey, secretPlace(id, o.Address), token)
	if err != nil {
		return err
	}
	return tx.SetImportSecret(ctx, gen.SetImportSecretParams{ID: id, Sealed: sealed})
}

// Configure takes what somebody has chosen, completes it, and says what the source contains.
func (s *Service) Configure(ctx context.Context, tx *db.Tx, id uuid.UUID, o Options, m Mapping) error {
	if _, err := lock(ctx, tx, id); err != nil {
		return err
	}
	i, err := tx.ShowImport(ctx, id)
	if err != nil {
		return db.Found(err)
	}
	h, err := around(ctx, tx)
	if err != nil {
		return err
	}
	statuses, err := statusesOf(ctx, tx, m)
	if err != nil {
		return err
	}
	// Only this server says which project an import has made. Otherwise somebody could choose the numbers in any project.
	var before Mapping
	if err := json.Unmarshal(i.Mapping, &before); err != nil {
		return err
	}
	for n := range m.Projects {
		p := &m.Projects[n]
		p.Made = p.ID != nil && slices.ContainsFunc(before.Projects, func(b IntoProject) bool { return b.Made && b.ID != nil && *b.ID == *p.ID })
	}
	var found Found
	switch i.Source {
	case "jira":
		var was Options
		if err := errors.Join(json.Unmarshal(i.Options, &was), json.Unmarshal(i.Found, &found)); err != nil {
			return err
		}
		if o.Address, err = outbound.ReadAddress(o.Address); err != nil {
			return identity.Invalid{{Field: "address", Code: "invalid", Message: "Give the address of Jira as in the browser, such as https://jira.example.com"}}
		}
		if o.Address != was.Address { // the token belongs to the old one, and nobody else may get it
			if err := tx.SetImportSecret(ctx, gen.SetImportSecretParams{ID: id}); err != nil {
				return err
			}
			found, o.Chosen, o.Fields, m = Found{}, nil, nil, Mapping{}
		}
		o = Options{Address: o.Address, Chosen: o.Chosen, Fields: o.Fields}
		if err := fitJira(&o, &m, before, h, statuses); err != nil {
			return err
		}
	case "csv":
		content, err := s.content(ctx, i.ContentKey)
		if err != nil {
			return err
		}
		c, all, err := openCSV(content, o, m, h, statuses[""])
		if err != nil {
			return identity.Invalid{{Field: "content", Code: err.Error(), Message: "This file cannot be read as a table with at most 50,000 lines and 200 columns"}}
		}
		o, m = c.settings()
		found = all
	case "taskpro":
		e, all, err := s.openExport(ctx, id, i.ContentKey, o, m, h, statuses, func(key string) (bool, error) { return tx.KeyTaken(ctx, key) })
		if failure, ok := errors.AsType[Failure](err); ok {
			return identity.Invalid{{Field: "content", Code: string(failure), Message: exportFaults[failure]}}
		}
		if err != nil {
			return err
		}
		o, m = e.settings()
		found = all
	default:
		return identity.Invalid{{Field: "source", Code: "invalid", Message: "This source is not known"}}
	}
	return s.store(ctx, tx, id, o, m, found)
}

var exportFaults = map[Failure]string{
	"content_missing": "Send the file first",
	noExport:          "This is no export of this product. Send the ZIP file as it was downloaded",
	exportTooLarge:    "At most 20 GB, 100,000 files and 200,000 tasks come over at once, or a part of it is too large. Export some projects one by one",
	exportIsNewer:     "A newer version has written this export. Update the server first",
}

// fitJira completes what somebody has chosen, as far as that needs no question to Jira.
func fitJira(o *Options, m *Mapping, before Mapping, h here, statuses map[string][]gen.StatusesOfRow) error {
	for _, key := range o.Chosen {
		if !projectKey.MatchString(key) {
			return identity.Invalid{{Field: "projects", Code: "invalid", Message: "Jira has no project with such a key"}}
		}
	}
	m.Projects = slices.DeleteFunc(m.Projects, func(p IntoProject) bool { // only what was looked at is known
		return !slices.Contains(o.Chosen, p.From) || !slices.ContainsFunc(before.Projects, func(b IntoProject) bool { return b.From == p.From })
	})
	m.Statuses = slices.DeleteFunc(m.Statuses, func(s IntoStatus) bool {
		return !slices.ContainsFunc(m.Projects, func(p IntoProject) bool { return p.From == s.Project })
	})
	for _, p := range m.Projects {
		var names []string
		for _, s := range before.Statuses {
			if s.Project == p.From {
				names = append(names, s.From)
			}
		}
		m.intoStatus(p, names, statuses[p.From])
	}
	var people []foundPerson
	for _, p := range before.People {
		people = append(people, foundPerson{from: p.From, name: p.Name})
	}
	m.intoPeople(people, h)
	return nil
}

func (s *Service) store(ctx context.Context, tx *db.Tx, id uuid.UUID, o Options, m Mapping, found Found) error {
	var texts [3][]byte
	for n, part := range []any{o, m, found} {
		text, err := json.Marshal(part)
		if err != nil {
			return err
		}
		texts[n] = text
	}
	return tx.ConfigureImport(ctx, gen.ConfigureImportParams{ID: id, Options: texts[0], Mapping: texts[1], Found: texts[2], State: "draft"})
}

// statusesOf reads the statuses of the projects that are there already, by the name of the project in the source.
func statusesOf(ctx context.Context, tx *db.Tx, m Mapping) (map[string][]gen.StatusesOfRow, error) {
	all := map[string][]gen.StatusesOfRow{}
	for _, p := range m.Projects {
		if p.ID == nil {
			continue
		}
		statuses, err := tx.StatusesOf(ctx, *p.ID)
		if err != nil {
			return nil, err
		}
		if len(statuses) == 0 { // the person cannot see it
			return nil, identity.Invalid{{Field: "mapping.projects", Code: "unknown", Message: "This project does not exist, or you cannot see it"}}
		}
		all[p.From] = statuses
	}
	return all, nil
}

func (s *Service) content(ctx context.Context, key *string) ([]byte, error) {
	if key == nil {
		return nil, identity.Invalid{{Field: "content", Code: "required", Message: "Send the file first"}}
	}
	in, err := s.Files.Get(ctx, *key)
	if errors.Is(err, storage.ErrMissing) {
		return nil, Failure("content_missing")
	}
	if err != nil {
		return nil, err
	}
	defer in.Close()
	return io.ReadAll(io.LimitReader(in, LargestTable))
}

// Begin queues a run. A trial run writes no task. The other one needs a trial run that ended well before, with the same
// settings; after that it can be repeated, and goes on where it was stopped.
func Begin(ctx context.Context, tx *db.Tx, by workspaces.Actor, id uuid.UUID, trial bool) error {
	state, err := lock(ctx, tx, id)
	if err != nil {
		return err
	}
	i, err := tx.ShowImport(ctx, id)
	if err != nil {
		return db.Found(err)
	}
	if !trial && state != "ready" && (i.IsTrial || state == "draft") {
		return identity.Invalid{{Field: "state", Code: "not_checked", Message: "Check first what the import would do"}}
	}
	if i.Source == "jira" && !i.HasSecret {
		return identity.Invalid{{Field: "token", Code: "required", Message: "Give a token for Jira. It is forgotten whenever an import has ended"}}
	}
	number, err := tx.BeginImport(ctx, gen.BeginImportParams{ID: id, IsTrial: trial})
	if err != nil {
		return err
	}
	if err := tx.Queue(ctx, Run{Import: id, Number: number}); err != nil || trial {
		return err
	}
	return feed.Add(ctx, tx, by.Origin, feed.ImportStarted{Import: id, Source: i.Source})
}

// Cancel stops an import after the tasks that it is writing at this moment. They stay.
func Cancel(ctx context.Context, tx *db.Tx, by workspaces.Actor, id uuid.UUID) error {
	i, err := tx.ShowImport(ctx, id)
	if err != nil {
		return db.Found(err)
	}
	if n, err := tx.CancelImport(ctx, id); err != nil {
		return err
	} else if n == 0 {
		return feed.ErrUnchanged
	}
	if err := tx.ForgetImportSecret(ctx, id); err != nil {
		return err
	}
	var result Result
	if err := json.Unmarshal(i.Result, &result); err != nil {
		return err
	}
	return feed.Add(ctx, tx, by.Origin, feed.ImportFinished{Import: id, State: "cancelled", Created: result.Created, Changed: result.Changed, LeftOut: result.LeftOut})
}

const mostStalls = 5

// Resume queues the runs that have been silent for five minutes, because the server was killed.
// One that never gets further is given up, because it may be what brings the server down.
func (s *Service) Resume(ctx context.Context) error {
	var hopeless []Run
	if err := s.DB.Work(ctx, func(tx *db.Tx) error {
		stalled, err := tx.StalledImports(ctx)
		if err != nil {
			return err
		}
		for _, i := range stalled {
			job := Run{Import: i.ID, Number: i.Run}
			if i.Stalls > mostStalls {
				hopeless = append(hopeless, job)
			} else if err := tx.Queue(ctx, job); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	for _, job := range hopeless {
		if err := s.Fail(ctx, job, "stopped_often"); err != nil && !errors.Is(err, ErrOver) {
			return err
		}
	}
	return nil
}

func (r *run) open(ctx context.Context, i gen.ImportToRunRow, h here) (source, error) {
	var statuses map[string][]gen.StatusesOfRow
	err := r.DB.Read(ctx, r.who, func(tx *db.Tx) (err error) {
		if err = tx.May(ctx, access.ImportsRun, uuid.Nil); err == nil {
			statuses, err = statusesOf(ctx, tx, r.mapping)
		}
		return err
	})
	if isInvalid(err) {
		return nil, Failure("project_gone")
	}
	if err != nil {
		return nil, refused(err)
	}
	switch i.Source {
	case "jira":
		if i.CredentialsSealed == nil {
			return nil, Failure("jira_token")
		}
		token, err := crypto.Unseal(r.SecretKey, secretPlace(r.id, r.options.Address), i.CredentialsSealed)
		if err != nil { // the server has another key now
			return nil, Failure("jira_token")
		}
		j := &jira{asker: newAsker(r.Outside, r.options.Address, token, r.Wait), isTrial: r.trial, options: r.options, mapping: r.mapping, here: h}
		return j, json.Unmarshal(i.Found, &j.found)
	case "csv":
		content, err := r.content(ctx, i.ContentKey)
		if isInvalid(err) {
			return nil, Failure("content_missing")
		}
		if err != nil {
			return nil, err
		}
		c, _, err := openCSV(content, r.options, r.mapping, h, statuses[""])
		if err != nil {
			return nil, Failure(err.Error())
		}
		return c, nil
	case "taskpro":
		e, _, err := r.openExport(ctx, r.id, i.ContentKey, r.options, r.mapping, h, statuses, func(string) (bool, error) { return false, nil })
		return e, err
	}
	return nil, Failure("internal")
}

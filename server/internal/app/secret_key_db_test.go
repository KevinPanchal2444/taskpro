package app

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	nethttp "net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pquerna/otp/totp"
	standard "github.com/standard-webhooks/standard-webhooks/libraries/go"

	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity/providertest"
	"github.com/KevinPanchal2444/taskpro/server/internal/imports"
	"github.com/KevinPanchal2444/taskpro/server/internal/webhooks"
)

// The whole way of an installation: what is stored sealed works before the change and after it, and whatever goes wrong
// in between changes nothing.
func TestRotateKey(t *testing.T) {
	env, owner, admin := emptyDatabase(t, "app_secret_key")
	dbtest.Tools(t)
	defer func(backups, files string) { backupFolder, filesFolder = backups, files }(backupFolder, filesFolder)
	backupFolder, filesFolder = t.TempDir(), t.TempDir()
	if err := RotateKey(t.Context(), append(env, owner), strings.NewReader(base64.StdEncoding.EncodeToString([]byte("another secret key of 32 bytes!!"))), io.Discard); err == nil || !strings.Contains(err.Error(), "docker compose run --rm migrate") {
		t.Errorf("a database that is not up to date: %v", err)
	}
	if err := Migrate(t.Context(), append(env, owner), io.Discard); err != nil {
		t.Fatal(err)
	}
	// A connection of its own each time, because nobody else may be there while the key changes.
	ask := func(sql string) (answer string) {
		t.Helper()
		conn, err := pgx.Connect(t.Context(), admin)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close(t.Context())
		if err := conn.QueryRow(t.Context(), sql).Scan(&answer); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return answer
	}
	env = append(env, "TASKPRO_ALLOW_PRIVATE_NETS=127.0.0.0/8")
	provider := providertest.New(t)
	trust(t, provider)
	type message struct {
		header nethttp.Header
		body   []byte
	}
	messages, tokens := make(chan message, 10), make(chan string, 10)
	receiver := httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		if r.URL.Path != "/hook" { // the pretended Jira
			tokens <- r.Header.Get("Authorization")
			w.WriteHeader(nethttp.StatusUnauthorized)
			return
		}
		body, _ := io.ReadAll(r.Body)
		messages <- message{r.Header, body}
	}))
	t.Cleanup(receiver.Close)

	var address, cookie string
	send := func(method, path, body string, status int) string {
		t.Helper()
		r, err := nethttp.NewRequestWithContext(t.Context(), method, "http://"+address+"/api/v1"+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Host = "tasks.example.com"
		r.Header.Set("Content-Type", "application/json")
		if cookie != "" {
			r.Header.Set("Cookie", "__Host-taskpro="+cookie)
		}
		a, err := nethttp.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer a.Body.Close()
		text, _ := io.ReadAll(a.Body)
		if a.StatusCode != status {
			t.Fatalf("%s %s: %d %s", method, path, a.StatusCode, text)
		}
		for _, c := range a.Cookies() {
			cookie = c.Value
		}
		return string(text)
	}
	field := func(text, name string) string {
		t.Helper()
		found := regexp.MustCompile(`"` + name + `":"([^"]+)"`).FindStringSubmatch(text)
		if found == nil {
			t.Fatalf("no %s in %s", name, text)
		}
		return found[1]
	}
	link := func(env []string, make func(io.Writer) error) string {
		t.Helper()
		var said strings.Builder
		if err := make(&said); err != nil {
			t.Fatal(err)
		}
		_, token, _ := strings.Cut(strings.TrimSpace(said.String()), "#")
		return token
	}

	started, stop := serveUntil(t, env)
	address = started()
	const password = "seven quiet harbours"
	setup := link(env, func(out io.Writer) error { return SetupLink(t.Context(), env, out) })
	send("POST", "/setup", fmt.Sprintf(`{"token":%q,"name":"Ann","email":"ann@example.com","password":%q,"workspace":{"name":"Example","slug":"example"}}`, setup, password), 204)
	send("POST", "/auth/sign-in", fmt.Sprintf(`{"email":"ann@example.com","password":%q}`, password), 200)
	secret := field(send("POST", "/me/totp", "", 200), "secret")
	code := func(later time.Duration) string {
		code, err := totp.GenerateCode(secret, time.Now().Add(later))
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf(`{"code":%q}`, code)
	}
	send("POST", "/me/totp/activate", code(-30*time.Second), 200)
	theProvider := "/admin/providers/" + field(send("POST", "/admin/providers", fmt.Sprintf(`{"name":"P","issuer":%q,"client_id":%q,"client_secret":%q,"email_domains":["example.com"],"creates_accounts":false,"enabled":true}`,
		provider.URL, providertest.ClientID, providertest.Secret), 200), "id")
	in := "/workspaces/" + ask("select id::text from workspaces")
	hook := send("POST", in+"/webhooks", fmt.Sprintf(`{"url":%q,"event_kinds":["task.created"]}`, receiver.URL+"/hook"), 200)
	theHook := in + "/webhooks/" + field(hook, "id")
	secrets := []string{field(hook, "secret"), field(send("POST", theHook+"/secret", "", 200), "secret")} // the first one is good for another day
	importID := field(send("POST", in+"/imports", `{"source":"jira"}`, 200), "id")
	theImport := in + "/imports/" + importID
	send("PATCH", theImport, fmt.Sprintf(`{"options":{"address":%q},"mapping":{},"token":"MARKED-token"}`, receiver.URL+"/jira"), 200)

	works := func(when string) {
		t.Helper()
		if text := send("POST", theProvider+"/test", "", 200); strings.Count(text, `"problem":""`) != 4 {
			t.Errorf("%s, the provider: %s", when, text)
		}
		send("POST", theHook+"/test", "", 204)
		select {
		case m := <-messages:
			for n, secret := range secrets {
				if w, err := standard.NewWebhook(secret); err != nil || w.Verify(m.body, m.header) != nil {
					t.Errorf("%s, the signature with secret %d of the webhook is wrong: %v", when, n, err)
				}
			}
		case <-time.After(20 * time.Second):
			t.Errorf("%s no message of the webhook arrives", when)
		}
		send("POST", theImport+"/check", "", 204)
		select {
		case token := <-tokens:
			if token != "Bearer MARKED-token" {
				t.Errorf("%s Jira gets %q", when, token)
			}
		case <-time.After(20 * time.Second):
			t.Errorf("%s the import does not ask Jira", when)
		}
		for end := time.Now().Add(10 * time.Second); ask("select state from imports where id = '"+importID+"'") == "running" && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		}
		for len(tokens) > 0 {
			<-tokens
		}
	}
	works("before")
	token := field(send("POST", "/me/tokens", fmt.Sprintf(`{"workspace_id":%q,"name":"x","scope":"read","days":30}`, strings.TrimPrefix(in, "/workspaces/")), 200), "token")
	reset := link(env, func(out io.Writer) error { return PasswordLink(t.Context(), env, "ann@example.com", out) })

	fresh := base64.StdEncoding.EncodeToString([]byte("another secret key of 32 bytes!!"))
	changed := func(env []string, key string) (string, error) {
		var said strings.Builder
		err := RotateKey(t.Context(), append(env, owner), strings.NewReader(key+"\r\n"), &said)
		for _, secret := range []string{fresh, env[1]} {
			if text := said.String() + fmt.Sprint(err); strings.Contains(text, strings.TrimPrefix(secret, "TASKPRO_SECRET_KEY=")) {
				t.Errorf("it shows a key: %s", text)
			}
		}
		return said.String(), err
	}
	refused := func(what string, env []string, key, want string) {
		t.Helper()
		if said, err := changed(env, key); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v %s", what, err, said)
		}
	}
	refused("a server is running", env, fresh, "docker compose stop server backup")
	stop()
	refused("the same key", env, key, "the same")
	refused("no key", env, "", "is not a secret key")
	refused("half a key", env, fresh[:20], "is not a secret key")
	withKey := func(key string) []string {
		other := append([]string{}, env...)
		other[1] = "TASKPRO_SECRET_KEY=" + key
		return other
	}
	refused("the settings have a key of somewhere else", withKey(strings.Repeat("A", 43)+"="), fresh, "does not belong to the key")

	// A second one of everything, so that no secret lands in the row of another.
	seal := func(key, place, secret string) string {
		t.Helper()
		raw, err := base64.StdEncoding.DecodeString(key)
		if err != nil {
			t.Fatal(err)
		}
		value, err := crypto.Seal(raw, place, secret)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf(`\x%x`, value)
	}
	type stored struct{ table, name, id, column, place string }
	var second []stored
	copied := func(table, id, place string, more map[string]string, columns ...string) {
		t.Helper()
		other := map[string]string{"id": id}
		for name, value := range more {
			other[name] = value
		}
		for _, column := range columns {
			other[column] = seal(key, place, "the second "+column)
			second = append(second, stored{table, "id", id, column, place})
		}
		text, err := json.Marshal(other)
		if err != nil {
			t.Fatal(err)
		}
		names := ask("select string_agg(quote_ident(attname), ', ') from pg_attribute where attrelid = '" + table + "'::regclass and attnum > 0 and not attisdropped and attgenerated = ''")
		ask("insert into " + table + " (" + names + ") select " + names + " from (select (jsonb_populate_record(r, '" + string(text) + "')).* from " + table + " r) x returning ''")
	}
	p, h, i := uuid.New(), uuid.New(), uuid.New()
	copied("auth.identity_providers", p.String(), identity.ProviderPlace(gen.AuthIdentityProvider{ID: p, Issuer: "https://second.example.com"}), map[string]string{"issuer": "https://second.example.com"}, "client_secret_sealed")
	copied("webhooks", h.String(), webhooks.SecretPlace(h), nil, "secret_sealed", "old_secret_sealed")
	copied("imports", i.String(), imports.SecretPlace(i, receiver.URL+"/jira"), nil, "credentials_sealed")
	person := func(name string, sealed func(place string) string) uuid.UUID {
		t.Helper()
		id := uuid.New()
		ask(fmt.Sprintf("with u as (insert into auth.users (id, name, email) values ('%s', '%s', '%[2]s@example.com') returning id) insert into auth.totp (user_id, secret_sealed, activated_at) select id, '%[3]s', now() from u returning ''", id, name, sealed(identity.SecondStepPlace(id))))
		return id
	}
	cid := person("cid", func(place string) string { return seal(key, place, "the second secret_sealed") })
	second = append(second, stored{"auth.totp", "user_id", cid.String(), "secret_sealed", identity.SecondStepPlace(cid)})
	// Bob is from before a restore with another key, and did not work before either. Eve came while the server ran with the new key.
	person("bob", func(string) string { return `\x6f66206e6f20757365` })
	eves := ""
	eve := person("eve", func(place string) string { eves = seal(fresh, place, "the second secret_sealed"); return eves })
	second = append(second, stored{"auth.totp", "user_id", eve.String(), "secret_sealed", identity.SecondStepPlace(eve)})
	const sealed = `select string_agg(format('select %L as place, encode(%I, ''hex'') as value from %I.%I where %I is not null', table_name || '.' || column_name, column_name, table_schema, table_name, column_name), ' union all ' order by table_name, column_name)
		from information_schema.columns where column_name like '%\_sealed'`
	everything := ask(sealed)
	before := ask("select string_agg(place || ' ' || value, E'\\n' order by place, value) from (" + everything + ") x")
	columns := ask(`select string_agg(table_name || '.' || column_name, ',' order by table_name, column_name) from information_schema.columns where column_name like '%\_sealed'`)
	if filled := ask("select string_agg(distinct place, ',' order by place) from (" + everything + ") x"); filled != columns {
		t.Fatalf("the test has something in %s, and sealed are %s. Whatever is new also belongs into the package secretkey", filled, columns)
	}

	// The command dies while it writes to each of the tables.
	ddl := func(sql string) {
		t.Helper()
		conn, err := pgx.Connect(t.Context(), admin)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close(t.Context())
		if _, err := conn.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	unchanged := func(when string) {
		t.Helper()
		if now := ask("select string_agg(place || ' ' || value, E'\\n' order by place, value) from (" + everything + ") x"); now != before || ask("select count(*)::text from auth.retired_keys") != "0" {
			t.Errorf("%s something has changed", when)
		}
		if err := atMachine(t.Context(), env, func(Settings, *identity.Accounts) error { return nil }); err != nil {
			t.Errorf("%s the old passwords do not work: %v", when, err)
		}
	}
	for _, table := range []string{"auth.identity_providers", "auth.totp", "public.webhooks", "public.imports", "auth.retired_keys", "auth.security_events"} {
		ddl("create function public.die() returns trigger language plpgsql as 'begin perform pg_terminate_backend(pg_backend_pid()); perform pg_sleep(5); return null; end'; create trigger die after insert or update on " + table + " for each statement execute function public.die()")
		if said, err := changed(env, fresh); err == nil || strings.Contains(said, "was changed") {
			t.Errorf("%s: it did not die: %s", table, said)
		}
		ddl("drop trigger die on " + table + "; drop function public.die()")
		unchanged("after dying at " + table)
	}
	// A server comes while the key changes. It would go on with the old one. The change waits for it, and it for the change.
	ddl(`create function public.wait() returns trigger language plpgsql as $$ begin
		for n in 1 .. 600 loop
			perform pg_stat_clear_snapshot();
			exit when exists (select from pg_stat_activity where datname = current_database() and application_name = 'guest');
			perform pg_sleep(0.05);
		end loop;
		perform pg_stat_clear_snapshot();
		return null;
	end $$;
	create trigger wait after insert on auth.retired_keys for each statement execute function public.wait()`)
	guest, over := make(chan error, 1), make(chan struct{})
	go func() {
		guest <- func() error {
			elsewhere, err := pgx.ParseConfig(admin)
			if err != nil {
				return err
			}
			elsewhere.Database = "postgres"
			look, err := pgx.ConnectConfig(t.Context(), elsewhere)
			if err != nil {
				return err
			}
			defer look.Close(context.WithoutCancel(t.Context()))
			for waits := false; !waits; time.Sleep(20 * time.Millisecond) {
				select {
				case <-over:
					return errors.New("the change ended before somebody could come")
				default:
				}
				if err := look.QueryRow(t.Context(), "select exists (select from pg_stat_activity where datname = 'app_secret_key' and wait_event = 'PgSleep')").Scan(&waits); err != nil {
					return err
				}
			}
			config, err := pgx.ParseConfig(admin)
			if err != nil {
				return err
			}
			config.RuntimeParams["application_name"] = "guest"
			conn, err := pgx.ConnectConfig(t.Context(), config)
			if err != nil {
				return err
			}
			<-over
			return conn.Close(t.Context())
		}()
	}()
	refused("somebody comes in the middle", env, fresh, "the database is in use")
	close(over)
	if err := <-guest; err != nil {
		t.Error(err)
	}
	ddl("drop trigger wait on auth.retired_keys; drop function public.wait()")
	unchanged("after somebody came")
	if err := Backup(t.Context(), append(env, owner), "", io.Discard); err != nil {
		t.Fatal(err)
	}
	said, err := changed(env, fresh)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"The secret key was changed", "providers for single sign-on: 2 stored", "second steps: 2 stored", "second steps: 1 could not be opened", "  webhooks: 2 stored", "earlier secrets of webhooks: 2 stored", "imports from Jira: 2 stored", "in mails or handed over", "TASKPRO_SECRET_KEY= in taskpro.env"} {
		if !strings.Contains(said, want) {
			t.Errorf("it does not say %q: %s", want, said)
		}
	}
	for _, line := range strings.Split(ask("select string_agg(place || ' ' || value, E'\\n' order by place, value) from ("+everything+") x"), "\n") {
		if strings.Contains(before, line) && !strings.HasSuffix(line, fmt.Sprintf("%x", "of no use")) && !strings.HasSuffix(line, eves[2:]) {
			t.Errorf("still sealed with the old key: %s", line)
		}
	}
	raw, err := base64.StdEncoding.DecodeString(fresh)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range second {
		value, err := hex.DecodeString(ask(fmt.Sprintf("select encode(%s, 'hex') from %s where %s = '%s'", s.column, s.table, s.name, s.id)))
		if err != nil {
			t.Fatal(err)
		}
		if secret, err := crypto.Unseal(raw, s.place, value); err != nil || secret != "the second "+s.column {
			t.Errorf("the second one of %s.%s: %q %v", s.table, s.column, secret, err)
		}
	}
	if got := ask("select count(*) || ' ' || max(user_agent) from auth.security_events where kind = 'secret_key_changed'"); got != "1 command line" {
		t.Errorf("the security log: %s", got)
	}

	// Nobody has put the new key into taskpro.env yet, and a newer version comes as well.
	version := ask("select max(version_id)::text from goose_db_version")
	if err := migrate(t.Context(), append(env, owner), io.Discard, with(t, map[string]string{"9999_more.sql": "create table more (id int);"})); err == nil || !strings.Contains(err.Error(), "was replaced on "+time.Now().Format(time.DateOnly)) {
		t.Errorf("migrate with the old key: %v", err)
	}
	if now := ask("select max(version_id)::text from goose_db_version"); now != version {
		t.Errorf("migrate says that nothing was changed, but the database went from version %s to %s", version, now)
	}
	if said, err := changed(env, fresh); err != nil || !strings.Contains(said, "has this secret key already") {
		t.Errorf("once more: %v %s", err, said)
	}
	refused("once more with a third key", env, base64.StdEncoding.EncodeToString([]byte("a third secret key with 32 bytes")), "was replaced before by another one")
	old := env
	env = withKey(fresh)
	refused("back to the old key", env, key, "used before")
	if err := Migrate(t.Context(), append(env, owner), io.Discard); err != nil {
		t.Fatal(err)
	}
	started, stop = serveUntil(t, env)
	address = started()
	if err := Serve(t.Context(), old, io.Discard, "127.0.0.1:0", Open); err == nil || !strings.Contains(err.Error(), "not prepared for this secret key") {
		t.Errorf("a server with the old key: %v", err)
	}
	if text := send("GET", "/me", "", 200); !strings.Contains(text, "ann@example.com") { // still signed in
		t.Error(text)
	}
	works("after")
	r, err := nethttp.NewRequestWithContext(t.Context(), "GET", "http://"+address+"/api/v1"+in+"/projects", nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Host = "tasks.example.com"
	r.Header.Set("Authorization", "Bearer "+token)
	if a, err := nethttp.DefaultClient.Do(r); err != nil || a.StatusCode != 200 {
		t.Errorf("the API token: %v %v", a, err)
	} else {
		_ = a.Body.Close()
	}
	if text := send("POST", "/auth/password/reset", fmt.Sprintf(`{"token":%q,"password":"another quiet harbour"}`, reset), 422); !strings.Contains(text, "token") {
		t.Errorf("a link from before: %s", text)
	}
	stop()

	// Backups come back. Only the one from before the change needs the old key.
	folders, err := filepath.Glob(filepath.Join(backupFolder, "20*"))
	if err != nil || len(folders) != 1 {
		t.Fatal(folders, err)
	}
	ddl("delete from auth.users where name = 'bob'")
	if err := Backup(t.Context(), append(env, owner), "", io.Discard); err != nil {
		t.Fatal(err)
	}
	both, err := filepath.Glob(filepath.Join(backupFolder, "20*"))
	if err != nil || len(both) != 2 {
		t.Fatal(both, err)
	}
	restore := func(folder string, env []string, opens string) { // "": all
		t.Helper()
		time.Sleep(time.Until(time.Now().Truncate(time.Second).Add(time.Second))) // the database of before is named after the second
		var said strings.Builder
		if err := Restore(t.Context(), append(env, owner), filepath.Base(folder), true, strings.NewReader(""), &said); err != nil {
			t.Fatal(err)
		}
		_, got, _ := strings.Cut(said.String(), "opens only ")
		if got, _, _ = strings.Cut(got, " stored"); got != opens {
			t.Errorf("it opens %q, want %q: %s", got, opens, said.String())
		}
	}
	restore(both[1], env, "")
	restore(both[0], env, "1 of the 12") // Eve's
	restore(both[0], env, "1 of the 12") // the database of now knows nothing of a change any more
	restore(both[0], old, "10 of the 12")
	// Its secrets need the old key, and the roles still have the passwords of the new one.
	refused("right after the restore", old, fresh, "docker compose run --rm migrate")
	if err := Migrate(t.Context(), append(old, owner), io.Discard); err != nil {
		t.Errorf("the restored database with the old key: %v", err)
	}
	if said, err := changed(old, fresh); err != nil || !strings.Contains(said, "second steps: 2 stored") {
		t.Errorf("the change after the restore: %v %s", err, said)
	}
	restore(both[1], env, "") // it is older than the last change, but not than its key
	if err := Migrate(t.Context(), append(env, owner), io.Discard); err != nil {
		t.Fatal(err)
	}
	address, cookie = serve(t, env)(), ""
	send("POST", "/auth/sign-in", fmt.Sprintf(`{"email":"ann@example.com","password":%q}`, password), 200)
	send("POST", "/auth/totp", code(0), 200)
	var me struct{ Email string }
	if err := json.Unmarshal([]byte(send("GET", "/me", "", 200)), &me); err != nil || me.Email != "ann@example.com" {
		t.Errorf("%+v %v", me, err)
	}
}

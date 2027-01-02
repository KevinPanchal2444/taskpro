package app

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	nethttp "net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/pquerna/otp/totp"
	standard "github.com/standard-webhooks/standard-webhooks/libraries/go"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity/providertest"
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
	theImport := in + "/imports/" + field(send("POST", in+"/imports", `{"source":"jira"}`, 200), "id")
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
		for end := time.Now().Add(10 * time.Second); ask("select state from imports") == "running" && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		}
		for len(tokens) > 0 {
			<-tokens
		}
	}
	works("before")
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

	// Somebody from before a restore with another key. It did not work before either.
	ask("with u as (insert into auth.users (name, email) values ('Bob', 'bob@example.com') returning id) insert into auth.totp (user_id, secret_sealed, activated_at) select id, 'of no use', now() from u returning ''")
	const sealed = `select string_agg(format('select %L as place, encode(%I, ''hex'') as value from %I.%I where %I is not null', table_name || '.' || column_name, column_name, table_schema, table_name, column_name), ' union all ' order by table_name, column_name)
		from information_schema.columns where column_name like '%\_sealed'`
	everything := ask(sealed)
	before := ask("select string_agg(place || ' ' || value, E'\\n' order by place, value) from (" + everything + ") x")
	columns := ask(`select string_agg(table_name || '.' || column_name, ',' order by table_name, column_name) from information_schema.columns where column_name like '%\_sealed'`)
	if filled := ask("select string_agg(distinct place, ',' order by place) from (" + everything + ") x"); filled != columns {
		t.Fatalf("the test has something in %s, and sealed are %s. Whatever is new also belongs into the package secretkey", filled, columns)
	}

	// The command dies at each of its steps.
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
	}
	for _, table := range []string{"auth.identity_providers", "auth.totp", "public.webhooks", "public.imports", "auth.retired_keys", "auth.security_events"} {
		ddl("create function public.die() returns trigger language plpgsql as 'begin perform pg_terminate_backend(pg_backend_pid()); perform pg_sleep(5); return null; end'; create trigger die after insert or update on " + table + " for each statement execute function public.die()")
		if said, err := changed(env, fresh); err == nil || strings.Contains(said, "was changed") {
			t.Errorf("%s: it did not die: %s", table, said)
		}
		ddl("drop trigger die on " + table + "; drop function public.die()")
		unchanged("after dying at " + table)
	}
	// A server comes while the key changes. It would go on with the old one.
	ddl("create function public.wait() returns trigger language plpgsql as 'begin perform pg_sleep(1.5); return null; end'; create trigger wait after insert on auth.retired_keys for each statement execute function public.wait()")
	guest := make(chan error, 1)
	go func() {
		time.Sleep(700 * time.Millisecond)
		conn, err := pgx.Connect(t.Context(), admin)
		if err == nil {
			time.Sleep(2 * time.Second)
			err = conn.Close(t.Context())
		}
		guest <- err
	}()
	refused("somebody comes in the middle", env, fresh, "the database is in use")
	if err := <-guest; err != nil {
		t.Error(err)
	}
	ddl("drop trigger wait on auth.retired_keys; drop function public.wait()")
	unchanged("after somebody came")
	if err := Migrate(t.Context(), append(env, owner), io.Discard); err != nil {
		t.Errorf("after the interruptions: %v", err)
	}

	if err := Backup(t.Context(), append(env, owner), "", io.Discard); err != nil {
		t.Fatal(err)
	}
	said, err := changed(env, fresh)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"The secret key was changed", "providers for single sign-on: 1 stored", "second steps: 1 stored", "second steps: 1 could not be opened", "webhooks: 1 stored", "earlier secrets of webhooks: 1 stored", "imports from Jira: 1 stored", "TASKPRO_SECRET_KEY= in taskpro.env"} {
		if !strings.Contains(said, want) {
			t.Errorf("it does not say %q: %s", want, said)
		}
	}
	for _, line := range strings.Split(ask("select string_agg(place || ' ' || value, E'\\n' order by place, value) from ("+everything+") x"), "\n") {
		if strings.Contains(before, line) && !strings.HasSuffix(line, fmt.Sprintf("%x", "of no use")) {
			t.Errorf("still sealed with the old key: %s", line)
		}
	}
	if got := ask("select count(*) || ' ' || max(user_agent) from auth.security_events where kind = 'secret_key_changed'"); got != "1 command line" {
		t.Errorf("the security log: %s", got)
	}

	// Nobody has put the new key into taskpro.env yet.
	if err := Migrate(t.Context(), append(env, owner), io.Discard); err == nil || !strings.Contains(err.Error(), "was replaced on "+time.Now().Format(time.DateOnly)) {
		t.Errorf("migrate with the old key: %v", err)
	}
	if said, err := changed(env, fresh); err != nil || !strings.Contains(said, "has this secret key already") {
		t.Errorf("once more: %v %s", err, said)
	}
	refused("once more with a third key", env, base64.StdEncoding.EncodeToString([]byte("a third secret key with 32 bytes")), "was replaced before by another one")
	old := env
	// A backup from before comes back. Its secrets need the old key, and the roles still have the passwords of the new one.
	if err := Restore(t.Context(), append(old, owner), "latest", true, strings.NewReader(""), io.Discard); err != nil {
		t.Fatal(err)
	}
	refused("right after the restore", old, fresh, "docker compose run --rm migrate")
	if err := Migrate(t.Context(), append(old, owner), io.Discard); err != nil {
		t.Errorf("the restored database with the old key: %v", err)
	}
	if said, err := changed(old, fresh); err != nil || !strings.Contains(said, "second steps: 1 stored") {
		t.Errorf("the change after the restore: %v %s", err, said)
	}
	cookie = ""
	env = withKey(fresh)
	refused("back to the old key", env, key, "used before")
	if err := Migrate(t.Context(), append(env, owner), io.Discard); err != nil {
		t.Fatal(err)
	}
	address = serve(t, env)()
	if err := Serve(t.Context(), old, io.Discard, "127.0.0.1:0", Open); err == nil || !strings.Contains(err.Error(), "not prepared for this secret key") {
		t.Errorf("a server with the old key: %v", err)
	}
	send("POST", "/auth/sign-in", fmt.Sprintf(`{"email":"ann@example.com","password":%q}`, password), 200)
	send("POST", "/auth/totp", code(0), 200)
	works("after")
	var me struct{ Email string }
	if err := json.Unmarshal([]byte(send("GET", "/me", "", 200)), &me); err != nil || me.Email != "ann@example.com" {
		t.Errorf("%+v %v", me, err)
	}
	if text := send("POST", "/auth/password/reset", fmt.Sprintf(`{"token":%q,"password":"another quiet harbour"}`, reset), 422); !strings.Contains(text, "token") {
		t.Errorf("a link from before: %s", text)
	}
}

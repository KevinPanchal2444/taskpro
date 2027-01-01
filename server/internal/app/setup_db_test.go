package app

import (
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

func TestAddressOfTheSetUp(t *testing.T) {
	env, owner, admin := emptyDatabase(t, "app_setup")
	if err := Migrate(t.Context(), append(env, owner), io.Discard); err != nil {
		t.Fatal(err)
	}
	settings, _, err := Load(env)
	if err != nil {
		t.Fatal(err)
	}
	start := func() string {
		var log strings.Builder
		parts, err := Open(t.Context(), settings, slog.New(slog.NewJSONHandler(&log, nil)))
		if err != nil {
			t.Fatal(err)
		}
		parts.Close()
		return log.String()
	}
	log := start()
	var said strings.Builder
	if err := SetupLink(t.Context(), env, &said); err != nil {
		t.Fatal(err)
	}
	if address := strings.TrimSpace(said.String()); !strings.HasPrefix(address, settings.URL+"/setup#") || !strings.Contains(log, `"address":"`+address+`"`) {
		t.Errorf("setup-link says %q, the log %s", address, log)
	}
	conn := dbtest.Connect(t, admin)
	var agent string
	if err := conn.QueryRow(t.Context(), "select user_agent from auth.security_events where kind = 'setup_link_shown'").Scan(&agent); err != nil || agent != "command line" {
		t.Errorf("recorded: %q %v", agent, err)
	}
	if _, err := conn.Exec(t.Context(), "update auth.instance_settings set setup_completed_at = now()"); err != nil {
		t.Fatal(err)
	}
	said.Reset()
	if err := SetupLink(t.Context(), env, &said); err == nil || !strings.Contains(err.Error(), "the set-up is complete") || said.String() != "" {
		t.Errorf("after the set-up: %v %q", err, said.String())
	}
	if log := start(); strings.Contains(log, "/setup") {
		t.Errorf("the log after the set-up: %s", log)
	}
}

func TestMakeAdmin(t *testing.T) {
	env, owner, admin := emptyDatabase(t, "app_admin")
	if err := Migrate(t.Context(), append(env, owner), io.Discard); err != nil {
		t.Fatal(err)
	}
	conn := dbtest.Connect(t, admin)
	if _, err := conn.Exec(t.Context(), `insert into auth.users (email, name, deactivated_at, deleted_at) values
		('ann@example.com', 'Ann', null, null), ('bob@example.com', 'Bob', now(), null), ('eve@example.com', 'Eve', null, now())`); err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{"nobody@example.com", "bob@example.com", "eve@example.com"} {
		if err := MakeAdmin(t.Context(), env, address, io.Discard); err == nil || !strings.Contains(err.Error(), "no active account") {
			t.Errorf("%s: %v", address, err)
		}
	}
	if err := MakeAdmin(t.Context(), env, "Ann@example.com", io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := ResetSecondStep(t.Context(), env, "ann@example.com", io.Discard); err == nil || !strings.Contains(err.Error(), "no second step") {
		t.Errorf("resetting a second step that is not there: %v", err)
	}
	var got string
	if err := conn.QueryRow(t.Context(), `select concat_ws(' ', (select string_agg(name, ',') from auth.users where is_instance_admin),
		(select string_agg(concat_ws(' ', kind, name, user_agent, ip), ',') from auth.security_events e join auth.users u on u.id = user_id))`).Scan(&got); err != nil || got != "Ann made_admin Ann command line" {
		t.Errorf("%q %v", got, err)
	}
}

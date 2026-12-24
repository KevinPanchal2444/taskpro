package main

import "testing"

func TestMayUse(t *testing.T) {
	for _, c := range []struct {
		from, to string
		ok       bool
	}{
		{"server/cmd/trysignin", "server/internal/identity", true},
		{"server/internal/tasks", "server/internal/db", true},
		{"server/internal/tasks", "server/internal/projects", true},
		{"server/internal/http", "server/internal/tasks", true},
		{"server/internal/feed", "server/internal/db", true},
		{"server/internal/db/dbtest", "server/internal/db", true},
		{"server/internal/tasks", "server/internal/http", false},
		{"server/internal/tasks", "server/internal/jobs", false},
		{"server/internal/feed", "server/internal/tasks", false},
		{"server/internal/db", "server/internal/identity", false},
		{"server/internal/access", "server/internal/db", false},
		{"server/internal/tasks", "server/internal/db/dbtest", false},
		{"relay", "server/internal/crypto", false},
		{"server/cmd/taskpro", "relay", false},
	} {
		if mayUse(c.from, c.to) != c.ok {
			t.Errorf("%s uses %s: want %t", c.from, c.to, c.ok)
		}
	}
}

func TestSQL(t *testing.T) {
	for text, want := range map[string]bool{
		"q(`\n\t\tselect id\n\t\tfrom tasks`)":     true,
		`q("insert into tasks (id) values ($1)")`:  true,
		`q("update tasks set title = $1")`:         true,
		`errors.New("select a file")`:              false,
		`errors.New("update failed, set a limit")`: false,
	} {
		if sql.MatchString(text) != want {
			t.Errorf("%s: want %t", text, want)
		}
	}
}

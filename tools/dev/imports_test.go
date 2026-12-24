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

func TestMayQueue(t *testing.T) {
	for _, c := range []struct {
		folder, text string
		ok           bool
	}{
		{"server/internal/db", "queue.InsertTx(ctx, tx, job, nil)", true},
		{"server/internal/db", "river.NewClient(driver, config)", true},
		{"server/internal/db", "client.Insert(ctx, job, nil)", false},
		{"server/internal/db", "client.InsertMany(ctx, all)", false},
		{"server/internal/db", "client.InsertManyFast(ctx, all)", false},
		{"server/internal/jobs", `import "github.com/riverqueue/river/rivertype"`, true},
		{"server/internal/jobs", "database.Worker(config)", true},
		{"server/internal/jobs", "insert := client.Insert", false},
		{"server/internal/jobs", "client.InsertTx(ctx, tx, job, nil)", false},
		{"server/internal/jobs", "river.ClientFromContext[pgx.Tx](ctx)", false},
		{"server/internal/jobs", "river.ClientFromContextSafely[pgx.Tx](ctx)", false},
		{"server/internal/jobs", "river.NewClient(driver, config)", false},
		{"server/internal/jobs", "client.Driver().GetExecutor()", false},
		{"server/internal/tasks", `import q "github.com/riverqueue/river"`, false},
		{"server/internal/tasks", "database.Worker(nil)", false},
		{"server/internal/mail", "smtp.NewClient(conn, host)", true},
		{"server/internal/tasks", "tx.InsertTask(ctx, task)", true},
	} {
		ok := true
		for _, found := range besideTheQueue.FindAllString(c.text, -1) {
			ok = ok && mayQueue(c.folder, found)
		}
		if ok != c.ok {
			t.Errorf("%s in %s: want %t", c.text, c.folder, c.ok)
		}
	}
}

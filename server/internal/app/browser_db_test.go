package app

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

// TestForBrowser is the server for the tests in web/e2e, which start it: a whole one with an empty database and, unless
// TASKPRO_FOR_BROWSER is "without mail", a mail server. It is a test because only tests can have a database of their own.
// On its output it writes a line of JSON with its address, one for each mail and one for each answer. Each line of its
// input is a question to the database, which gives one text. The end of the input stops it.
func TestForBrowser(t *testing.T) {
	if os.Getenv("TASKPRO_FOR_BROWSER") == "" {
		t.Skip("only for web/e2e")
	}
	env, owner, admin := emptyDatabase(t, "app_browser")
	if err := Migrate(t.Context(), append(env, owner), io.Discard); err != nil {
		t.Fatal(err)
	}
	env = append(env, "TASKPRO_URL=http://localhost")
	settings, mails := mailbox(t)
	if os.Getenv("TASKPRO_FOR_BROWSER") == "without mail" {
		settings = nil
	}
	address := serve(t, append(env, settings...))()
	var link strings.Builder
	if err := SetupLink(t.Context(), env, &link); err != nil {
		t.Fatal(err)
	}
	_, setup, _ := strings.Cut(strings.TrimSpace(link.String()), "#")

	var mu sync.Mutex
	say := func(line map[string]string) {
		mu.Lock()
		defer mu.Unlock()
		if err := json.NewEncoder(os.Stdout).Encode(line); err != nil {
			t.Error(err)
		}
	}
	say(map[string]string{"address": strings.Replace(address, "127.0.0.1", "localhost", 1), "setup": setup})
	go func() {
		for {
			select {
			case mail := <-mails:
				say(map[string]string{"mail": strings.ReplaceAll(mail, "=\n", "")}) // long lines are folded
			case <-t.Context().Done():
				return
			}
		}
	}()
	conn := dbtest.Connect(t, admin)
	for questions := bufio.NewScanner(os.Stdin); questions.Scan(); {
		var answer string
		if err := conn.QueryRow(t.Context(), questions.Text()).Scan(&answer); err != nil {
			answer = err.Error()
		}
		say(map[string]string{"answer": answer})
	}
}

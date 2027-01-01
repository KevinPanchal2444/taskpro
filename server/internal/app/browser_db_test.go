package app

import (
	"bufio"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity/providertest"
)

// TestForBrowser is the server for the tests in web/e2e, which start it: a whole one with an empty database and, unless
// TASKPRO_FOR_BROWSER is "without mail", a mail server. With "database" it is only the database for several of them, which
// get its address in TASKPRO_TEST_DB. It is a test because only tests can have a database of their own.
// On its output it writes a line of JSON with its address, one for each mail and one for each answer. Each line of its
// input is a question to the database, which gives one text, or "restart", or "provider" and how it behaves from now on
// (see pretended), for which the answer is its address. The end of the input stops it.
func TestForBrowser(t *testing.T) {
	if os.Getenv("TASKPRO_FOR_BROWSER") == "" {
		t.Skip("only for web/e2e")
	}
	if os.Getenv("TASKPRO_FOR_BROWSER") == "database" {
		if err := json.NewEncoder(os.Stdout).Encode(map[string]string{"address": dbtest.Address(t)}); err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, os.Stdin)
		return
	}
	done := dbtest.Alone(t)
	env, owner, admin := emptyDatabase(t, "app_browser_"+strconv.FormatInt(time.Now().UnixNano(), 36))
	if err := Migrate(t.Context(), append(env, owner), io.Discard); err != nil {
		t.Fatal(err)
	}
	done()
	// Encrypted as in real use, because Safari keeps the cookie of the sign-in only then.
	encryptedAddress, authorities, filesFolder = freeAddress(t), x509.NewCertPool(), t.TempDir()
	for len(encryptedAddress) < len("127.0.0.1:10000") {
		encryptedAddress = freeAddress(t) // browsers refuse some of the ports below 10000, such as 6667
	}
	address := "https://" + strings.Replace(encryptedAddress, "127.0.0.1", "localhost", 1)
	certificate, key := certificateFiles(t, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	env = append(env, "TASKPRO_URL="+address, "TASKPRO_TLS=files", "TASKPRO_TLS_CERT="+certificate, "TASKPRO_TLS_KEY="+key, "TASKPRO_ALLOW_PRIVATE_NETS=127.0.0.0/8") // for a pretended Jira
	settings, mails := mailbox(t)
	if os.Getenv("TASKPRO_FOR_BROWSER") == "without mail" {
		settings = nil
	}
	env = append(env, settings...)
	provider := providertest.New(t)
	trust(t, provider)
	started, stop := serveUntil(t, env)
	defer func() { stop() }()
	started()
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
	say(map[string]string{"address": address, "setup": setup})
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
		if how, ours := strings.CutPrefix(questions.Text(), "provider "); ours {
			say(map[string]string{"answer": pretended(t, provider, how)})
			continue
		}
		if questions.Text() == "restart" {
			stop()
			started, stop = serveUntil(t, env)
			started()
			say(map[string]string{"answer": "restarted"})
			continue
		}
		if err := conn.QueryRow(t.Context(), questions.Text()).Scan(&answer); err != nil {
			answer = err.Error()
		}
		say(map[string]string{"answer": answer})
	}
}

// trust lets this process take the certificate of a provider, as an installation does with an authority of its own.
func trust(t *testing.T, provider *providertest.Provider) {
	file := filepath.Join(t.TempDir(), "provider.pem")
	if err := os.WriteFile(file, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: provider.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SSL_CERT_FILE", file)
}

// pretended makes a provider go down, or sign in somebody else from now on, whose claims are written as JSON.
func pretended(t *testing.T, provider *providertest.Provider, how string) string {
	provider.Mu.Lock()
	defer provider.Mu.Unlock()
	if provider.Down = how == "down"; !provider.Down {
		provider.Says = nil
		if err := json.Unmarshal([]byte(how), &provider.Says); err != nil {
			t.Error(err)
		}
	}
	return provider.URL
}

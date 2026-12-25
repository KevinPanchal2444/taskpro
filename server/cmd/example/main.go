// Command example is the whole server on this computer, with an invented workspace in it. `go run ./tools/dev up` starts
// it together with a database and the web app. Everything is gone afterwards, so it must never hold real data.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/KevinPanchal2444/taskpro/server/internal/app"
)

const (
	address  = "test@example.com"
	password = "try taskpro here" // #nosec G101 -- of an invented person on this computer
)

func main() {
	database := flag.String("database", "", "address of an empty PostgreSQL, with the name and password of its superuser")
	listen := flag.String("listen", "127.0.0.1:8089", "address and port")
	site := flag.String("url", "http://localhost:5173", "where the web app is")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *database, *listen, *site); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, database, listen, site string) error {
	db, err := url.Parse(database)
	if err != nil {
		return errors.New("-database cannot be read")
	}
	db.User = nil
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	env := []string{"TASKPRO_URL=" + site, "TASKPRO_SECRET_KEY=" + base64.StdEncoding.EncodeToString(key), "TASKPRO_DB=" + db.String(), "TASKPRO_LOG_LEVEL=warn"}
	if err := app.Migrate(ctx, append(env, "TASKPRO_DB_OWNER="+database), os.Stdout); err != nil {
		return err
	}
	parts, ctx := errgroup.WithContext(ctx)
	parts.Go(func() error { return app.Serve(ctx, env, os.Stdout, listen, app.Open) })
	parts.Go(func() error {
		var link bytes.Buffer
		if err := app.SetupLink(ctx, env, &link); err != nil {
			return err
		}
		_, token, _ := strings.Cut(strings.TrimSpace(link.String()), "#")
		if err := fill(ctx, &client{server: "http://" + listen, site: site}, token); err != nil {
			return fmt.Errorf("the example could not be filled: %w", err)
		}
		fmt.Printf("\n%s   sign in as %s with the password: %s\n\n", site, address, password)
		return nil
	})
	return parts.Wait()
}

// client asks the server as the web app does, so that nothing gets in that could not come from there.
type client struct{ server, site, cookie string }

func (c *client) ask(ctx context.Context, method, path string, body, answer any) error {
	content, err := json.Marshal(body)
	if err != nil {
		return err
	}
	for {
		request, err := http.NewRequestWithContext(ctx, method, c.server+"/api/v1"+path, bytes.NewReader(content))
		if err != nil {
			return err
		}
		request.Host = strings.TrimPrefix(c.site, "http://")
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Cookie", c.cookie)
		response, err := http.DefaultClient.Do(request)
		if err != nil { // the server begins to listen in a moment
			select {
			case <-ctx.Done():
				return errors.Join(ctx.Err(), err)
			case <-time.After(200 * time.Millisecond):
				continue
			}
		}
		defer response.Body.Close()
		said, err := io.ReadAll(response.Body)
		if err != nil {
			return err
		}
		if response.StatusCode >= 300 {
			return fmt.Errorf("%s: %s %s", path, response.Status, said)
		}
		for _, cookie := range response.Cookies() {
			c.cookie = cookie.Name + "=" + cookie.Value
		}
		if answer == nil {
			return nil
		}
		return json.Unmarshal(said, answer)
	}
}

// tasks stand in the order of the board: status, title, priority, days from today until it is due, labels.
var tasks = []struct {
	status, title string
	priority, due int
	labels        []string
}{
	{"To do", "Repair the pump in the cellar", 4, -2, []string{"Water", "Urgent parts"}},
	{"To do", "Order a new seal for the north gate", 3, 1, []string{"Urgent parts"}},
	{"To do", "Paint the railing of the footbridge before the winter, and put up a sign while it dries", 0, 24, nil},
	{"To do", "Ask three companies what a new roof for the boathouse costs", 2, 0, []string{"Buildings"}},
	{"To do", "Write down who has which key", 1, 0, nil},
	{"In progress", "Check the lamps along the river", 2, 3, []string{"Electricity"}},
	{"In progress", "Replace the broken window of the workshop", 3, 0, []string{"Buildings"}},
	{"Done", "Read the water meters for December", 0, -5, []string{"Water"}},
	{"Done", "Take the leaves out of the gutters", 0, 0, []string{"Buildings"}},
}

// fill makes the invented person, their workspace and what is in it.
func fill(ctx context.Context, c *client, token string) error {
	type fields = map[string]any
	type named struct{ ID, Name string }
	if err := c.ask(ctx, http.MethodPost, "/setup", fields{"token": token, "name": "Test Person", "email": address, "password": password,
		"workspace": fields{"name": "Riverside", "slug": "riverside"}}, nil); err != nil {
		return err
	}
	var me struct {
		ID         string
		Workspaces []named
	}
	if err := c.ask(ctx, http.MethodGet, "/me", nil, &me); err != nil {
		return err
	}
	workspace := "/workspaces/" + me.Workspaces[0].ID
	labels := map[string]string{}
	for name, colour := range map[string]string{"Water": "blue", "Urgent parts": "red", "Buildings": "amber", "Electricity": "violet"} {
		var label named
		if err := c.ask(ctx, http.MethodPost, workspace+"/labels", fields{"name": name, "color": colour}, &label); err != nil {
			return err
		}
		labels[name] = label.ID
	}
	var project struct {
		ID       string
		Statuses []named
	}
	if err := c.ask(ctx, http.MethodPost, workspace+"/projects", fields{"name": "Garden", "key": "GAR"}, &project); err != nil {
		return err
	}
	if err := c.ask(ctx, http.MethodPost, workspace+"/projects", fields{"name": "Operations", "key": "OPS"}, &project); err != nil {
		return err
	}
	for i, t := range tasks {
		task := fields{"project_id": project.ID, "title": t.title, "priority": t.priority}
		for _, status := range project.Statuses {
			if status.Name == t.status {
				task["status_id"] = status.ID
			}
		}
		if t.due != 0 {
			task["due_date"] = time.Now().AddDate(0, 0, t.due).Format(time.DateOnly)
		}
		if i%2 == 0 {
			task["assignee_id"] = me.ID
		}
		var ids []string
		for _, name := range t.labels {
			ids = append(ids, labels[name])
		}
		if ids != nil {
			task["labels_add"] = ids
		}
		if err := c.ask(ctx, http.MethodPost, workspace+"/tasks", task, nil); err != nil {
			return err
		}
	}
	return nil
}

package load

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

// query is a frequent one as the web app sends it. Without a page, the first one.
type query struct {
	name, method, path, body string
	page                     int
}

// The people who ask: somebody who sees every open project, a member, and a guest who sees four projects.
var askers = []struct {
	name   string
	person int
}{{"owner", 1}, {"member", 50}, {"guest", 204}}

func (i *installation) questions() []query {
	project, newest := id("project 1"), one[int64](i, "select last_seq from workspace_counters")
	// One with everything: in the middle of the largest project, with comments and subtasks.
	task := one[string](i, `select id::text from tasks t where project_id = $1 and deleted_at is null and number % 10 = 0
		and exists (select from comments where task_id = t.id) order by number offset (select count(*) from tasks where project_id = $1) / 40 limit 1`, project)
	list := func(name string, page int, filter, sort string) query {
		return query{name, "POST", "/tasks/query", fmt.Sprintf(`{"filter":[%s],"sort":[%s]`, filter, sort), page}
	}
	inProject := fmt.Sprintf(`{"field":"project","op":"in","values":[%q]}`, project)
	recent := `{"field":"completed_at","op":"not_before","values":["today-13"]}`
	today := time.Now()
	month := fmt.Sprintf(`{"field":"due_date","op":"between","values":[%q,%q]}`, today.AddDate(0, 0, -20).Format(time.DateOnly), today.AddDate(0, 0, 21).Format(time.DateOnly))
	undated := `{"field":"due_date","op":"empty"},{"field":"status_category","op":"not_in","values":["done","cancelled"]}`
	field := func(kind string) string { return "custom:" + id("field "+kind) }
	by := func(field, direction string) string {
		return fmt.Sprintf(`{"field":%q,"direction":%q}`, field, direction)
	}
	get := func(name, path string) query { return query{name, "GET", path, "", 1} }
	all := []query{
		get("who is this, and what may they do", ""),
		get("projects", "/projects?limit=100"),
		{"board", "POST", "/tasks/board", fmt.Sprintf(`{"project_id":%q,"filter":[%s]}`, project, recent), 1},
		{"board with all finished tasks", "POST", "/tasks/board", fmt.Sprintf(`{"project_id":%q}`, project), 1},
		list("list of a project by its order", 1, inProject, ""),
		list("list of a project by its order", 100, inProject, ""),
		list("list of a project by due date", 1, inProject+","+recent, by("due_date", "asc")),
		list("list of a project by last change", 1, inProject, by("updated_at", "desc")),
		list("list of a project by last change", 100, inProject, by("updated_at", "desc")),
		list("all projects by last change", 1, "", ""),
		list("all projects by last change", 100, "", ""),
		list("my work", 1, `{"field":"assignee","op":"in","values":["me"]},{"field":"status_category","op":"not_in","values":["done","cancelled"]}`, by("due_date", "asc")+","+by("priority", "desc")),
		list("list of a project with three conditions", 1, inProject+`,{"field":"priority","op":"in","values":[3,4]},{"field":"label","op":"any_of","values":["`+id("label 7")+`"]},{"field":"text","op":"contains","values":["word77"]}`, ""),
		// A calendar shows whole weeks, and beside them what has no date.
		list("calendar of a project", 1, inProject+","+month, by("due_date", "asc")+","+by("priority", "desc")),
		list("calendar across all projects", 1, month, by("due_date", "asc")+","+by("priority", "desc")),
		list("beside the calendar of a project", 1, inProject+","+undated, by("priority", "desc")),
		list("beside the calendar across all projects", 1, undated, by("priority", "desc")),
		list("list of a project by an extra field", 1, inProject, by(field("number"), "desc")),
		list("list of a project by an extra field", 100, inProject, by(field("number"), "desc")),
		list("list of a project with two extra fields", 1, inProject+fmt.Sprintf(`,{"field":%q,"op":"in","values":["3"]},{"field":%q,"op":"any_of","values":["4","11"]}`, field("select"), field("multi_select")), ""),
		get("inbox", "/notifications?unread=true"),
		get("inbox with what is read", "/notifications"),
		get("number of unread news", "/notifications/count"),
		get("saved views", "/views"),
		get("extra fields", "/fields"),
		get("one project with its fields", "/projects/"+project),
		get("one task", "/tasks/"+task),
		get("its comments", "/tasks/"+task+"/comments"),
		get("its history", "/tasks/"+task+"/history"),
		list("its subtasks", 1, inProject+`,{"field":"parent","op":"in","values":["`+task+`"]}`, ""),
		get("changes, 1 behind", fmt.Sprintf("/changes?since=%d", newest-1)),
		get("changes, 500 behind", fmt.Sprintf("/changes?since=%d", newest-500)),
		get("people", "/people?limit=200"),
		get("labels", "/labels"),
		get("bin", "/projects/"+project+"/bin"),
		// word1 is in almost every text. The last word also finds all that begin with it, unless it stands in quotation marks.
		get("search for a rare word", "/search?q=word15000"),
		get("search for two usual words", "/search?q=word20+word30"),
		get("search for the most common word", "/search?q=%22word1%22"),
		get("search for the most common word while it is typed", "/search?q=word1"),
		get("search for the most common word in a project", "/search?q=%22word1%22&status_category=done&project_id="+project),
	}
	// Sorting without an index.
	for _, field := range []string{"priority", "start_date", "created_at", "completed_at"} {
		all = append(all, list("list of a project by "+field, 1, inProject, by(field, "asc")), list("list of a project by "+field, 100, inProject, by(field, "asc")))
	}
	return all
}

// question asks and says how long that took. If this person has asked too much in this minute, because here one of them does
// the work of many, it waits before that.
func (i *installation) question(person int, method, path, body string, answer any) (time.Duration, error) {
	for {
		start := time.Now()
		err := i.ask(i.Context(), person, method, path, body, answer)
		if r, is := errors.AsType[refused](err); !is || r.status != http.StatusTooManyRequests {
			return time.Since(start), err
		}
		pauseFor(i.Context(), 5*time.Second)
	}
}

// aim goes to the page of a question, or to the last one if there are fewer, and returns the body that asks for it.
func (i *installation) aim(person int, q query) (string, error) {
	if !strings.HasSuffix(q.path, "/query") {
		return q.body, nil
	}
	if q.page == 1 {
		return q.body + `,"limit":100,"count":true}`, nil // as the web app asks for the beginning of a list
	}
	body := q.body + "}"
	for range q.page - 1 {
		var answer struct {
			Next *string `json:"next_cursor"`
		}
		if _, err := i.question(person, q.method, q.path, body, &answer); err != nil {
			return "", err
		}
		if answer.Next == nil {
			break
		}
		body = fmt.Sprintf(`%s,"cursor":%q}`, q.body, *answer.Next)
	}
	return body, nil
}

// The promises for 95 of 100 reading requests and for 95 of 100 searches, the whole way.
const mostRead, mostSearch = 200 * time.Millisecond, 300 * time.Millisecond

func (i *installation) frequentQueries() {
	questions := i.questions()
	bodies := map[string]string{}
	key := func(q query, person int) string { return fmt.Sprint(q.name, q.page, " ", person) }
	var table strings.Builder
	fmt.Fprintf(&table, "%-42s%6s%26s%26s%26s\n", "the whole way, ms: median and 95 of 100", "page", askers[0].name, askers[1].name, askers[2].name)
	for _, q := range questions {
		fmt.Fprintf(&table, "%-42s%6d", q.name, q.page)
		for _, asker := range askers {
			body, err := i.aim(asker.person, q)
			if r, is := errors.AsType[refused](err); is && r.status < 405 {
				err = nil
			}
			var took times
			for n := range *runs + 2 {
				var spent time.Duration
				if err == nil {
					spent, err = i.question(asker.person, q.method, q.path, body, nil)
				}
				if r, is := errors.AsType[refused](err); is && (r.status == 403 || r.status == 404) {
					break // not for this person
				}
				if err != nil {
					i.Fatalf("%s: %v", q.name, err)
				}
				if n >= 2 { // the first ones prepare the statements
					took.add(spent)
				}
			}
			if took.len() == 0 {
				fmt.Fprintf(&table, "%26s", "may not")
				continue
			}
			bodies[key(q, asker.person)] = body
			fmt.Fprintf(&table, "%26s", took.String())
			most := mostRead
			if strings.HasPrefix(q.path, "/search") {
				most = mostSearch
			}
			if isFull() && took.within(95) > most {
				i.Errorf("%s, page %d, as %s is too slow: %v", q.name, q.page, asker.name, &took)
			}
		}
		table.WriteString("\n")
	}
	i.Logf("frequent queries, %d times each\n%s", *runs, &table)

	// Once more, and PostgreSQL writes into its log how it finds each answer.
	i.exec(`alter database load set session_preload_libraries = 'auto_explain'; alter database load set auto_explain.log_min_duration = 0;
		alter database load set auto_explain.log_analyze = on; alter database load set auto_explain.log_buffers = on; alter database load set auto_explain.log_format = 'json'`)
	i.start()
	for _, q := range questions {
		for _, asker := range askers {
			if body, asked := bodies[key(q, asker.person)]; asked {
				i.exec(fmt.Sprintf("do $$ begin raise log 'question: %s, page %d, as %s'; end $$", q.name, q.page, asker.name))
				for range 2 { // the first request of a connection also reads the catalogue
					if _, err := i.question(asker.person, q.method, q.path, body, nil); err != nil {
						i.Fatal(err)
					}
				}
			}
		}
	}
	i.exec("do $$ begin raise log 'question: nothing'; end $$")
	i.exec("alter database load reset all")
	i.start()
	written, err := i.postgres.Log()
	if err != nil {
		i.Fatal(err)
	}
	i.plans(written)
}

var (
	planned   = regexp.MustCompile(`duration: ([\d.]+) ms  plan:\n((?:\t.*\n)+)`)
	queryName = regexp.MustCompile(`^-- name: (\w+)`)
)

// plans shows for each question which statements read how much.
func (i *installation) plans(written string) {
	i.Helper()
	parts := strings.Split(written, "question: ")
	if len(parts) < 20 {
		i.Fatalf("the log of the database has only %d questions", len(parts)-1)
	}
	var table strings.Builder
	for _, part := range parts[1:] {
		title, rest, _ := strings.Cut(part, "'")
		var said []string
		for _, m := range planned.FindAllStringSubmatch(rest, -1) {
			var p struct {
				Text string `json:"Query Text"`
				Plan node
			}
			if err := json.Unmarshal([]byte(m[2]), &p); err != nil {
				i.Fatalf("a plan cannot be read: %v\n%.300s", err, m[2])
			}
			name := queryName.FindStringSubmatch(p.Text)
			var found reading
			p.Plan.walk(&found)
			if name == nil || slices.ContainsFunc(found.through, func(what string) bool { return strings.Contains(what, "river_") }) {
				continue // sets the person of the transaction, or belongs to the queue
			}
			if name[1] == "SessionOfToken" { // each request begins with it, and the second one counts
				said = nil
			}
			said = append(said, fmt.Sprintf("  %-28s %8s ms %8.0f rows read %8d pages  %s", name[1], m[1], found.rows, p.Plan.Hit+p.Plan.Read, strings.Join(found.through, ", ")))
			if isFull() && strings.HasPrefix(title, "all projects by last change") && name[1] == "ListTasks" && !strings.Contains(title, "guest") && !slices.Contains(found.through, "tasks_recent") {
				i.Errorf("%s does not use its index", title)
			}
			for _, whole := range found.whole {
				if isFull() && slices.Contains([]string{"tasks", "comments", "events", "notifications"}, whole) {
					i.Errorf("%s: %s reads all of %s", title, name[1], whole)
				}
			}
		}
		if len(said) > 0 {
			fmt.Fprintf(&table, "%s\n%s\n", title, strings.Join(said, "\n"))
		}
	}
	i.Logf("what the database reads\n%s", &table)
}

// node is a step of a plan.
type node struct {
	Type      string  `json:"Node Type"`
	Table     string  `json:"Relation Name"`
	Index     string  `json:"Index Name"`
	Rows      float64 `json:"Actual Rows"`
	Loops     float64 `json:"Actual Loops"`
	Removed   float64 `json:"Rows Removed by Filter"`
	Rechecked float64 `json:"Rows Removed by Index Recheck"`
	Hit       int     `json:"Shared Hit Blocks"`
	Read      int     `json:"Shared Read Blocks"`
	Plans     []node
}

type reading struct {
	rows           float64
	through, whole []string
}

func (n node) walk(r *reading) {
	if n.Table != "" {
		r.rows += (n.Rows + n.Removed + n.Rechecked) * n.Loops
	}
	if n.Type == "Seq Scan" && n.Loops > 0 {
		r.whole = append(r.whole, n.Table)
		r.add("all of " + n.Table)
	}
	if n.Index != "" && n.Loops > 0 {
		r.add(n.Index)
	}
	for _, below := range n.Plans {
		below.walk(r)
	}
}

func (r *reading) add(name string) {
	if !slices.Contains(r.through, name) {
		r.through = append(r.through, name)
	}
}

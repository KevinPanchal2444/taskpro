package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/imports"
	"github.com/KevinPanchal2444/taskpro/server/internal/outbound"
)

const jiraToken = "MARKED-token"

// pretendJira answers as the documentation of Jira says.
type pretendJira struct {
	*httptest.Server
	mu      sync.Mutex
	answers struct {
		ServerInfo, Project, Field, Priority json.RawMessage
		Statuses, Comments                   map[string]json.RawMessage
		Files                                map[string]string
		Issues                               []map[string]any
	}
	page        int           // the most issues in one answer
	unkind      atomic.Bool   // it asks for pauses, breaks off, and has faults
	refuses     atomic.Bool   // the token has ended
	now, most   atomic.Int32  // requests in progress
	slow        time.Duration // each answer
	asked       atomic.Int32
	other       atomic.Value // an answer that is none of Jira: code and body
	searchCount atomic.Int32
	gate        atomic.Pointer[chan struct{}] // answers wait until it is closed
	waiting     atomic.Int32
	whole       func() // runs before issues are given with everything
	tokens      sync.Map
}

var (
	ofProject = regexp.MustCompile(`^project = "([A-Z_]+)" order by (key asc|created desc)$`)
	byIDs     = regexp.MustCompile(`^id in \(([\d,]+)\) order by key asc$`)
)

func newPretendJira(t *testing.T) *pretendJira {
	t.Helper()
	j := &pretendJira{page: 3}
	text, err := os.ReadFile("../../../testdata/jira/answers.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(text, &j.answers); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	give := func(w http.ResponseWriter, value any) {
		w.Header().Set("Content-Type", "application/json;charset=UTF-8")
		_ = json.NewEncoder(w).Encode(value)
	}
	for path, value := range map[string]json.RawMessage{"serverInfo": j.answers.ServerInfo, "field": j.answers.Field, "priority": j.answers.Priority, "myself": json.RawMessage(`{"name":"admin"}`)} {
		mux.HandleFunc("GET /jira/rest/api/2/"+path, func(w http.ResponseWriter, _ *http.Request) { give(w, value) })
	}
	mux.HandleFunc("GET /jira/rest/api/2/project", func(w http.ResponseWriter, _ *http.Request) { give(w, j.answers.Project) })
	mux.HandleFunc("GET /jira/rest/api/2/project/{key}", func(w http.ResponseWriter, r *http.Request) {
		var all []map[string]any
		_ = json.Unmarshal(j.answers.Project, &all)
		for _, p := range all {
			if p["key"] == r.PathValue("key") {
				give(w, p)
				return
			}
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("GET /jira/rest/api/2/project/{key}/statuses", func(w http.ResponseWriter, r *http.Request) {
		give(w, j.answers.Statuses[strings.Replace(r.PathValue("key"), "OLD", "OPS", 1)])
	})
	mux.HandleFunc("GET /jira/rest/api/2/issue/{id}/comment", func(w http.ResponseWriter, r *http.Request) {
		var all []any
		_ = json.Unmarshal(j.answers.Comments[r.PathValue("id")], &all)
		from, _ := strconv.Atoi(r.FormValue("startAt"))
		give(w, map[string]any{"startAt": from, "total": len(all), "comments": all[from:min(from+1, len(all))]})
	})
	mux.HandleFunc("GET /jira/secure/attachment/{id}/{name}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") == "500" {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if text, ok := j.answers.Files[r.PathValue("id")]; ok && r.PathValue("name") == "plan ä.txt" {
			_, _ = io.WriteString(w, text)
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("POST /jira/rest/api/2/search", func(w http.ResponseWriter, r *http.Request) {
		j.searchCount.Add(1)
		var asked struct {
			JQL                 string
			StartAt, MaxResults int
			Fields              []string
		}
		if err := json.NewDecoder(r.Body).Decode(&asked); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		j.mu.Lock()
		defer j.mu.Unlock()
		if ids := byIDs.FindStringSubmatch(asked.JQL); ids != nil && j.whole != nil {
			j.whole()
		}
		var found []map[string]any
		project, ids := ofProject.FindStringSubmatch(asked.JQL), byIDs.FindStringSubmatch(asked.JQL)
		if project == nil && ids == nil {
			http.Error(w, "cannot read "+asked.JQL, http.StatusBadRequest)
			return
		}
		for _, i := range j.answers.Issues {
			if project != nil && strings.HasPrefix(i["key"].(string), strings.Replace(project[1], "OLD", "OPS", 1)+"-") || ids != nil && slices.Contains(strings.Split(ids[1], ","), i["id"].(string)) {
				fields := map[string]any{}
				for name, value := range i["fields"].(map[string]any) {
					if slices.Contains(asked.Fields, name) || slices.Contains(asked.Fields, "*all") {
						fields[name] = value
					}
				}
				found = append(found, map[string]any{"id": i["id"], "key": i["key"], "fields": fields})
			}
		}
		total := len(found)
		found = found[min(asked.StartAt, total):]
		found = found[:min(len(found), asked.MaxResults, j.page)]
		give(w, map[string]any{"startAt": asked.StartAt, "maxResults": j.page, "total": total, "issues": found})
	})
	j.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		j.asked.Add(1)
		j.tokens.Store(r.Header.Get("Authorization"), true)
		if gate := j.gate.Load(); gate != nil {
			j.waiting.Add(1)
			<-*gate
		}
		now := j.now.Add(1)
		defer j.now.Add(-1)
		for most := j.most.Load(); now > most && !j.most.CompareAndSwap(most, now); most = j.most.Load() {
		}
		time.Sleep(j.slow)
		if other, ok := j.other.Load().(func(http.ResponseWriter, *http.Request)); ok && other != nil {
			other(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+jiraToken || j.refuses.Load() {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if j.unkind.Load() {
			switch rand.IntN(12) { // #nosec G404 -- no secret
			case 0:
				w.WriteHeader(http.StatusTooManyRequests)
				return
			case 1:
				w.WriteHeader(http.StatusBadGateway)
				return
			case 2:
				panic(http.ErrAbortHandler)
			}
		}
		mux.ServeHTTP(w, r)
	}))
	j.Config.ErrorLog = nil
	t.Cleanup(j.Close)
	return j
}

func fromJira(t *testing.T, b *browser) {
	b.s.Imports.Outside = outbound.NewClient([]netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")})
	b.s.Imports.Wait = time.Millisecond
	b.s.Imports.SecretKey = dbtest.Key
}

func (i *importing) connect(address string, chosen ...string) importSeen {
	i.t.Helper()
	body := fmt.Sprintf(`{"options":{"address":%q},"mapping":{},"token":%q}`, address, jiraToken)
	i.ask("PATCH", "", body, 200)
	seen := i.run("check")
	if len(chosen) == 0 {
		return seen
	}
	seen.Options.Chosen = chosen
	i.set(seen.Options, seen.Mapping)
	return i.run("check")
}

func TestImportFromJira(t *testing.T) {
	as, conn := world(t, "http_import_jira")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("update auth.users set name = 'Ann Lee', email = 'ann@x.test' where id = t.id('member')")
	exec("update auth.users set name = 'Bob Ray', email = 'bob@x.test' where id = t.id('member2')")
	exec("insert into projects (workspace_id, key, name, visibility, created_by) values ($1, 'DOCX', 'Taken', 'private', t.id('owner'))", dbtest.One)
	b, j := as("admin"), newPretendJira(t)
	fromJira(t, b)
	b.s.Imports.MaxFile = 1e6
	i := newImport(t, b, conn, "jira")
	i.ask("POST", "/check", "", 422) // no address and token
	for _, wrong := range []string{"", "jira", "file:///etc/passwd", "https://a:b@jira.example.com", "https://jira.example.com/?a=b"} {
		i.ask("PATCH", "", fmt.Sprintf(`{"options":{"address":%q},"mapping":{},"token":"x"}`, wrong), 422)
	}
	i.ask("PATCH", "", fmt.Sprintf(`{"options":{"address":%q},"mapping":{},"token":"a b"}`, j.URL), 422)

	seen := i.connect(j.URL + "/jira/")
	if seen.State != "draft" || seen.Problem != nil || len(seen.Found.Projects) != 3 || seen.Found.Projects[1].Name != "Operations" {
		t.Fatalf("%+v", seen)
	}
	seen.Options.Chosen = []string{"OPS", "DOC_X"}
	i.set(seen.Options, seen.Mapping)
	before := value[string](t, conn, everythingThere)
	seen = i.run("check")
	var fields, statuses, into []string
	for _, f := range seen.Options.Fields {
		fields = append(fields, f.Name+" "+f.Kind+" "+f.As)
	}
	for _, s := range seen.Mapping.Statuses {
		statuses = append(statuses, s.Project+" "+s.From+" "+s.Category)
	}
	for _, p := range seen.Mapping.Projects {
		into = append(into, p.From+" "+p.Key+" "+p.Name)
	}
	if got := strings.Join(fields, ", "); got != "Budget number new, Buyer person new, Colours multi_select new, Delivery date new, Notes text new, Phase select new, Region text new" {
		t.Error(got)
	}
	if got := strings.Join(statuses, ", "); got != "OPS To Do todo, OPS In Progress in_progress, OPS Done done, OPS Won't Do cancelled, OPS Waiting for review in_progress, DOC_X To Do todo, DOC_X Done done" && got != "DOC_X To Do todo, DOC_X Done done, OPS To Do todo, OPS In Progress in_progress, OPS Done done, OPS Won't Do cancelled, OPS Waiting for review in_progress" {
		t.Error(got)
	}
	if got := strings.Join(into, ", "); got != "DOC_X DOC2 Documents, OPS OPS Operations" { // DOCX is the key of a project that the person cannot see
		t.Error(got)
	}
	if seen.State != "draft" || seen.Found.Tasks != 8 {
		t.Errorf("%+v", seen.Found)
	}

	// Without the notes, which are listed then. After the trial run everybody is known.
	seen.Options.Fields[4].As = ""
	i.set(seen.Options, seen.Mapping)
	seen = i.run("check")
	if seen.State != "ready" || seen.Result.Created != 7 || seen.Result.LeftOut != 1 || len(seen.Mapping.People) != 3 || seen.Found.NotTaken[len(seen.Found.NotTaken)-1] != (imports.NotTaken{What: "field", Name: "Notes", Count: 1}) {
		t.Errorf("%+v\n%s", seen, i.problems())
	}
	if after := value[string](t, conn, everythingThere); after != before {
		t.Errorf("the trial run has written something:\n%s\n%s", before, after)
	}
	j.unkind.Store(true)
	seen = i.run("start")
	if seen.State != "finished" || seen.Result != (imports.Result{Created: 7, LeftOut: 1, Comments: 5, Files: 1, Links: 4}) {
		t.Errorf("%+v %v\n%s", seen.State, seen.Result, i.problems())
	}
	if j.most.Load() > 4 {
		t.Errorf("%d requests at once", j.most.Load())
	}
	want := `1 | Epic | In progress | in_progress | Renew the pumps |  | 4 | Ann Lee | f | 1
2 | Story | Waiting for review | in_progress | 1 | Order the seals | ## What

- a **bold** step
- see [the list](<https://x.test/list>) and [@](user:` + dbtest.ID("member2") + `)\
  {gallery} | 4 | Ann Lee | 2024-06-30 | Carl Gone | f | 1 | Budget=12.5,Buyer=` + dbtest.ID("member2") + `,Colours=[],Delivery=2024-06-01,Phase=,Region=Europe / Norway | component: Harbour,urgent_one,version: 2.0,water | Bob Ray: Ordered. ` + "`ok`" + `,Carl Gone: Late | plan ä.txt 11 | blocks 4,relates 9
3 | Sub-task | Done | done | 2 | Ask for a price |  | 1 | Bob Ray | Ann Lee | t | 1
4 | Bug | Won't Do | cancelled | Pump leaks |  | 2 | Ann Lee | t | 1 | duplicates 9
6 | Sub-task | To do | todo | Below something hidden |  | 2 | Ann Lee | f | 1
9 | Task | To do | todo | Many words |  | 0 | admin | f | 1 | Ann Lee: one,Ann Lee: two,Bob Ray: three`
	ids := regexp.MustCompile(`(Colours|Phase)=(\["[^\]]*\]|[^,|]*)`)
	got := ids.ReplaceAllStringFunc(contents(t, conn, "OPS"), func(found string) string {
		if strings.HasPrefix(found, "Colours") {
			return "Colours=[]"
		}
		return "Phase="
	})
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if got := value[string](t, conn, "select string_agg(o.alias, ' ') from task_aliases o where o.alias like 'DOC%'"); got != "DOC_X-1" {
		t.Error(got)
	}
	if got := value[string](t, conn, "select to_char(created_at at time zone 'UTC', 'YYYY-MM-DD HH24:MI') || ' ' || to_char(completed_at at time zone 'UTC', 'YYYY-MM-DD HH24:MI') from tasks where title = 'Pump leaks'"); got != "2024-03-01 08:00 2024-05-05 12:00" {
		t.Error(got)
	}
	problems := i.problems()
	for _, part := range []string{"0  restricted  left out", "description markup {gallery}", "comments restricted_comment Carl Gone", "files too_large huge.bin", "files gone gone.txt", "links no_such_task YARD-7", "assignee no_account Carl Gone", "parent no_parent OPS-5"} {
		if !strings.Contains(problems, part) {
			t.Errorf("no word of %q in\n%s", part, problems)
		}
	}
	for _, secret := range []string{"Salaries", "admins"} {
		if n := value[int](t, conn, "select (select count(*) from tasks where title ~ $1) + (select count(*) from comments where body ~ $1) + (select count(*) from import_items where problem::text ~ $1)", secret); n != 0 {
			t.Errorf("%s has come over", secret)
		}
	}

	// The token is gone, and nothing can start without a new one. With it, nothing happens a second time.
	if n := value[int](t, conn, "select count(*) from imports where credentials_sealed is not null"); n != 0 {
		t.Error("the token is still there")
	}
	i.ask("POST", "/start", "", 422)
	token := func() {
		t.Helper()
		now := i.see()
		body, _ := json.Marshal(map[string]any{"options": now.Options, "mapping": now.Mapping, "token": jiraToken})
		if answer := i.ask("PATCH", "", string(body), 200); strings.Contains(answer, "MARKED") || !strings.Contains(answer, `"has_token":true`) {
			t.Error("the answer tells the token, or not that there is one")
		}
	}
	token()
	if seen = i.run("check"); seen.Result.Created+seen.Result.Changed != 0 || seen.Result.Unchanged != 7 {
		t.Errorf("%+v", seen.Result)
	}
	// A week later: one is new in Jira, one has changed there, one here, and one both.
	exec("update tasks set title = 'Changed here' where title in ('Pump leaks', 'Many words')")
	j.mu.Lock()
	for _, issue := range j.answers.Issues {
		if key := issue["key"]; key == "OPS-3" || key == "OPS-9" {
			f := issue["fields"].(map[string]any)
			f["summary"], f["updated"] = "Changed in Jira", "2024-07-01T10:00:00.000+0000"
		}
	}
	j.answers.Issues = append(j.answers.Issues, map[string]any{"id": "10030", "key": "OPS-10", "fields": map[string]any{"summary": "New in Jira", "status": map[string]any{"name": "To Do"}, "updated": "2024-07-01T10:00:00.000+0000"}})
	j.mu.Unlock()
	if seen = i.run("start"); seen.State != "finished" || seen.Result.Created != 1 || seen.Result.Changed != 1 {
		t.Errorf("%+v\n%s", seen, i.problems())
	}
	if got := value[string](t, conn, "select string_agg(t.number || ' ' || title, ', ' order by number) from tasks t join projects p on p.id = t.project_id where p.key = 'OPS' and (title ~ 'Jira' or title ~ 'here')"); got != "3 Changed in Jira, 4 Changed here, 9 Changed here, 10 New in Jira" {
		t.Error(got)
	}
}

// Whatever stands at the address: the import says why, and the token goes nowhere else.
func TestJiraThatIsNone(t *testing.T) {
	as, conn := world(t, "http_import_jira_wrong")
	b, j := as("owner"), newPretendJira(t)
	fromJira(t, b)
	stolen := atomic.Int32{}
	thief := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			stolen.Add(1)
		}
	}))
	t.Cleanup(thief.Close)
	i := newImport(t, b, conn, "jira")
	for name, c := range map[string]struct {
		answer http.HandlerFunc
		want   string
	}{
		"redirect":     {func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, thief.URL, http.StatusFound) }, "jira_address"},
		"another page": {func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "<html>Hello") }, "jira_address"},
		"other JSON":   {func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"ok":true}`) }, "jira_address"},
		"nothing":      {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(404) }, "jira_address"},
		"wrong token":  {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(401) }, "jira_token"},
		"forbidden":    {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(403) }, "jira_token"},
		"broken":       {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }, "jira_unreachable"},
		"cloud": {func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"version":"1001","deploymentType":"Cloud"}`)
		}, "jira_cloud"},
	} {
		j.other.Store((func(http.ResponseWriter, *http.Request))(c.answer))
		if seen := i.connect(j.URL + "/jira"); seen.State != "draft" || seen.Problem == nil || *seen.Problem != c.want {
			t.Errorf("%s: %+v", name, seen)
		}
	}
	j.other.Store((func(http.ResponseWriter, *http.Request))(nil))
	if stolen.Load() != 0 {
		t.Error("the token went to where a redirect leads")
	}
	encrypted := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(encrypted.Close)
	encrypted.Config.ErrorLog = nil
	if seen := i.connect(encrypted.URL); seen.Problem == nil || *seen.Problem != "jira_certificate" {
		t.Errorf("%+v", seen)
	}
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	if seen := i.connect(closed.URL); seen.Problem == nil || *seen.Problem != "jira_unreachable" {
		t.Errorf("%+v", seen)
	}

	// Another address forgets the token of the first one, so that nobody can lead it to a server of their own.
	if seen := i.connect(j.URL+"/jira", "OPS"); len(seen.Mapping.Projects) != 1 {
		t.Fatalf("%+v", seen)
	}
	answer := i.ask("PATCH", "", fmt.Sprintf(`{"options":{"address":%q},"mapping":{}}`, thief.URL), 200)
	if !strings.Contains(answer, `"has_token":false`) || strings.Contains(answer, "OPS") {
		t.Error(answer)
	}
	i.ask("POST", "/check", "", 422)
	i.ask("PATCH", "", fmt.Sprintf(`{"options":{"address":%q,"projects":["OPS\" or project = \"HR"]},"mapping":{}}`, thief.URL), 422)

	// Internal networks have to be allowed.
	b.s.Imports.Outside = outbound.NewClient(nil)
	before := j.asked.Load()
	if seen := i.connect(j.URL + "/jira"); seen.Problem == nil || *seen.Problem != "jira_blocked" || j.asked.Load() != before {
		t.Errorf("%+v", seen)
	}
}

// Stopped at random moments, with a Jira that is slow and has faults: the result is the same.
func TestJiraThatIsStopped(t *testing.T) {
	as, conn := world(t, "http_import_jira_stopped")
	b, j := as("owner"), newPretendJira(t)
	fromJira(t, b)
	first := j.answers.Issues[1]
	for n := range 120 {
		fields := map[string]any{}
		for name, value := range first["fields"].(map[string]any) {
			fields[name] = value
		}
		fields["summary"], fields["attachment"], fields["comment"] = fmt.Sprint("Copy ", n), []any{map[string]any{"id": strconv.Itoa(20000 + n), "filename": "plan ä.txt", "size": 5}},
			map[string]any{"total": 1, "comments": []any{map[string]any{"id": strconv.Itoa(30000 + n), "body": fmt.Sprint("Said ", n), "created": "2024-05-01T08:00:00.000+0000"}}}
		j.answers.Files[strconv.Itoa(20000+n)] = fmt.Sprint("file ", n)
		j.answers.Issues = append(j.answers.Issues, map[string]any{"id": strconv.Itoa(20000 + n), "key": fmt.Sprint("OPS-", 100+n), "fields": fields})
	}
	j.page = 1000
	start := func(key string) *importing {
		i := newImport(t, b, conn, "jira")
		seen := i.connect(j.URL+"/jira", "OPS")
		seen.Mapping.Projects[0].Key = key
		i.set(seen.Options, seen.Mapping)
		if seen = i.run("check"); seen.State != "ready" {
			t.Fatalf("%+v", seen)
		}
		i.ask("POST", "/start", "", 204)
		return i
	}
	goOn := func(i *importing) importSeen { // as somebody does after it has failed
		seen := i.see()
		body, _ := json.Marshal(map[string]any{"options": seen.Options, "mapping": seen.Mapping, "token": jiraToken})
		i.ask("PATCH", "", string(body), 200)
		i.run("check")
		return i.run("start")
	}
	whole := start("WHOLE")
	j.slow = 5 * time.Millisecond
	asked, begin := j.asked.Load(), time.Now()
	whole.work()
	took, answers := time.Since(begin), j.asked.Load()-asked
	want := contents(t, conn, "WHOLE")
	if strings.Count(want, "plan ä.txt") != 121 {
		t.Fatalf("%.500s", want)
	}
	j.unkind.Store(true)
	stopped := start("STOP")
	stops := 0
	for ; ; stops++ {
		// After some answers and a moment more, and not after a time, because computers differ too much. A little later each
		// time, so that it comes to an end.
		ctx, cancel := context.WithCancel(t.Context())
		answers, moment := j.asked.Load()+5+rand.Int32N(40)+int32(stops), time.Duration(rand.Int64N(int64(60*time.Millisecond))) // #nosec G404 -- no secret
		go func() {
			for j.asked.Load() < answers && ctx.Err() == nil {
				time.Sleep(time.Millisecond)
			}
			time.Sleep(moment)
			cancel()
		}()
		err := b.s.Imports.Work(ctx, stopped.job())
		cancel()
		if err == nil || errors.Is(err, imports.ErrOver) {
			break
		}
		if stops > 100 {
			t.Fatal("it never ends:", err)
		}
	}
	// It gives up after five faults of one request, which happens here now and then, and says so.
	if seen := stopped.see(); seen.State == "failed" && *seen.Problem == "jira_unreachable" {
		t.Log("it gave up")
		j.unkind.Store(false)
		goOn(stopped)
	} else if stops < 3 {
		t.Errorf("only %d stops", stops)
	}
	t.Logf("whole in %v, then stopped %d times", took, stops)
	if seen, got := stopped.see(), contents(t, conn, "STOP"); seen.State != "finished" || got != want {
		t.Errorf("not the same after %d stops: %s, %d bytes instead of %d", stops, seen.State, len(got), len(want))
	}

	// The token ends in the middle: what is there stays, and a new token goes on.
	j.unkind.Store(false)
	broken := start("TOKEN")
	half, ended := j.asked.Load()+answers/2, make(chan struct{}) // not after a time, because a computer can become faster meanwhile
	go func() {
		for j.asked.Load() < half {
			select {
			case <-ended:
				return
			case <-time.After(time.Millisecond):
			}
		}
		j.refuses.Store(true)
	}()
	broken.work()
	close(ended)
	seen := broken.see()
	if seen.State != "failed" || seen.Problem == nil || *seen.Problem != "jira_token" {
		t.Fatalf("%+v", seen)
	}
	j.refuses.Store(false)
	if seen = goOn(broken); seen.State != "finished" || contents(t, conn, "TOKEN") != want {
		t.Errorf("after a new token: %s %+v", seen.State, seen.Result)
	}
}

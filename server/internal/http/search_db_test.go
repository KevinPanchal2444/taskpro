package http

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

type searched struct {
	Items []struct {
		shown
		TitleMarks   []Mark `json:"title_marks"`
		CommentID    string `json:"comment_id"`
		Passage      string
		PassageMarks []Mark `json:"passage_marks"`
	}
	Meant      string
	OnlyNewest bool `json:"only_newest"`
}

// titles are those of the hits in their order.
func (s searched) titles() string {
	var all []string
	for _, item := range s.Items {
		all = append(all, item.Title)
	}
	return strings.Join(all, ", ")
}

// searchFor takes the words and after them the filters, such as "&project_id=…".
func searchFor(t *testing.T, b *browser, words, filters string) (s searched) {
	t.Helper()
	if err := json.Unmarshal(b.want("GET", inside+dbtest.One+"/search?q="+url.QueryEscape(words)+filters, "", 200, "").Body.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

// Everybody finds exactly the tasks that they can open, by a word, by a number and with a filter. What is in the bin counts nowhere.
func TestSearchFindsWhatOneCanOpen(t *testing.T) {
	as, conn := world(t, "http_search_rights")
	if _, err := conn.Exec(t.Context(), `insert into comments (workspace_id, project_id, task_id, author_id, body) select workspace_id, project_id, id, created_by, 'secret' from tasks where title = 'second';
		update tasks set description = 'secret', deleted_at = now() where title = 'second'`); err != nil {
		t.Fatal(err)
	}
	for _, who := range slices.Sorted(maps.Keys(dbtest.People)) {
		var all []string
		for _, project := range slices.Sorted(maps.Keys(dbtest.Projects)) {
			var one []string
			if dbtest.Expected(who, access.ProjectRead, project) == nil && !dbtest.Projects[project].Deleted {
				one = []string{"secret plan " + project}
				all = append(all, one...)
			}
			if got := searchFor(t, as(who), "secret", "&project_id="+dbtest.ID(project)).titles(); got != strings.Join(one, "") {
				t.Errorf("%s in %s: %q", who, project, got)
			}
		}
		for _, words := range []string{"secret", "1", "2"} {
			found := strings.Split(searchFor(t, as(who), words, "").titles(), ", ")
			slices.Sort(found)
			want := strings.Join(all, ", ")
			if words == "2" {
				want = "" // it is in the bin
			}
			if got := strings.Join(found, ", "); got != want {
				t.Errorf("%s finds %q with %s, want %q", who, got, words, want)
			}
		}
	}
	as("gone").want("GET", inside+dbtest.One+"/search?q=secret", "", 404, "")
	as("other").want("GET", inside+dbtest.One+"/search?q=secret", "", 404, "")
}

func TestSearch(t *testing.T) {
	as, conn := world(t, "http_search")
	add := func(project, title, description, comment string) {
		t.Helper()
		if _, err := conn.Exec(t.Context(), `with made as (insert into tasks (workspace_id, project_id, number, type_id, status_id, title, description, rank, created_by)
				select workspace_id, project_id, (select max(number) + 1 from tasks), type_id, status_id, $2, $3, 'X', created_by from tasks where id = $1 returning *)
			insert into comments (workspace_id, project_id, task_id, author_id, body) select workspace_id, project_id, id, created_by, $4 from made where $4 <> ''`,
			dbtest.ID("t"+project), title, description, comment); err != nil {
			t.Fatal(err)
		}
	}
	add("open", "Old title pump", "", "")
	add("open", "New title pump", "", "")
	add("open", "Many", "pump pump pump pump pump pump pump pump", "")
	add("look", "Talk", "", "The pump, again")
	add("open", "Red pump, pump-house", "It's <b>loud</b>", "")
	add("open", "Wide", "red paint", "then a pump")
	far := strings.Repeat("wörd 😀 ", 3000)
	add("open", "Far", far+"die Größe der Wärmepumpe 🔧 und List<Ventil> "+far, "")
	add("look", "Blob", "", strings.Repeat("😀", 400)+" valve "+strings.Repeat("z", 1000))
	// Long texts, of which only the piece around the words is looked at.
	rest, mention := strings.Repeat("nothing here ", 1000), "[@](user:"+dbtest.ID("owner")+") "
	add("open", "Whole", "articles "+rest+"modern art hangs", "")
	add("open", "Mentioned", mention+rest+"the user zebra", "")
	add("open", "Cut", "lemon "+strings.Repeat("a", 2944)+" lemon lime is "+mention+rest, "") // the first 3,000 characters end in the mention
	add("open", "Joined", rest+"max_connections", "")
	add("open", "Together", "release "+rest+"release_plan of may", "")
	add("open", "Told", "", "[@](user:"+dbtest.ID("owner")+") wrote sieve")
	member := as("member")
	open, look := "&project_id="+dbtest.ID("open"), "&project_id="+dbtest.ID("look")
	for _, c := range []struct{ words, filters, want string }{
		{"title pump", "", "New title pump, Old title pump"},
		{"PUMP", "", "Red pump, pump-house, New title pump, Old title pump, Many, Wide, Talk"}, // title, description, comment
		{"pump", look, "Talk"},
		{"pu", look, "Talk"},
		{"p", "", ""}, // one letter is a whole word
		{"pum again", "", ""},
		{`"red pump"`, "", "Red pump, pump-house"},
		{`"pump red"`, "", ""},
		{`“red pump”`, "", "Red pump, pump-house"},
		{`"red pum"`, "", ""},
		{`"red pum`, "", "Red pump, pump-house"},
		{"red & pump", "", "Red pump, pump-house"}, // not the one with one word in the description and one in a comment
		{"it's", "", "Red pump, pump-house"},
		{"pump", "&status_category=done", ""},
		{"pump", "&status_category=todo" + look, "Talk"},
		{"pump", "&assignee_id=" + dbtest.ID("member"), ""},
	} {
		if got := searchFor(t, member, c.words, c.filters).titles(); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.words, c.filters, got, c.want)
		}
	}

	// A key, an old one, and a number, which can mean several tasks.
	key := value[string](t, conn, "select key from projects where id = $1", dbtest.ID("open"))
	alias := value[string](t, conn, "select alias from task_aliases where task_id = $1", dbtest.ID("topen"))
	for _, c := range []struct{ words, filters, meant, first string }{
		{key + "-1", "", key + "-1", "secret plan open"},
		{" " + strings.ToLower(alias) + " ", "", key + "-1", "secret plan open"},
		{"1", "", "", "secret plan "},
		{"1", open, key + "-1", "secret plan open"},
		{key + "-1", look, "", ""},
		{key + "-999", "", "", ""},
	} {
		s := searchFor(t, member, c.words, c.filters)
		if s.Meant != c.meant || !strings.HasPrefix(s.titles(), c.first) || c.first == "" && len(s.Items) > 0 {
			t.Errorf("%s %s means %q and finds %q", c.words, c.filters, s.Meant, s.titles())
		}
	}

	for name, words := range map[string]string{"nothing": "", "stop signs": ".,;:!?&|()<>*'\\", "spaces": "    ", "no space": strings.Repeat("x", 200), "one mark": `"`,
		"open marks": `"never "" here`, "NUL": "\x00", "NUL inside": "no\x00where", "no UTF-8": "\xff\xfe", "operators": `a:* & !b <-> (c | 'd\`, "emoji": "😀😀", "zero": "0", "large": "99999999999"} {
		if s := searchFor(t, as("pcon"), words, ""); len(s.Items) > 0 || s.Meant != "" {
			t.Errorf("%s finds %q", name, s.titles())
		}
	}
	for query, part := range map[string]string{"q=1+2+3+4+5+6+7+8+9": `"field":"q","code":"too_many"`, "q=" + strings.Repeat("x", 201): `"field":"q"`,
		"q=pump&status_category=open": `"field":"status_category"`, "q=pump&project_id=x": `"field":"project_id"`} {
		as("pcon").want("GET", inside+dbtest.One+"/search?"+query, "", 422, part)
	}

	// The passages, and where the words stand in them.
	for _, c := range []struct{ words, title, passage, marked string }{
		{"größe wärmep", "", "die Größe der Wärmepumpe 🔧 und List<Ventil>", "Größe Wärmepumpe"},
		{"valve", "", "valve z", "valve"},
		{"sieve", "", "wrote sieve", "sieve"},
		{"art hangs", "", "modern art hangs", "art hangs"},
		{"user zebra", "", "the user zebra", "user zebra"},
		{"lime lemon", "", "lemon lime is @", "lemon lemon lime"},
		{"connections", "", "max_connections", "connections"},
		{"release plan", "", "release_plan of may", "release plan"},
		{"red pump-house", "Red pump pump house", "It's <b>loud</b>", ""},
		{"loud pump", "pump pump", "It's <b>loud</b", "loud"},
	} {
		s := searchFor(t, member, c.words, "")
		if len(s.Items) != 1 {
			t.Errorf("%s finds %q", c.words, s.titles())
			continue
		}
		cut := func(text string, marks []Mark) string {
			var all []string
			for _, m := range marks {
				all = append(all, string(utf16.Decode(utf16.Encode([]rune(text))[m.Start:m.End])))
			}
			return strings.Join(all, " ")
		}
		hit := s.Items[0]
		if strings.Contains(hit.Passage, "(user:") {
			t.Errorf("%s shows half of a mention: %q", c.words, hit.Passage)
		}
		title := cut(hit.Title, hit.TitleMarks)
		if title != c.title || cut(hit.Passage, hit.PassageMarks) != c.marked || !strings.Contains(hit.Passage, c.passage) || len([]rune(hit.Passage)) > longestPassage {
			t.Errorf("%s: %q with %v, and %q with %v", c.words, hit.Title, hit.TitleMarks, hit.Passage, hit.PassageMarks)
		}
	}

	// A common word. The filter finds the one that is older and worse than all others.
	add("look", "Rare", "", "common")
	if _, err := conn.Exec(t.Context(), `insert into tasks (workspace_id, project_id, number, type_id, status_id, title, rank, created_by)
		select workspace_id, project_id, 1000 + n, type_id, status_id, 'common', 'X', created_by from tasks, generate_series(1, 2001) n where id = $1`, dbtest.ID("topen")); err != nil {
		t.Fatal(err)
	}
	if s := searchFor(t, as("pman"), "common", ""); len(s.Items) != 50 || !s.OnlyNewest || !strings.HasSuffix(s.Items[0].Key, "-3001") {
		t.Errorf("%d hits, only the newest: %t", len(s.Items), s.OnlyNewest)
	}
	if s := searchFor(t, as("pman"), "common", look); s.titles() != "Rare" || s.OnlyNewest || s.Items[0].CommentID == "" {
		t.Errorf("with a filter: %q, only the newest: %t", s.titles(), s.OnlyNewest)
	}
}

func TestSearchIsLimited(t *testing.T) {
	as, conn := world(t, "http_search_limits")
	path := inside + dbtest.One + "/search?q=secret"
	tx, err := conn.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), "lock table comments in access exclusive mode"); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	as("guest").want("GET", path, "", 503, `"code":"busy"`)
	if took := time.Since(start); took < 2*time.Second || took > 4500*time.Millisecond {
		t.Errorf("a search gives up after %v, want 3 seconds", took)
	}
	// However many one person sends, the others can work.
	var all sync.WaitGroup
	for range 24 {
		all.Go(func() { as("pman").send("GET", path, "") })
	}
	time.Sleep(500 * time.Millisecond)
	start = time.Now()
	as("member").want("GET", inside+dbtest.One, "", 200, "")
	if took := time.Since(start); took > time.Second {
		t.Errorf("somebody else waits %v", took)
	}
	if err := tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	all.Wait()
	member := as("member")
	// Long texts full of the word.
	if _, err := conn.Exec(t.Context(), `insert into tasks (workspace_id, project_id, number, type_id, status_id, title, description, rank, created_by)
		select workspace_id, project_id, 1000 + n, type_id, status_id, 'Long', repeat('aa ', 33333), 'X', created_by from tasks, generate_series(1, 50) n where id = $1`, dbtest.ID("topen")); err != nil {
		t.Fatal(err)
	}
	start = time.Now()
	found := searchFor(t, as("owner"), "aa", "")
	t.Logf("50 long texts: %v", time.Since(start))
	if took := time.Since(start); len(found.Items) != 50 || len(found.Items[49].PassageMarks) == 0 || took > 2*time.Second {
		t.Errorf("%d long texts after %v", len(found.Items), took)
	}
	for n := range 60 {
		member.want("GET", fmt.Sprint(path, n), "", 200, "")
	}
	member.want("GET", path, "", 429, `"code":"too_many_requests"`)
	member.want("GET", inside+dbtest.One, "", 200, "")
	as("guest").want("GET", path, "", 200, "")
}

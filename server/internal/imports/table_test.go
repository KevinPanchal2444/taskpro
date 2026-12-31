package imports

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
)

var (
	ann = uuid.MustParse("0198f3c1-0000-7000-8000-00000000000a")
	bob = uuid.MustParse("0198f3c1-0000-7000-8000-00000000000b")
	two = here{people: []gen.PeopleForImportRow{{ID: ann, Name: "Ann Lee", Email: "ann@x.test", IsFull: true}, {ID: bob, Name: "Bob Ray", Email: "bob@x.test", IsFull: true}}}
)

func open(t *testing.T, name string, o Options) (*CSV, Found) {
	t.Helper()
	content, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	c, found, err := openCSV(content, o, Mapping{}, two, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c, found
}

func (c *CSV) all(t *testing.T) ([]Outline, []Item) {
	t.Helper()
	outline, err := c.outline(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, o := range outline {
		ids = append(ids, o.ID)
	}
	items, err := c.items(t.Context(), ids)
	if err != nil {
		t.Fatal(err)
	}
	return outline, items
}

func said3(at *time.Time) string {
	if at == nil {
		return ""
	}
	return at.Format("2006-01-02 15:04")
}

// The columns of Trello and Asana are those that others describe; no file here comes from the programs themselves.
func TestTablesOfOthers(t *testing.T) {
	for _, c := range []struct {
		file, charset, separator, dates string
		columns                         string
		statuses, people, priorities    string // from=to
		second                          string // of the second task: title|status|done|assignee|due|labels
	}{
		{"trello.csv", "utf-8", "comma", "ymd", "id title  description labels assignee due         status    start completed",
			"Doing=in_progress Done=done Ideas=backlog", "ann@x.test=Ann Bob Ray=Bob Zoë Unknown=", "", "Order valves|Done|true|||"},
		{"asana.csv", "utf-8", "comma", "ymd", "id created completed  title status  assignee start due labels description  parent   ",
			"To do=todo", "ann@x.test=Ann bob@x.test=Bob", "", "Write the text|To do|true|bob@x.test|2027-01-08 00:00|"},
		{"excel-de.csv", "windows-1252", "semicolon", "dmy", "id title description status priority assignee due ",
			"In Arbeit=in_progress Erledigt=done Offen=todo", "Ann Lee=Ann Jörg Müller=", "Hoch=3 Niedrig=1 Mittel=2", "Ventil bestellen|Erledigt|false|Jörg Müller|2027-01-05 00:00|"},
		{"excel-fr.csv", "windows-1252", "semicolon", "dmy", "id title description status priority assignee due",
			"En cours=in_progress Terminé=done", "Ann Lee=Ann", "Élevée=3 Basse=1", "Commander l’œillet|Terminé|false||2027-01-05 00:00|"},
		{"excel-en.csv", "utf-16le", "tab", "mdy", "id title status priority assignee due",
			"In progress=in_progress Done=done", "Ann Lee=Ann", "High=3 Low=1", "Order the valve|Done|false||2027-01-05 00:00|"},
	} {
		table, _ := open(t, c.file, Options{})
		o, m := table.settings()
		if o.Charset != c.charset || o.Separator != c.separator || o.Dates != c.dates || strings.Join(o.Columns, " ") != c.columns {
			t.Errorf("%s: %+v\n%q", c.file, o.Format, strings.Join(o.Columns, " "))
		}
		var statuses, people, priorities []string
		for _, s := range m.Statuses {
			statuses = append(statuses, s.From+"="+s.Category)
		}
		for _, p := range m.People {
			who := ""
			for _, there := range two.people {
				if p.User != nil && there.ID == *p.User {
					who = there.Name[:3]
				}
			}
			people = append(people, p.From+"="+who)
		}
		for _, p := range m.Priorities {
			priorities = append(priorities, p.From+"="+string(rune('0'+p.To)))
		}
		if strings.Join(statuses, " ") != c.statuses || strings.Join(people, " ") != c.people || strings.Join(priorities, " ") != c.priorities {
			t.Errorf("%s:\n%v\n%v\n%v", c.file, statuses, people, priorities)
		}
		_, items := table.all(t)
		s := items[1]
		if got := strings.Join([]string{s.Title, s.Status, map[bool]string{true: "true", false: "false"}[s.IsDone], s.Assignee, said3(s.Due), strings.Join(s.Labels, ",")}, "|"); got != c.second {
			t.Errorf("%s: %s", c.file, got)
		}
	}

	trello, _ := open(t, "trello.csv", Options{})
	_, items := trello.all(t)
	if i := items[0]; i.Title != "Replace the filter, both sides" || i.Description != "First line\n\n* **Second** line with \"quotes\"" || strings.Join(i.Labels, "|") != "Bug|Water" ||
		len(i.Problems) != 1 || i.Problems[0].Code != "several_people" || i.Problems[0].Value != "Bob Ray" || i.Line != 0 && i.Line != 2 {
		t.Errorf("%+v", i)
	}
	asana, _ := open(t, "asana.csv", Options{})
	outline, _ := asana.all(t)
	if outline[1].Parent != "1205550000000001" || outline[2].Parent != "1205550000000002" {
		t.Errorf("parents are found by their title: %+v", outline)
	}
}

func TestDates(t *testing.T) {
	for _, c := range []struct {
		values, order string
		sure          bool
	}{
		{"2026-12-31", "ymd", true}, {"1/2/2027|31/1/2027", "dmy", true}, {"1/2/2027|1/31/2027", "mdy", true}, {"1.2.2027", "dmy", true}, {"1/2/2027", "dmy", false}, {"", "ymd", true}, {"soon", "ymd", true},
	} {
		if order, sure := findDates(strings.Split(c.values, "|")); order != c.order || sure != c.sure {
			t.Errorf("%s: %s %v", c.values, order, sure)
		}
	}
	for value, want := range map[string]string{
		"2026-12-31": "2026-12-31 00:00", "31.12.2026": "2026-12-31 00:00", "31.12.26 8:05": "2026-12-31 08:05", "1. 2. 2027": "2027-02-01 00:00", "2027-03-01T22:00:00.000Z": "2027-03-01 22:00",
		"2027-03-01T23:30:00+02:00": "2027-03-01 21:30", "01/02/2027 3:04 PM": "2027-02-01 15:04", "31.02.2027": "", "0000-01-01": "", "31.12": "", "2027-13-01": "", "2027-01-01 late": "", "1/2/3/4": "",
	} {
		got := ""
		if at, ok := readDate(value, "dmy"); ok {
			got = said3(&at)
		}
		if got != want {
			t.Errorf("%s: %q, want %q", value, got, want)
		}
	}
	if at, ok := readDate("12/31/2026", "mdy"); !ok || said3(&at) != "2026-12-31 00:00" {
		t.Error(at, ok)
	}
}

func TestTablesThatCannotBeRead(t *testing.T) {
	for content, want := range map[string]error{
		"":          errNoTable,
		" \n ,, \n": errNoTable,
		"id,title\n" + strings.Repeat("1,x\n", MostRows+1): errTooManyRows,
		strings.Repeat("a,", mostColumns) + "a\n":          errTooManyColumns,
	} {
		if _, _, err := openCSV([]byte(content), Options{}, Mapping{}, two, nil); err != want {
			t.Errorf("%.20q: %v", content, err)
		}
	}
	// Broken quotes, rows that are too long or too short, and signs that the database cannot store.
	c, _, err := openCSV([]byte("title;due\nA \"quoted\" word;x;y;z\nShort\n\x00Zero\x00;\n;\nShort\n"), Options{}, Mapping{}, two, nil)
	if err != nil {
		t.Fatal(err)
	}
	outline, items := c.all(t)
	var ids []string
	for _, o := range outline {
		ids = append(ids, o.ID)
	}
	if got := strings.Join(ids, "|"); got != "= A \"quoted\" word|= Short|= Zero|= Short #2" || items[0].Problems[0].Code != "no_date" {
		t.Errorf("%q %+v", got, items[0].Problems)
	}
}

func TestArrange(t *testing.T) {
	o := func(id, parent, project string) Outline { return Outline{ID: id, Parent: parent, Project: project} }
	sorted, linked, problems := arrange([]Outline{o("5", "4", ""), o("6", "5", ""), o("4", "3", ""), o("3", "2", ""), o("2", "1", ""), o("1", "", ""),
		o("a", "b", ""), o("b", "a", ""), o("self", "self", ""), o("lost", "nobody", ""), o("far", "1", "other")})
	at, parents := map[string]int{}, map[string]string{}
	for i, s := range sorted {
		at[s.ID], parents[s.ID] = i, s.Parent
	}
	for _, s := range sorted {
		if s.Parent != "" && at[s.Parent] > at[s.ID] {
			t.Errorf("%s comes before its parent %s", s.ID, s.Parent)
		}
	}
	if len(sorted) != 11 || parents["5"] != "" || parents["6"] != "5" || parents["4"] != "3" || linked["5"] != "4" || linked["far"] != "1" || len(linked) != 2 {
		t.Errorf("%v %v", parents, linked)
	}
	if parents["a"] != "" && parents["b"] != "" || parents["self"] != "" || problems["self"][0].Code != "parent_loop" || problems["lost"][0].Code != "no_parent" || problems["5"][0].Code != "too_deep" {
		t.Errorf("%v %v", parents, problems)
	}
}

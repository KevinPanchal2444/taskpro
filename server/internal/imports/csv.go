package imports

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
)

// columnNames are the names that programs give to their columns, in some languages, in small letters. The first column
// that fits gets the meaning, in this order.
var columnNames = []struct{ is, names string }{
	{"id", "card id|task id|id|issue key|key|issue id|nr|nr.|no.|number|nummer|numéro|número|schlüssel|vorgangsschlüssel|identifiant"},
	{"title", "card name|name|title|summary|task|task name|subject|titel|aufgabe|betreff|zusammenfassung|bezeichnung|titre|nom|tâche|résumé|título|titulo|tarea|nombre|titolo|attività|tarefa|onderwerp|taak|tytuł|zadanie|název|úkol"},
	{"description", "card description|description|notes|details|beschreibung|notizen|bemerkung|notiz|remarques|descripción|notas|descrizione|note|descrição|omschrijving|opis|popis"},
	{"status", "list name|section/column|status|state|column|list|section|bucket|zustand|spalte|liste|statut|état|estado|stato|stan|stav"},
	{"type", "issue type|type|task type|typ|art|vorgangstyp|tipo|soort"},
	{"priority", "priority|priorität|prio|priorité|prioridad|priorità|prioridade|prioriteit|priorytet|priorita"},
	{"assignee", "assignee email|members|assignee|assigned to|owner|responsible|zugewiesen an|zuständig|bearbeiter|verantwortlich|verantwortliche|responsable|assigné à|attribué à|asignado a|assegnatario|responsabile|atribuído a|toegewezen aan|osoba|řešitel"},
	{"author", "reporter|created by|creator|author|autor|ersteller|erstellt von|créé par|auteur|creado por|creato da|criado por"},
	{"labels", "labels|tags|label|categories|category|kategorie|kategorien|schlagworte|étiquettes|catégorie|etiquetas|categoría|etichette|categoria|štítky|etykiety"},
	{"parent", "parent task|parent|parent id|parent key|parent issue|übergeordnete aufgabe|tâche parente|tarea principal"},
	{"start", "start date|start|begin|beginn|startdatum|anfang|date de début|début|fecha de inicio|inicio|data di inizio|inizio|data de início|begindatum"},
	{"due", "due date|due|deadline|end date|fällig|fällig am|fälligkeitsdatum|fälligkeit|termin|frist|date d'échéance|échéance|date limite|fecha de vencimiento|vencimiento|fecha límite|scadenza|data de vencimento|prazo|vervaldatum|termín"},
	{"created", "created at|created|created date|creation date|date created|erstellt|erstellt am|erstelldatum|créé le|date de création|fecha de creación|creado|creato il|criado em|aangemaakt"},
	{"completed", "completed at|completed|due complete|resolved|completion date|erledigt am|abgeschlossen am|erledigt|terminé le|terminé|completado|completato|concluído"},
}

func suggestColumns(names []string, h here) []string {
	columns := make([]string, len(names))
	for _, meaning := range columnNames {
	all:
		for _, name := range strings.Split(meaning.names, "|") {
			for i, column := range names {
				if columns[i] == "" && strings.ToLower(column) == name {
					columns[i] = meaning.is
					break all
				}
			}
		}
	}
	for i, name := range names {
		for _, f := range h.fields {
			if columns[i] == "" && f.ArchivedAt == nil && same(f.Name, name) {
				columns[i] = "field:" + f.ID.String()
			}
		}
	}
	return columns
}

// CSV is a table as a source of tasks.
type CSV struct {
	*table
	options Options
	mapping Mapping
	at      map[string]int // column of each meaning
	kinds   map[int]string // of the extra fields that are made for a column
	ids     map[string]int // row of each id
	seed    []byte
}

// openCSV reads a table and completes what somebody has chosen for it.
func openCSV(content []byte, o Options, m Mapping, h here, statuses []gen.StatusesOfRow) (*CSV, Found, error) {
	t, err := readTable(content, o.Format)
	if err != nil {
		return nil, Found{}, err
	}
	if len(o.Columns) != len(t.columns) {
		o.Columns = suggestColumns(t.columns, h)
	}
	c := &CSV{table: t, options: o, at: map[string]int{}, kinds: map[int]string{}, ids: map[string]int{}}
	for i, is := range o.Columns {
		if is != "" && is != "new" {
			if _, twice := c.at[is]; twice {
				o.Columns[i] = ""
				continue
			}
			c.at[is] = i
		}
	}
	found := Found{Columns: t.columns, Tasks: len(t.rows)}
	for _, row := range t.rows[:min(len(t.rows), previewedRows)] {
		cells := make([]string, len(t.columns))
		for i := range cells {
			cells[i] = short(row.cell(i))
		}
		found.Rows = append(found.Rows, cells)
	}
	if t.Dates == "" {
		var dates []string
		for _, is := range []string{"start", "due", "created", "completed"} {
			dates = append(dates, c.column(is)...)
		}
		var sure bool
		t.Dates, sure = findDates(dates)
		found.DatesUnsure = !sure
	}
	c.options.Format = t.Format
	for i, is := range o.Columns {
		if is == "new" {
			c.kinds[i] = c.kindOf(i)
		}
	}

	if len(m.Projects) != 1 {
		m.Projects = []IntoProject{{}}
	}
	m.Projects[0].From = ""
	m.intoStatus(m.Projects[0], c.values("status", false), statuses)
	var people []foundPerson
	for _, is := range []string{"assignee", "author"} {
		for _, name := range c.values(is, is == "assignee") {
			if !slices.ContainsFunc(people, func(p foundPerson) bool { return p.from == name }) {
				people = append(people, foundPerson{from: name})
			}
		}
	}
	m.intoPeople(people, h)
	m.intoPriorities(c.values("priority", false))
	c.mapping = m
	if c.seed, err = json.Marshal([]any{c.options, m}); err != nil {
		return nil, found, err
	}
	c.name()
	return c, found, nil
}

// column gives the cells below a name that are not empty.
func (c *CSV) column(is string) []string {
	i, ok := c.at[is]
	if !ok {
		return nil
	}
	var all []string
	for _, row := range c.rows {
		if value := strings.TrimSpace(row.cell(i)); value != "" {
			all = append(all, value)
		}
	}
	return all
}

const mostValues = 5000 // that somebody can assign

// values gives each different value once, in the order in which they come.
func (c *CSV) values(is string, isList bool) []string {
	var all []string
	seen := map[string]bool{}
	for _, cell := range c.column(is) {
		parts := []string{cell}
		if isList {
			parts = split(cell)
		}
		for _, value := range parts {
			if !seen[value] && len(all) < mostValues {
				seen[value] = true
				all = append(all, value)
			}
		}
	}
	return all
}

func (c *CSV) kindOf(column int) string {
	numbers, days := true, true
	var dates []string
	any := false
	for _, row := range c.rows {
		value := strings.TrimSpace(row.cell(column))
		if value == "" {
			continue
		}
		any = true
		_, isNumber := readNumber(value)
		numbers = numbers && isNumber
		days = days && day.MatchString(value)
		dates = append(dates, value)
	}
	switch _, sure := findDates(dates); {
	case any && numbers:
		return "number"
	case any && days && sure:
		return "date"
	}
	return "text"
}

var (
	plainNumber = regexp.MustCompile(`^-?\d{1,15}(\.\d+)?$`)
	commaNumber = regexp.MustCompile(`^-?\d{1,15},\d+$`)
)

// readNumber takes 1.5 and 1,5. Whatever could mean two things is no number.
func readNumber(value string) (float64, bool) {
	if commaNumber.MatchString(value) {
		value = strings.Replace(value, ",", ".", 1)
	}
	if !plainNumber.MatchString(value) || len(strings.TrimLeft(value, "-0")) > 16 {
		return 0, false
	}
	n, err := strconv.ParseFloat(value, 64)
	return n, err == nil
}

// split takes a list apart. Trello writes the colour behind each label.
var colour = regexp.MustCompile(` \((?:green|yellow|orange|red|purple|blue|sky|lime|pink|black|none)(?:_(?:dark|light))?\)$`)

func split(cell string) []string {
	var all []string
	for _, part := range strings.FieldsFunc(cell, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
		if part = colour.ReplaceAllString(strings.TrimSpace(part), ""); part != "" && !slices.Contains(all, part) {
			all = append(all, part)
		}
	}
	return all
}

// name gives every row an id. Without a column for it the title is one, so that a second import finds the tasks again.
func (c *CSV) name() {
	id, hasID := c.at["id"]
	title, hasTitle := c.at["title"]
	next := map[string]int{} // the number for another task with this title
	for i, row := range c.rows {
		name := ""
		if hasID {
			name = strings.TrimSpace(row.cell(id))
		}
		if name == "" && hasTitle {
			name = "= " + strings.TrimSpace(row.cell(title))
			if _, taken := c.ids[name]; taken || name == "= " {
				for n := max(2, next[name]); ; n++ {
					if _, taken := c.ids[fmt.Sprintf("%s #%d", name, n)]; !taken {
						next[name] = n + 1
						name = fmt.Sprintf("%s #%d", name, n)
						break
					}
				}
			}
		}
		if _, twice := c.ids[name]; name != "" && !twice {
			c.ids[name] = i
		}
	}
}

func (c *CSV) settings() (Options, Mapping) { return c.options, c.mapping }

func (c *CSV) fields() []Field {
	var all []Field
	for i, is := range c.options.Columns {
		if id, ok := strings.CutPrefix(is, "field:"); ok {
			all = append(all, Field{Key: is, ID: id})
		} else if is == "new" {
			all = append(all, Field{Key: strconv.Itoa(i), Name: c.columns[i], Kind: c.kinds[i]})
		}
	}
	return all
}

func (c *CSV) outline(context.Context) ([]Outline, error) {
	names := make([]string, len(c.rows))
	for name, i := range c.ids {
		names[i] = name
	}
	titles := map[string][]string{} // ids of the tasks that are called so
	if at, ok := c.at["title"]; ok {
		for i, row := range c.rows {
			title := strings.TrimSpace(row.cell(at))
			titles[title] = append(titles[title], names[i])
		}
	}
	all := make([]Outline, len(c.rows))
	for i, row := range c.rows {
		hash := sha256.Sum256(append([]byte(strings.Join(row.cells, "\x00")), c.seed...))
		all[i] = Outline{ID: names[i], Line: row.number, Stamp: hex.EncodeToString(hash[:16])}
		if all[i].ID == "" {
			if all[i].Fault = "twice"; strings.TrimSpace(row.cell(c.where("id"))) == "" {
				all[i].Fault = "no_title"
			}
			continue
		}
		parent := strings.TrimSpace(row.cell(c.where("parent")))
		if parent == "" {
			continue
		}
		if _, ok := c.ids[parent]; !ok {
			if found := titles[parent]; len(found) == 1 {
				parent = found[0]
			} else {
				all[i].LostParent = parent
				continue
			}
		}
		all[i].Parent = parent
	}
	return all, nil
}

func (c *CSV) where(is string) int {
	if i, ok := c.at[is]; ok {
		return i
	}
	return -1
}

func (c *CSV) items(_ context.Context, ids []string) ([]Item, error) {
	all := make([]Item, 0, len(ids))
	for _, id := range ids {
		row, ok := c.ids[id]
		if !ok {
			continue
		}
		all = append(all, c.item(id, c.rows[row]))
	}
	return all, nil
}

func (c *CSV) item(id string, row line) Item {
	cell := func(is string) string { return strings.TrimSpace(row.cell(c.where(is))) }
	i := Item{Outline: Outline{ID: id, Line: row.number}, Title: strings.Join(strings.Fields(cell("title")), " "), Description: row.cell(c.where("description")),
		Status: cell("status"), Type: cell("type"), Priority: cell("priority"), Author: cell("author"), Labels: split(row.cell(c.where("labels"))), Custom: map[string]any{}}
	if people := split(cell("assignee")); len(people) > 0 {
		i.Assignee = people[0]
		if len(people) > 1 {
			i.tell("assignee", "several_people", strings.Join(people[1:], ", "))
		}
	}
	for _, d := range []struct {
		is string
		to **time.Time
	}{{"start", &i.Start}, {"due", &i.Due}, {"created", &i.Created}} {
		if value := cell(d.is); value != "" {
			if at, ok := readDate(value, c.Dates); ok {
				*d.to = &at
			} else {
				i.tell(d.is, "no_date", value)
			}
		}
	}
	switch value := cell("completed"); strings.ToLower(value) {
	case "", "false", "no", "0", "nein", "non", "falsch", "faux", "falso", "nee", "nie", "ne":
	default:
		i.IsDone = true
		if at, ok := readDate(value, c.Dates); ok {
			i.Completed = &at
		}
	}
	for column, is := range c.options.Columns {
		value := strings.TrimSpace(row.cell(column))
		if value == "" {
			continue
		}
		if strings.HasPrefix(is, "field:") {
			i.Custom[is] = value
		} else if is == "new" {
			i.Custom[strconv.Itoa(column)] = value
		}
	}
	return i
}

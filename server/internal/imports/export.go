package imports

import (
	"archive/zip"
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/exports"
	"github.com/KevinPanchal2444/taskpro/server/internal/projects"
	"github.com/KevinPanchal2444/taskpro/server/internal/storage"
	"github.com/KevinPanchal2444/taskpro/server/internal/workspaces"
)

// Whoever sends an archive can have prepared it. What it says about itself is checked before anything is unpacked, and the
// names in it are never used as places on the disk.
const (
	LargestExport   = 20e9 // bytes, packed and unpacked
	mostEntries     = 100_000
	mostUnpacking   = 200 // times the packed size
	alwaysUnpacked  = 100e6
	largestList     = 20e6 // bytes of the list of the entries
	largestAbout    = 32e6
	longestLine     = 8 << 20
	mostExported    = 200_000 // tasks
	projectsAtOnce  = 200
	mostProjects    = 5000
	mostFields      = 2000
	mostParts       = 500_000 // of workspace.json, see partsOf
	mostPartsOfTask = 50_000
	sizeOfPart      = 200       // bytes in memory, at most
	mostLinks       = 1_000_000 // of all tasks
	mostOldKeys     = 100       // of a task
	leastAhead      = 64 << 10  // bytes, after a jump; the more is read in a row, the more is read ahead
	mostAhead       = 1 << 20
	noExport        = Failure("no_export")
	exportTooLarge  = Failure("export_too_large")
	exportIsNewer   = Failure("export_newer")
	usualPriorities = 4
)

// exported is an export of this product as a source.
type exported struct {
	content  *remote
	files    map[string]*zip.File // by the id of the file
	parts    map[string]*zip.File
	about    exports.About
	options  Options
	mapping  Mapping
	names    map[uuid.UUID]string // of types, statuses and labels
	choices  map[uuid.UUID][]workspaces.Option
	chosen   map[uuid.UUID]map[string]string // the names of these options by their ids
	people   map[string]IntoPerson
	begin    func() (*storage.Upload, error)
	hasRoom  func(int64) bool
	seed     uuid.UUID // the import; it makes the ids of its files
	tasks    *storage.Upload
	comments *storage.Upload
	at, said map[string]span
	sizes    map[string]int64  // of a task in memory, beside its texts
	back     map[string][]Link // to a task, from others. Of two linked tasks the later one brings the link
}

// span is a piece of an unpacked part.
type span struct{ from, to int64 }

// openExport looks into an archive, and completes what somebody has chosen for it.
func (s *Service) openExport(ctx context.Context, id uuid.UUID, key *string, o Options, m Mapping, h here, statuses map[string][]gen.StatusesOfRow, isTaken func(string) (bool, error)) (*exported, Found, error) {
	if key == nil {
		return nil, Found{}, Failure("content_missing")
	}
	info, err := s.Files.Head(ctx, *key)
	if errors.Is(err, storage.ErrMissing) {
		return nil, Found{}, Failure("content_missing")
	}
	if err != nil {
		return nil, Found{}, err
	}
	e := &exported{content: &remote{ctx: ctx, store: s.Files, key: *key, size: info.Bytes, left: largestList}, files: map[string]*zip.File{}, parts: map[string]*zip.File{},
		names: map[uuid.UUID]string{}, choices: map[uuid.UUID][]workspaces.Option{}, chosen: map[uuid.UUID]map[string]string{}, people: map[string]IntoPerson{}, begin: s.Files.Begin, hasRoom: s.HasRoom, seed: id}
	if err := e.look(); err != nil {
		return nil, Found{}, err
	}
	found, err := e.configure(o, m, h, statuses, isTaken)
	return e, found, err
}

// look reads what the archive says about itself.
func (e *exported) look() error {
	z, err := zip.NewReader(e.content, e.content.size)
	switch {
	case e.content.fault != nil:
		return e.content.fault
	case e.content.left < 0:
		return exportTooLarge
	case err != nil:
		return noExport
	}
	e.content.left = -1 // from here on each part has its own limit
	if len(z.File) > mostEntries {
		return exportTooLarge
	}
	total := uint64(0)
	for _, f := range z.File {
		if f.UncompressedSize64 > LargestExport || total+f.UncompressedSize64 > LargestExport {
			return exportTooLarge
		}
		total += f.UncompressedSize64
		name, isFile := strings.CutPrefix(f.Name, exports.FilesFolder)
		if !isFile {
			if e.parts[f.Name] != nil || !slices.Contains([]string{exports.AboutPart, exports.TasksPart, exports.CommentsPart, exports.TablePart}, f.Name) {
				return noExport
			}
			e.parts[f.Name] = f
			continue
		}
		folder, name, _ := strings.Cut(name, "/")
		id, err := uuid.Parse(folder)
		if err != nil || id.String() != folder || name == "" || strings.ContainsAny(name, `/\`) || e.files[folder] != nil {
			return noExport
		}
		e.files[folder] = f
	}
	if total > alwaysUnpacked && total > mostUnpacking*uint64(e.content.size) { // #nosec G115 -- the size of a file
		return exportTooLarge
	}
	about := e.parts[exports.AboutPart]
	if about == nil || e.parts[exports.TasksPart] == nil || e.parts[exports.CommentsPart] == nil {
		return noExport
	}
	if about.UncompressedSize64 > largestAbout {
		return exportTooLarge
	}
	in, err := about.Open()
	if err != nil {
		return e.unreadable()
	}
	defer in.Close()
	text, err := io.ReadAll(in)
	if err != nil {
		return e.unreadable()
	}
	if partsOf(text) > mostParts {
		return exportTooLarge
	}
	if json.Unmarshal(withoutNUL(text), &e.about) != nil || e.about.Format != exports.Format {
		return noExport
	}
	if e.about.Version > exports.Version {
		return exportIsNewer
	}
	if len(e.about.Projects) > mostProjects || len(e.about.Fields) > mostFields {
		return exportTooLarge
	}
	e.tidy()
	return nil
}

// partsOf counts the values in a JSON text. Three bytes of it, such as "{},", can become hundreds in memory.
func partsOf(text []byte) (count int) {
	isText := false
	for n := 0; n < len(text); n++ {
		switch c := text[n]; {
		case isText && c == '\\':
			n++
		case c == '"':
			isText = !isText
		case !isText && (c == ',' || c == '{' || c == '['):
			count++
		}
	}
	return count
}

var (
	kinds = []string{"text", "number", "date", "select", "multi_select", "checkbox", "url", "person"}
	icons = strings.Fields("bug lightbulb flag wrench rocket target file-text book-open question shield-check phone truck shopping-cart paint-brush flask check star chat-circle warning lock-simple gear users-three envelope-simple calendar-blank") // as in http/labels.go
)

// tidy leaves out the colours, icons and kinds that do not exist here, and reads the options of the fields.
func (e *exported) tidy() {
	known := func(what *string, all []string) {
		if !slices.Contains(all, *what) {
			*what = ""
		}
	}
	for n := range e.about.Types {
		known(&e.about.Types[n].Color, colours)
		known(&e.about.Types[n].Icon, icons)
	}
	for n := range e.about.Labels {
		known(&e.about.Labels[n].Color, colours)
	}
	for _, p := range e.about.Projects {
		for n := range p.Statuses {
			known(&p.Statuses[n].Color, colours)
		}
	}
	e.about.Fields = slices.DeleteFunc(e.about.Fields, func(f exports.Field) bool { return !slices.Contains(kinds, f.Kind) })
	for _, f := range e.about.Fields {
		var all []workspaces.Option
		if json.Unmarshal(f.Options, &all) != nil {
			continue
		}
		all = all[:min(len(all), mostChoices)]
		names := make(map[string]string, len(all))
		for n := range all {
			known(&all[n].Color, colours)
			names[all[n].ID] = all[n].Name
		}
		slices.SortStableFunc(all, func(a, b workspaces.Option) int { // there may be no room for the archived ones
			switch {
			case a.Archived == b.Archived:
				return 0
			case b.Archived:
				return -1
			}
			return 1
		})
		e.choices[f.ID], e.chosen[f.ID] = all, names
	}
}

// unreadable tells a storage that does not answer from an archive that is broken.
func (e *exported) unreadable() error {
	if e.content.fault != nil {
		return e.content.fault
	}
	return noExport
}

func (e *exported) configure(o Options, m Mapping, h here, statuses map[string][]gen.StatusesOfRow, isTaken func(string) (bool, error)) (Found, error) {
	found := Found{NotTaken: []NotTaken{{What: "history"}, {What: "permissions"}}}
	var chosen []string
	seen := map[string]bool{}
	for _, p := range e.about.Projects {
		if len(p.Key) > 10 || seen[p.Key] {
			return found, noExport
		}
		seen[p.Key] = true
		found.Projects = append(found.Projects, FoundProject{Key: p.Key, Name: cut(p.Name, 200), Tasks: p.Tasks, Private: p.Visibility != "workspace"})
		if (len(o.Chosen) == 0 || slices.Contains(o.Chosen, p.Key)) && len(chosen) < projectsAtOnce {
			chosen = append(chosen, p.Key)
			found.Tasks += p.Tasks
		}
	}
	e.options = Options{Chosen: chosen}
	isChosen := func(key string) bool { return slices.Contains(chosen, key) }
	m.Projects = slices.DeleteFunc(m.Projects, func(p IntoProject) bool { return !isChosen(p.From) })
	m.Statuses = slices.DeleteFunc(m.Statuses, func(s IntoStatus) bool { return !isChosen(s.Project) })
	for _, p := range e.about.Projects {
		if !isChosen(p.Key) {
			continue
		}
		at := slices.IndexFunc(m.Projects, func(i IntoProject) bool { return i.From == p.Key })
		if at < 0 {
			key, err := freeKey(p.Key, m.Projects, isTaken)
			if err != nil {
				return found, err
			}
			m.Projects, at = append(m.Projects, IntoProject{From: p.Key, Key: key, Name: cut(p.Name, 120)}), len(m.Projects)
		}
		var names []string
		for _, s := range p.Statuses[:min(len(p.Statuses), 200)] {
			name := cut(s.Name, 500)
			e.names[s.ID] = name
			names = append(names, name)
			if slices.Contains(categories, s.Category) && !slices.ContainsFunc(m.Statuses, func(i IntoStatus) bool { return i.Project == p.Key && i.From == name }) {
				m.Statuses = append(m.Statuses, IntoStatus{Project: p.Key, From: name, Category: s.Category})
			}
		}
		m.intoStatus(m.Projects[at], names, statuses[p.Key])
	}
	for _, n := range slices.Concat(e.about.Types, e.about.Labels) {
		e.names[n.ID] = n.Name
	}
	var people []foundPerson
	for _, p := range e.about.People[:min(len(e.about.People), mostValues)] {
		people = append(people, foundPerson{from: p.ID.String(), name: cut(p.Name, 500), email: p.Email})
	}
	m.intoPeople(people, h)
	for _, p := range m.People {
		e.people[p.From] = p
	}
	m.Priorities = nil
	for n := range int16(usualPriorities) {
		m.Priorities = append(m.Priorities, IntoPriority{From: strconv.Itoa(int(n) + 1), To: n + 1})
	}
	e.mapping = m
	return found, nil
}

// freeKey gives a new project the key of the source, or one that is like it.
func freeKey(from string, others []IntoProject, isTaken func(string) (bool, error)) (string, error) {
	if from == "" || from[0] < 'A' || from[0] > 'Z' {
		return "", nil // somebody has to choose one
	}
	plain := strings.ReplaceAll(from, "_", "")
	key := plain[:min(len(plain), 10)]
	for n := 2; ; n++ {
		if !slices.ContainsFunc(others, func(is IntoProject) bool { return is.Key == key }) && (projects.New{Key: key, Name: "x"}).Check() == nil {
			if taken, err := isTaken(key); err != nil {
				return "", err
			} else if !taken {
				return key, nil
			}
		}
		number := strconv.Itoa(n)
		if n > 9999 {
			return "", nil
		}
		key = from[:min(len(from), 10-len(number), max(1, strings.IndexByte(from+"_", '_')))] + number
	}
}

func (e *exported) settings() (Options, Mapping) { return e.options, e.mapping }

func (e *exported) project(key string) exports.Project {
	at := slices.IndexFunc(e.about.Projects, func(p exports.Project) bool { return p.Key == key })
	if at < 0 {
		return exports.Project{}
	}
	return e.about.Projects[at]
}

// lookOf gives a type or a label the icon and the colour that it had.
func lookOf(all []exports.Named, name string) (icon, colour string) {
	for _, n := range all {
		if same(n.Name, name) {
			return n.Icon, n.Color
		}
	}
	return "", ""
}

func (e *exported) fields() []Field {
	var all []Field
	used := map[uuid.UUID][]string{}
	for _, p := range e.about.Projects {
		if slices.Contains(e.options.Chosen, p.Key) {
			for _, f := range p.Fields {
				used[f] = append(used[f], p.Key)
			}
		}
	}
	for _, f := range e.about.Fields {
		field := Field{Key: f.ID.String(), Name: f.Name, Kind: f.Kind, Colours: map[string]string{}, Projects: used[f.ID]}
		if f.Archived || field.Projects == nil {
			continue
		}
		for _, o := range e.choices[f.ID] {
			field.Options = append(field.Options, o.Name)
			field.Colours[o.Name] = o.Color
		}
		all = append(all, field)
	}
	return all
}

// unpack puts a part where any place in it can be read, and gives each line with where it stands.
func (e *exported) unpack(ctx context.Context, name string, each func(line []byte, at span) error) (*storage.Upload, error) {
	part := e.parts[name]
	if e.hasRoom != nil && !e.hasRoom(int64(part.UncompressedSize64)) { // #nosec G115 -- less than LargestExport
		return nil, Failure("storage_full")
	}
	in, err := part.Open()
	if err != nil {
		return nil, e.unreadable()
	}
	defer in.Close()
	to, err := e.begin()
	if err != nil {
		return nil, err
	}
	out := bufio.NewWriterSize(to, mostAhead)
	lines := bufio.NewScanner(in)
	lines.Buffer(make([]byte, 0, 64<<10), longestLine)
	lines.Split(bufio.ScanLines)
	at := span{}
	for lines.Scan() {
		if err := ctx.Err(); err != nil {
			return to, err
		}
		line := lines.Bytes()
		at.to = at.from + int64(len(line))
		if _, err := out.Write(append(line, '\n')); err != nil {
			return to, err
		}
		if err := each(line[:at.to-at.from], at); err != nil {
			return to, err
		}
		at.from = at.to + 1
	}
	if lines.Err() != nil {
		return to, e.unreadable()
	}
	return to, out.Flush()
}

func (e *exported) outline(ctx context.Context) ([]Outline, error) {
	seed, err := json.Marshal([]any{e.options, e.mapping})
	if err != nil {
		return nil, err
	}
	e.at, e.said, e.back = map[string]span{}, map[string]span{}, map[string][]Link{}
	stamps := map[string][]byte{} // of the comments of a task
	last, hash := "", sha256.New()
	closeLast := func() {
		if last != "" {
			stamps[last] = hash.Sum(nil)[:16]
			hash.Reset()
		}
	}
	e.comments, err = e.unpack(ctx, exports.CommentsPart, func(line []byte, at span) error {
		var c struct {
			Task uuid.UUID `json:"task"`
		}
		if json.Unmarshal(line, &c) != nil {
			return noExport
		}
		task := c.Task.String()
		if task != last {
			closeLast()
			if _, again := e.said[task]; again || len(e.said) >= mostExported {
				return noExport // those of a task stand together
			}
			last, e.said[task] = task, at
		}
		hash.Write(line)
		e.said[task] = span{e.said[task].from, at.to}
		return nil
	})
	closeLast()
	if err != nil {
		return nil, err
	}
	var all []Outline
	ranks, links := map[string]string{}, 0
	e.sizes = map[string]int64{}
	e.tasks, err = e.unpack(ctx, exports.TasksPart, func(line []byte, at span) error {
		var t struct {
			ID      uuid.UUID      `json:"id"`
			Project string         `json:"project"`
			Number  int32          `json:"number"`
			Rank    string         `json:"rank"`
			Parent  *uuid.UUID     `json:"parent"`
			Links   []exports.Link `json:"links"`
		}
		parts := partsOf(line)
		if parts > mostPartsOfTask {
			return exportTooLarge
		}
		if json.Unmarshal(line, &t) != nil {
			return noExport
		}
		if !slices.Contains(e.options.Chosen, t.Project) {
			return nil
		}
		id := t.ID.String()
		if _, twice := e.at[id]; twice || t.ID == uuid.Nil || t.Number < 0 {
			return noExport
		}
		if len(all) >= mostExported {
			return exportTooLarge
		}
		if links += len(t.Links); links > mostLinks {
			return exportTooLarge
		}
		e.at[id], ranks[id], e.sizes[id] = at, t.Rank, int64(parts)*sizeOfPart
		stamp := sha256.Sum256(slices.Concat(seed, line, stamps[id]))
		o := Outline{ID: id, Project: t.Project, Number: t.Number, Name: t.Project + "-" + strconv.Itoa(int(t.Number)), Stamp: hex.EncodeToString(stamp[:16])}
		if t.Parent != nil {
			o.Parent = t.Parent.String()
		}
		for _, l := range t.Links {
			if isLink(l) {
				e.back[l.To.String()] = append(e.back[l.To.String()], Link{Kind: l.Kind + " by", To: id, Name: o.Name})
			}
		}
		all = append(all, o)
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(all, func(a, b Outline) int {
		return cmp.Or(cmp.Compare(a.Project, b.Project), cmp.Compare(ranks[a.ID], ranks[b.ID]), cmp.Compare(a.ID, b.ID))
	})
	return all, nil
}

func (e *exported) Close() error {
	var faults []error
	for _, part := range []*storage.Upload{e.tasks, e.comments} {
		if part != nil {
			faults = append(faults, part.Close())
		}
	}
	return errors.Join(faults...)
}

func (e *exported) items(ctx context.Context, ids []string) ([]Item, error) {
	var all []Item
	held := int64(0)
	for _, id := range ids {
		at, ok := e.at[id]
		if !ok {
			continue
		}
		said := e.said[id]
		size := at.to - at.from + said.to - said.from + e.sizes[id]
		if held += size; held > largestBatch && len(all) > 0 { // the next import, which has less to do, takes it
			held -= size
			continue
		}
		isCut := said.to-said.from > largestComments
		if isCut {
			said.to = said.from + largestComments
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		line, err := piece(e.tasks, at)
		if err != nil {
			return nil, err
		}
		var t exports.Task
		if json.Unmarshal(withoutNUL(line), &t) != nil {
			return nil, noExport
		}
		i := e.item(t)
		comments, err := piece(e.comments, said)
		if err != nil {
			return nil, err
		}
		for line := range bytes.Lines(comments) {
			var c exports.Comment
			if json.Unmarshal(withoutNUL(line), &c) != nil {
				if isCut {
					break // in the middle of this one
				}
				return nil, noExport
			}
			if len(i.Comments) == mostComments {
				isCut = true
				break
			}
			i.Comments = append(i.Comments, Comment{ID: c.ID.String(), Author: cmp.Or(c.ExternalAuthor, c.Author.String()), Body: e.text(c.Body, t.Files), Created: &c.Created, Edited: c.Edited})
		}
		if isCut {
			i.tell("comments", "too_many_comments", "")
		}
		all = append(all, i)
	}
	return all, nil
}

func piece(part io.ReaderAt, at span) ([]byte, error) {
	text := make([]byte, at.to-at.from)
	_, err := io.ReadFull(io.NewSectionReader(part, at.from, at.to-at.from), text)
	return text, err
}

func (e *exported) item(t exports.Task) Item {
	i := Item{Outline: Outline{ID: t.ID.String()}, Key: t.Project + "-" + strconv.Itoa(int(t.Number)), OldKeys: t.OldKeys[:min(len(t.OldKeys), mostOldKeys)], Rank: t.Rank, Title: t.Title, Description: e.text(t.Description, t.Files),
		Status: e.names[t.Status], Type: e.names[t.Type], Author: cmp.Or(t.ExternalAuthor, t.Author.String()), Created: &t.Created, Updated: &t.Updated, Completed: t.Completed,
		Start: readTime(t.Start), Due: readTime(t.Due), Custom: map[string]any{}}
	if t.Priority > 0 {
		i.Priority = strconv.Itoa(int(t.Priority))
	}
	if t.Assignee != nil {
		i.Assignee = t.Assignee.String()
	}
	for _, l := range t.Labels {
		if name := e.names[l]; name != "" {
			i.Labels = append(i.Labels, name)
		}
	}
	for _, l := range t.Links {
		if isLink(l) {
			i.Links = append(i.Links, Link{Kind: l.Kind, To: l.To.String(), Name: l.Key})
		}
	}
	i.Links = append(i.Links, e.back[i.ID]...)
	for _, f := range t.Files {
		file := File{ID: f.ID.String(), Name: f.Name, Author: f.Author.String(), Bytes: f.Bytes, Created: &f.Created, as: e.fileID(f.ID), open: e.file(f.ID)}
		if f.Comment != nil {
			file.Comment = f.Comment.String()
		}
		i.Files = append(i.Files, file)
	}
	custom := map[string]any{}
	_ = json.Unmarshal(t.Custom, &custom) // without extra fields there is nothing to read
	for _, f := range e.about.Fields {
		value, ok := custom[f.ID.String()]
		if ok && f.Archived {
			i.tell(f.Name, "no_field", said(e.value(f, value)))
		} else if ok {
			i.Custom[f.ID.String()] = e.value(f, value)
		}
	}
	return i
}

func isLink(l exports.Link) bool {
	return l.Kind == "blocks" || l.Kind == "relates" || l.Kind == "duplicates"
}

func (e *exported) value(f exports.Field, value any) any {
	name := func(id string) string {
		if is, ok := e.chosen[f.ID][id]; ok {
			return is
		}
		return id
	}
	switch v := value.(type) {
	case bool:
		return strconv.FormatBool(v)
	case string:
		if workspaces.HasOptions(f.Kind) {
			return []string{name(v)}
		}
		return v
	case []any:
		var all []string
		for _, one := range v {
			if id, ok := one.(string); ok {
				all = append(all, name(id))
			}
		}
		return all
	}
	return value // a number
}

// fileID is known before the file is there, because texts name it. It keeps the time of the old one, by which files are sorted.
func (e *exported) fileID(old uuid.UUID) uuid.UUID {
	hash := sha256.Sum256(slices.Concat(e.seed[:], old[:]))
	id := uuid.UUID(hash[:16])
	copy(id[:6], old[:6])
	id[6], id[8] = id[6]&0x0f|0x70, id[8]&0x3f|0x80
	return id
}

func (e *exported) file(id uuid.UUID) func(context.Context) (io.ReadCloser, error) {
	return func(context.Context) (io.ReadCloser, error) {
		f := e.files[id.String()]
		if f == nil {
			return nil, errGone
		}
		in, err := f.Open()
		if err != nil {
			if e.content.fault != nil {
				return nil, e.content.fault
			}
			return nil, errGone
		}
		return in, nil
	}
}

var (
	mentioned = regexp.MustCompile(`\[@\]\(user:([0-9a-f-]{36})\)`)
	fileLink  = regexp.MustCompile(`\]\(file:([0-9a-f-]{36})`)
)

// text lets mentions and pictures name the people and the files that are here.
func (e *exported) text(from string, files []exports.File) string {
	from = mentioned.ReplaceAllStringFunc(from, func(is string) string {
		p, ok := e.people[mentioned.FindStringSubmatch(is)[1]]
		switch {
		case p.User != nil:
			return "[@](user:" + p.User.String() + ")"
		case ok:
			return "@" + escape(p.Name, true)
		}
		return is
	})
	return fileLink.ReplaceAllStringFunc(from, func(is string) string {
		id := fileLink.FindStringSubmatch(is)[1]
		if at := slices.IndexFunc(files, func(f exports.File) bool { return f.ID.String() == id }); at >= 0 {
			return "](file:" + e.fileID(files[at].ID).String()
		}
		return is
	})
}

// remote reads any place of a content in the storage, some of it ahead.
type remote struct {
	ctx   context.Context
	store storage.Store
	key   string
	size  int64
	from  int64
	ahead []byte
	left  int64 // how many bytes may still be read; -1: any number
	fault error
}

func (r *remote) ReadAt(p []byte, at int64) (n int, err error) {
	for n < len(p) {
		if at >= r.size {
			return n, io.EOF
		}
		if at < r.from || at >= r.from+int64(len(r.ahead)) {
			if err := r.load(at); err != nil {
				return n, err
			}
		}
		count := copy(p[n:], r.ahead[at-r.from:])
		n, at = n+count, at+int64(count)
	}
	return n, nil
}

var errListTooLong = errors.New("the list of the entries is too long")

func (r *remote) load(at int64) error {
	length := int64(leastAhead)
	if at == r.from+int64(len(r.ahead)) {
		length = max(length, min(mostAhead, 2*int64(len(r.ahead))))
	}
	length = min(length, r.size-at)
	if r.left >= 0 {
		if r.left -= length; r.left < 0 {
			r.left = -2
			return errListTooLong
		}
	}
	in, err := r.store.GetRange(r.ctx, r.key, at, length)
	if err == nil {
		r.ahead = slices.Grow(r.ahead[:0], int(length))[:length]
		_, err = io.ReadFull(in, r.ahead)
		err = errors.Join(err, in.Close())
	}
	if err != nil {
		r.ahead, r.fault = nil, err
		return err
	}
	r.from = at
	return nil
}

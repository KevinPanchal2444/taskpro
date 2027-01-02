package exports

import (
	"archive/zip"
	"cmp"
	"context"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/storage"
	"github.com/KevinPanchal2444/taskpro/server/internal/workspaces"
)

const atOnce = 200 // tasks, comments or files

// read asks with the rights of the person, which may have changed since the last part.
func (r *run) read(ctx context.Context, fn func(*db.Tx) error) error {
	select {
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-time.After(r.Pause):
	}
	err := r.DB.Read(ctx, r.who, func(tx *db.Tx) error {
		if err := may(ctx, tx, r.kind, r.project); err != nil {
			return err
		}
		return fn(tx)
	})
	if errors.Is(err, access.ErrForbidden) || errors.Is(err, access.ErrHidden) {
		return failure("no_permission")
	}
	return err
}

// write makes the file and gives it to the storage.
func (r *run) write(ctx context.Context) (key string, size int64, err error) {
	if r.kind != "audit" && r.kind != "personal" && r.HasRoom != nil {
		var files int64
		if err := r.read(ctx, func(tx *db.Tx) (err error) {
			files, err = tx.SizeOfFiles(ctx, r.project)
			return err
		}); err != nil {
			return "", 0, err
		}
		if !r.HasRoom(files) {
			return "", 0, failure("storage_full")
		}
	}
	out, err := r.Files.Begin()
	if err != nil {
		return "", 0, err
	}
	defer out.Close()
	if r.kind == "personal" {
		err = r.personal(ctx, out)
	} else {
		z := &zipped{Writer: zip.NewWriter(out), at: time.Now().UTC()}
		if r.kind == "audit" {
			err = r.audit(ctx, z)
		} else {
			err = r.everything(ctx, z)
		}
		err = errors.Join(err, z.Close())
	}
	if err != nil {
		if ctx.Err() != nil {
			err = context.Cause(ctx)
		}
		return "", 0, err
	}
	if size, err = out.Seek(0, io.SeekCurrent); err != nil {
		return "", 0, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return "", 0, err
	}
	return id.String(), size, r.Files.Put(ctx, out, id.String())
}

type zipped struct {
	*zip.Writer
	at time.Time
}

// part begins a part of the file, and so ends the one before. Contents of files are packed already, or not worth the time.
func (z *zipped) part(name string, isPacked bool, at time.Time) (io.Writer, error) {
	h := &zip.FileHeader{Name: name, Method: zip.Store, Modified: at}
	if isPacked {
		h.Method = zip.Deflate
	}
	return z.CreateHeader(h)
}

func (z *zipped) lines(name string) (*json.Encoder, error) {
	w, err := z.part(name, true, z.at)
	if err != nil {
		return nil, err
	}
	return encoder(w), nil
}

func encoder(w io.Writer) *json.Encoder {
	e := json.NewEncoder(w)
	e.SetEscapeHTML(false)
	return e
}

// table writes a table that Excel opens with its umlauts.
func table(w io.Writer, names []string) (*csv.Writer, error) {
	if _, err := io.WriteString(w, "\uFEFF"); err != nil {
		return nil, err
	}
	out := csv.NewWriter(w)
	return out, out.Write(cells(names...))
}

// cells makes every text harmless that a spreadsheet could take for a formula.
func cells(all ...string) []string {
	for i, text := range all {
		if text != "" && strings.IndexByte("=+-@\t\r\n", text[0]) >= 0 {
			all[i] = "'" + text
		}
	}
	return all
}

func (r *run) audit(ctx context.Context, z *zipped) error {
	names := map[uuid.UUID]string{}
	if err := r.read(ctx, func(tx *db.Tx) error {
		people, err := tx.ExportedPeople(ctx)
		for _, p := range people {
			names[p.ID] = p.Name
		}
		return err
	}); err != nil {
		return err
	}
	each := func(do func(gen.ExportedAuditRow) error) error {
		for after := int64(0); ; {
			var some []gen.ExportedAuditRow
			if err := r.read(ctx, func(tx *db.Tx) (err error) {
				some, err = tx.ExportedAudit(ctx, gen.ExportedAuditParams{After: after, Most: atOnce})
				return err
			}); err != nil {
				return err
			}
			for _, e := range some {
				if err := do(e); err != nil {
					return err
				}
				after = e.Seq
			}
			if len(some) < atOnce {
				return nil
			}
		}
	}
	name := func(id *uuid.UUID) string {
		if id == nil {
			return ""
		}
		return cmp.Or(names[*id], id.String())
	}
	lines, err := z.lines("audit.jsonl")
	if err != nil {
		return err
	}
	if err := each(func(e gen.ExportedAuditRow) error {
		return lines.Encode(Entry{e.Seq, e.CreatedAt.UTC(), e.Kind, e.ActorID, name(e.ActorID), e.Via, e.ProjectID, e.TaskID, e.PersonID, e.SubjectID, e.Data})
	}); err != nil {
		return err
	}
	w, err := z.part("audit.csv", true, z.at)
	if err != nil {
		return err
	}
	out, err := table(w, []string{"Number", "Time", "Event", "Person", "Via", "Project", "Task", "Concerns", "Subject", "Details"})
	if err != nil {
		return err
	}
	text := func(id *uuid.UUID) string {
		if id == nil {
			return ""
		}
		return id.String()
	}
	if err := each(func(e gen.ExportedAuditRow) error {
		return out.Write(cells(strconv.FormatInt(e.Seq, 10), e.CreatedAt.UTC().Format(time.RFC3339), e.Kind, name(e.ActorID), e.Via, text(e.ProjectID), text(e.TaskID), name(e.PersonID), text(e.SubjectID), string(e.Data)))
	}); err != nil {
		return err
	}
	out.Flush()
	return out.Error()
}

// everything writes tasks, comments and files, and at the end what they refer to. Somebody may work on while it is written:
// each part is as it was when its turn came.
func (r *run) everything(ctx context.Context, z *zipped) error {
	about := About{Format: Format, Version: Version, What: r.kind, ExportedAt: z.at}
	if err := r.read(ctx, func(tx *db.Tx) error { return r.about(ctx, tx, &about) }); err != nil {
		return err
	}
	csvFile, err := r.Files.Begin() // two parts cannot be written at once
	if err != nil {
		return err
	}
	defer csvFile.Close()
	if err := r.tasks(ctx, z, &about, csvFile); err != nil {
		return err
	}
	w, err := z.part(TablePart, true, z.at)
	if err != nil {
		return err
	}
	if _, err := csvFile.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if _, err := io.Copy(w, csvFile); err != nil {
		return err
	}
	if err := r.comments(ctx, z, &about); err != nil {
		return err
	}
	if err := r.files(ctx, z, &about); err != nil {
		return err
	}
	// Once more, for what somebody has added meanwhile.
	last := About{Format: Format, Version: Version, What: r.kind, ExportedAt: z.at, Tasks: about.Tasks, Comments: about.Comments, Files: about.Files, MissingFiles: about.MissingFiles}
	if err := r.read(ctx, func(tx *db.Tx) error { return r.about(ctx, tx, &last) }); err != nil {
		return err
	}
	r.onlyNamed(&last)
	if w, err = z.part(AboutPart, true, z.at); err != nil {
		return err
	}
	e := encoder(w)
	e.SetIndent("", "  ")
	return e.Encode(last)
}

// onlyNamed leaves out of the export of a project whatever has nothing to do with it. Somebody may pass that file on.
func (r *run) onlyNamed(a *About) {
	if r.kind != "project" {
		return
	}
	other := func(n Named) bool { return !r.named[n.ID] }
	a.People = slices.DeleteFunc(a.People, func(p Person) bool { return !r.named[p.ID] })
	a.Types, a.Labels = slices.DeleteFunc(a.Types, other), slices.DeleteFunc(a.Labels, other)
	a.Fields = slices.DeleteFunc(a.Fields, func(f Field) bool { return !r.named[f.ID] && !isUsed(a, f) })
}

func isUsed(a *About, f Field) bool {
	return slices.ContainsFunc(a.Projects, func(p Project) bool { return slices.Contains(p.Fields, f.ID) })
}

var (
	ids       = regexp.MustCompile(`[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}`)
	mentioned = regexp.MustCompile(`\(user:[0-9a-f-]{36}\)`)
)

// name notes who and what a part of the export refers to.
func (r *run) name(custom, text string, all ...uuid.UUID) {
	if r.kind != "project" {
		return
	}
	for _, person := range mentioned.FindAllString(text, -1) {
		custom += person
	}
	for _, found := range ids.FindAllString(custom, -1) {
		all = append(all, uuid.MustParse(found))
	}
	for _, id := range all {
		r.named[id] = true
	}
}

func (r *run) about(ctx context.Context, tx *db.Tx, a *About) error {
	workspace, err := tx.ExportedWorkspace(ctx)
	if err != nil {
		return err
	}
	a.Workspace = workspace.Name
	people, err := tx.ExportedPeople(ctx)
	if err != nil {
		return err
	}
	for _, p := range people {
		a.People = append(a.People, Person(p))
	}
	types, err := tx.TaskTypes(ctx)
	if err != nil {
		return err
	}
	for _, t := range types {
		a.Types = append(a.Types, Named{t.ID, t.Name, t.Color, t.Icon})
	}
	labels, err := tx.Labels(ctx)
	if err != nil {
		return err
	}
	for _, l := range labels {
		a.Labels = append(a.Labels, Named{ID: l.ID, Name: l.Name, Color: l.Color})
	}
	fields, err := tx.Fields(ctx)
	if err != nil {
		return err
	}
	for _, f := range fields {
		a.Fields = append(a.Fields, Field{f.ID, f.Name, f.Kind, f.Options, f.ArchivedAt != nil})
	}
	projects, err := tx.ExportedProjects(ctx, r.project)
	if err != nil {
		return err
	}
	for _, p := range projects {
		is := Project{Key: p.Key, Name: p.Name, Description: p.Description, Visibility: p.Visibility, DefaultRole: p.DefaultRole, Archived: p.ArchivedAt != nil, Fields: []uuid.UUID{}, Tasks: int(p.Tasks)}
		statuses, err := tx.StatusesOf(ctx, p.ID)
		if err != nil {
			return err
		}
		for _, s := range statuses {
			is.Statuses = append(is.Statuses, Status{s.ID, s.Name, s.Category, s.Color})
		}
		used, err := tx.FieldsOf(ctx, p.ID)
		if err != nil {
			return err
		}
		for _, f := range used {
			is.Fields = append(is.Fields, f.ID)
		}
		a.Projects = append(a.Projects, is)
	}
	return nil
}

func day(at *time.Time) string {
	if at == nil {
		return ""
	}
	return at.Format(time.DateOnly)
}

func (r *run) tasks(ctx context.Context, z *zipped, about *About, csvFile *storage.Upload) error {
	lines, err := z.lines(TasksPart)
	if err != nil {
		return err
	}
	words := newWords(about)
	out, err := table(csvFile, words.columns())
	if err != nil {
		return err
	}
	for after := uuid.Nil; ; {
		var some []gen.ExportedTasksRow
		links, files := map[uuid.UUID][]Link{}, map[uuid.UUID][]File{}
		if err := r.read(ctx, func(tx *db.Tx) (err error) {
			if some, err = tx.ExportedTasks(ctx, gen.ExportedTasksParams{After: after, Project: r.project, Most: atOnce}); err != nil {
				return err
			}
			ids := make([]uuid.UUID, len(some))
			for i, t := range some {
				ids[i] = t.ID
			}
			from, err := tx.ExportedLinks(ctx, ids)
			if err != nil {
				return err
			}
			for _, l := range from {
				links[l.FromTaskID] = append(links[l.FromTaskID], Link{l.Kind, l.ToTaskID, l.Key})
			}
			with, err := tx.ExportedFilesOf(ctx, ids)
			for _, f := range with {
				files[*f.TaskID] = append(files[*f.TaskID], File{f.ID, f.CommentID, f.Name, f.ContentType, f.SizeBytes, hex.EncodeToString(f.Sha256), f.UploadedBy, f.CreatedAt.UTC()})
			}
			return err
		}); err != nil {
			return err
		}
		for _, t := range some {
			after = t.ID
			line := Task{ID: t.ID, Project: t.Key, Number: t.Number, Rank: t.Rank, OldKeys: t.OldKeys, Title: t.Title, Description: t.Description, Type: t.TypeID, Status: t.StatusID, Priority: t.Priority,
				Parent: t.ParentID, Assignee: t.AssigneeID, Author: t.CreatedBy, Start: day(t.StartDate), Due: day(t.DueDate), Created: t.CreatedAt.UTC(), Updated: t.UpdatedAt.UTC(),
				Labels: t.Labels, Links: links[t.ID], Files: files[t.ID]}
			if t.ExternalAuthor != nil {
				line.ExternalAuthor = *t.ExternalAuthor
			}
			if t.CompletedAt != nil {
				line.Completed = new(t.CompletedAt.UTC())
			}
			if string(t.Custom) != "{}" {
				line.Custom = t.Custom
			}
			r.name(string(t.Custom), t.Description, append(t.Labels, t.TypeID, t.CreatedBy)...)
			if t.AssigneeID != nil {
				r.named[*t.AssigneeID] = true
			}
			for _, f := range line.Files {
				r.named[f.Author] = true
			}
			if err := lines.Encode(line); err != nil {
				return err
			}
			row, err := words.row(line)
			if err != nil {
				return err
			}
			if err := out.Write(row); err != nil {
				return err
			}
			about.Tasks++
		}
		if len(some) < atOnce {
			out.Flush()
			return out.Error()
		}
	}
}

// words knows what the ids mean, for the table that people read.
type words struct {
	names  map[uuid.UUID]string // of people, types, statuses and labels
	fields []Field              // in the order of their columns
	chosen map[string]string    // options
}

func newWords(a *About) *words {
	w := &words{names: map[uuid.UUID]string{}, chosen: map[string]string{}}
	for _, p := range a.People {
		w.names[p.ID] = p.Name
	}
	for _, n := range slices.Concat(a.Types, a.Labels) {
		w.names[n.ID] = n.Name
	}
	for _, p := range a.Projects {
		for _, s := range p.Statuses {
			w.names[s.ID] = s.Name
		}
	}
	for _, f := range a.Fields {
		if f.Archived || a.What == "project" && !isUsed(a, f) {
			continue
		}
		w.fields = append(w.fields, f)
		var options []workspaces.Option
		if json.Unmarshal(f.Options, &options) == nil {
			for _, o := range options {
				w.chosen[f.ID.String()+o.ID] = o.Name
			}
		}
	}
	return w
}

func (w *words) columns() []string {
	all := []string{"Key", "Title", "Status", "Type", "Priority", "Assignee", "Author", "Labels", "Parent", "Start date", "Due date", "Created", "Completed", "Description"}
	for _, f := range w.fields {
		all = append(all, f.Name)
	}
	return all
}

var priorities = []string{"", "Low", "Medium", "High", "Urgent"}

func (w *words) row(t Task) ([]string, error) {
	name := func(id *uuid.UUID) string {
		if id == nil {
			return ""
		}
		return w.names[*id]
	}
	labels := make([]string, len(t.Labels))
	for i, l := range t.Labels {
		labels[i] = w.names[l]
	}
	parent, completed := "", ""
	if t.Parent != nil {
		parent = t.Parent.String()
	}
	if t.Completed != nil {
		completed = t.Completed.Format(time.DateOnly)
	}
	row := cells(t.Project+"-"+strconv.Itoa(int(t.Number)), t.Title, w.names[t.Status], w.names[t.Type], priorities[t.Priority], name(t.Assignee), cmp.Or(t.ExternalAuthor, w.names[t.Author]),
		strings.Join(labels, ", "), parent, t.Start, t.Due, t.Created.Format(time.DateOnly), completed, t.Description)
	values := map[string]any{}
	if t.Custom != nil {
		if err := json.Unmarshal(t.Custom, &values); err != nil {
			return nil, err
		}
	}
	for _, f := range w.fields {
		if n, ok := values[f.ID.String()].(float64); ok { // no text, so no formula either
			row = append(row, strconv.FormatFloat(n, 'f', -1, 64))
			continue
		}
		row = append(row, cells(w.value(f, values[f.ID.String()]))...)
	}
	return row, nil
}

func (w *words) value(f Field, value any) string {
	switch v := value.(type) {
	case string:
		if id, err := uuid.Parse(v); err == nil && f.Kind == "person" {
			return w.names[id]
		}
		return cmp.Or(w.chosen[f.ID.String()+v], v)
	case bool:
		return strconv.FormatBool(v)
	case []any:
		all := make([]string, len(v))
		for i, one := range v {
			all[i] = w.value(f, one)
		}
		return strings.Join(all, ", ")
	}
	return ""
}

func (r *run) comments(ctx context.Context, z *zipped, about *About) error {
	lines, err := z.lines(CommentsPart)
	if err != nil {
		return err
	}
	for task, after := uuid.Nil, uuid.Nil; ; {
		var some []gen.ExportedCommentsRow
		if err := r.read(ctx, func(tx *db.Tx) (err error) {
			some, err = tx.ExportedComments(ctx, gen.ExportedCommentsParams{AfterTask: task, After: after, Project: r.project, Most: atOnce})
			return err
		}); err != nil {
			return err
		}
		for _, c := range some {
			task, after = c.TaskID, c.ID
			line := Comment{ID: c.ID, Task: c.TaskID, Author: c.AuthorID, Body: c.Body, Created: c.CreatedAt.UTC()}
			if c.ExternalAuthor != nil {
				line.ExternalAuthor = *c.ExternalAuthor
			}
			if c.EditedAt != nil {
				line.Edited = new(c.EditedAt.UTC())
			}
			r.name("", c.Body, c.AuthorID)
			if err := lines.Encode(line); err != nil {
				return err
			}
			about.Comments++
		}
		if len(some) < atOnce {
			return nil
		}
	}
}

func (r *run) files(ctx context.Context, z *zipped, about *About) error {
	for after := uuid.Nil; ; {
		var some []gen.ExportedFilesRow
		if err := r.read(ctx, func(tx *db.Tx) (err error) {
			some, err = tx.ExportedFiles(ctx, gen.ExportedFilesParams{After: after, Project: r.project, Most: atOnce})
			return err
		}); err != nil {
			return err
		}
		for _, f := range some {
			after = f.ID
			if err := r.file(ctx, z, f); errors.Is(err, storage.ErrMissing) {
				r.Log.Error("the storage has lost a file", "file", f.StorageKey)
				about.MissingFiles = append(about.MissingFiles, f.ID)
				continue
			} else if err != nil {
				return err
			}
			about.Files++
		}
		if len(some) < atOnce {
			return nil
		}
	}
}

func (r *run) file(ctx context.Context, z *zipped, f gen.ExportedFilesRow) error {
	in, err := r.Files.Get(ctx, f.StorageKey)
	if err != nil {
		return err
	}
	defer in.Close()
	w, err := z.part(FilesFolder+f.ID.String()+"/"+f.Name, false, f.CreatedAt.UTC())
	if err != nil {
		return err
	}
	_, err = io.Copy(w, in)
	return err
}

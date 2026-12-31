package imports

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/exports"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
	"github.com/KevinPanchal2444/taskpro/server/internal/projects"
	"github.com/KevinPanchal2444/taskpro/server/internal/storage"
	"github.com/KevinPanchal2444/taskpro/server/internal/workspaces"
)

const (
	batchSize     = 200
	mostLabels    = 500 // of a workspace, as in the package workspaces
	highestNumber = 1_000_000_000
)

// Service runs the imports of all workspaces.
type Service struct {
	DB        *db.DB
	Files     storage.Store
	MaxFile   int64            // bytes
	HasRoom   func(int64) bool // nil: nobody knows
	SecretKey []byte
	Log       *slog.Logger
	Pause     time.Duration // between two batches, for everybody else
	Outside   *http.Client  // for the addresses that people have typed
	Wait      time.Duration // before asking another server a second time, doubled each time; 0 for the usual
}

// Run is the job that works on one import until it has ended.
type Run struct {
	Import uuid.UUID `json:"import"`
	Number int32     `json:"number"` // of the run; an old job must not work on a new one
}

func (Run) Kind() string  { return "run_import" }
func (Run) Queue() string { return "slow" }
func (Run) Priority() int { return 1 }

// ErrOver means that the import is not running, or not any more.
var ErrOver = errors.New("the import is over")

// errAgain means that the projects are there now, so that everything can be read with their ids.
var errAgain = errors.New("the mapping has changed")

type run struct {
	*Service
	id      uuid.UUID
	turn    int32 // which run of the import this is
	who     db.Who
	trial   bool
	source  source
	options Options
	mapping Mapping
	here    here
	places  map[string]*place
	fields  []Field
	types   map[string]uuid.UUID // by the name in small letters
	labels  map[string]uuid.UUID
	people  map[string]*uuid.UUID
	exists  map[string]bool // every task of the source
	linked  map[string]string
	faults  map[string][]ImportProblem
	result  Result
	done    int  // tasks of the source that are finished
	looked  bool // it was only asked what there is
	resumed int  // how many were finished when this run began, because an earlier one was stopped
}

// place is a project into which tasks go.
type place struct {
	id       uuid.UUID // Nil in a trial run, if it does not exist yet
	key      string
	made     bool                 // by this import, so tasks keep their numbers
	statuses map[string]uuid.UUID // by the name in the source
	first    uuid.UUID
	finished map[uuid.UUID]bool // statuses that count as done
	done     uuid.UUID          // the first of them; Nil if there is none
	sees     map[uuid.UUID]bool
	fields   map[string]gen.FieldsOfRow // by Field.Key
}

// Work goes on with an import. A Failure ends it, and any other error means that it should be tried again.
func (s *Service) Work(ctx context.Context, job Run) error {
	r := &run{Service: s, id: job.Import, turn: job.Number}
	err := r.work(ctx)
	for errors.Is(err, errAgain) {
		r = &run{Service: s, id: job.Import, turn: job.Number}
		err = r.work(ctx)
	}
	if failure, ok := errors.AsType[Failure](err); ok {
		return r.end(ctx, failure)
	}
	return err
}

// Fail ends an import that cannot go on for a reason that is ours.
func (s *Service) Fail(ctx context.Context, job Run, why Failure) error {
	r := &run{Service: s, id: job.Import, turn: job.Number}
	if _, err := r.load(ctx); err != nil {
		return err
	}
	return r.end(ctx, why)
}

func (r *run) load(ctx context.Context) (gen.ImportToRunRow, error) {
	var i gen.ImportToRunRow
	err := r.DB.Work(ctx, func(tx *db.Tx) (err error) {
		i, err = tx.ImportToRun(ctx, r.id)
		return db.Found(err)
	})
	if err != nil {
		return i, err
	}
	if i.State != "running" || i.Run != r.turn {
		return i, ErrOver
	}
	r.who, r.trial, r.done, r.resumed = db.Who{User: i.Person, Workspace: i.WorkspaceID}, i.IsTrial, 0, int(i.Done)
	return i, errors.Join(json.Unmarshal(i.Result, &r.result), json.Unmarshal(i.Options, &r.options), json.Unmarshal(i.Mapping, &r.mapping))
}

func (r *run) work(ctx context.Context) error {
	i, err := r.load(ctx)
	if err != nil {
		return err
	}
	if err := r.beat(ctx); err != nil {
		return err
	}
	if r.here, err = lookAround(ctx, r.DB, r.who); err != nil {
		return refused(err)
	}
	if r.source, err = r.open(ctx, i, r.here); err != nil {
		return err
	}
	if from, ok := r.source.(io.Closer); ok {
		defer from.Close()
	}
	if _, isTable := r.source.(*CSV); !isTable {
		var stop func()
		ctx, stop = r.watch(ctx)
		defer stop()
	}
	jira, isJira := r.source.(*jira)
	if isJira {
		if !isConfigured(r.options, r.mapping) {
			return r.look(ctx, jira)
		}
	}
	all, err := r.source.outline(ctx)
	if err != nil {
		return gaveUp(ctx, err)
	}
	r.options, r.mapping = r.source.settings()
	r.fields = r.source.fields()
	r.exists = make(map[string]bool, len(all))
	numbers := map[string]int32{}
	for n := range all {
		o := &all[n]
		if o.Number > highestNumber {
			o.Number = 0 // it gets another one, so that there are enough for the next tasks
		}
		r.exists[o.ID] = o.ID != ""
		numbers[o.Project] = max(numbers[o.Project], o.Number)
	}
	all, r.linked, r.faults = arrange(all)
	if err := r.prepare(ctx, numbers); err != nil {
		return refused(err)
	}
	if err := r.DB.Work(ctx, func(tx *db.Tx) error {
		if err := r.begin(ctx, tx); err != nil {
			return refused(err)
		}
		if r.resumed == 0 {
			if err := tx.ForgetProblems(ctx, r.id); err != nil {
				return err
			}
		}
		return tx.CountImport(ctx, gen.CountImportParams{ID: r.id, Total: new(int32(len(all)))}) // #nosec G115 -- far fewer
	}); err != nil {
		return err
	}
	for some := range slices.Chunk(all, batchSize) {
		if err := r.batch(ctx, some); err != nil {
			return gaveUp(ctx, err)
		}
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-time.After(r.Pause):
		}
	}
	if isJira { // with everybody who was named on the way
		found := jira.found
		if r.trial {
			found = jira.summary()
		}
		if err := r.save(ctx, found); err != nil {
			return err
		}
	}
	return r.end(ctx, "")
}

// look finds out what there is in Jira, so that somebody can decide about it. After that the import is a draft again.
func (r *run) look(ctx context.Context, j *jira) error {
	if err := j.look(ctx, func(key string) (taken bool, err error) {
		return taken, r.DB.Work(ctx, func(tx *db.Tx) (err error) {
			if err = tx.ActAs(ctx, gen.ActAsParams{UserID: r.who.User, WorkspaceID: r.who.Workspace}); err == nil {
				taken, err = tx.KeyTaken(ctx, key)
			}
			return err
		})
	}); errors.Is(err, errGone) {
		return Failure("jira_address")
	} else if err != nil {
		return gaveUp(ctx, err)
	}
	r.options, r.mapping = j.settings()
	if err := r.save(ctx, j.found); err != nil {
		return err
	}
	r.looked = true
	return r.end(ctx, "")
}

func (r *run) save(ctx context.Context, found Found) error {
	var texts [3][]byte
	for n, part := range []any{r.options, r.mapping, found} {
		text, err := json.Marshal(part)
		if err != nil {
			return err
		}
		texts[n] = text
	}
	return r.DB.Work(ctx, func(tx *db.Tx) error {
		if err := r.begin(ctx, tx); err != nil {
			return refused(err)
		}
		return tx.SaveFound(ctx, gen.SaveFoundParams{ID: r.id, Options: texts[0], Mapping: texts[1], Found: texts[2]})
	})
}

// gaveUp tells why the time of a run was over: somebody has cancelled it, or the server stops.
func gaveUp(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return err
}

// refused is for a person who has lost a right, or who never had it.
func refused(err error) error {
	switch {
	case errors.Is(err, access.ErrForbidden), errors.Is(err, access.ErrHidden):
		return Failure("no_permission")
	case errors.Is(err, projects.ErrKeyTaken):
		return Failure("key_taken")
	}
	return err
}

func (r *run) end(ctx context.Context, failure Failure) error {
	state := gen.EndImportParams{ID: r.id, Run: r.turn, State: "finished"}
	switch {
	case failure != "" && r.trial:
		state.State = "draft"
	case failure != "":
		state.State = "failed"
	case r.looked:
		state.State = "draft"
	case r.trial:
		state.State = "ready"
	}
	if failure != "" {
		state.Problem = new(string(failure))
	}
	return r.DB.Work(ctx, func(tx *db.Tx) error {
		if err := tx.ActAs(ctx, gen.ActAsParams{UserID: r.who.User, WorkspaceID: r.who.Workspace}); err != nil {
			return err
		}
		if n, err := tx.EndImport(ctx, state); err != nil {
			return err
		} else if n == 0 {
			return ErrOver
		}
		if r.trial {
			return nil
		}
		return feed.Add(ctx, tx, r.origin(), feed.ImportFinished{Import: r.id, State: state.State, Created: r.result.Created, Changed: r.result.Changed, LeftOut: r.result.LeftOut})
	})
}

func (r *run) origin() feed.Origin {
	return feed.Origin{Workspace: r.who.Workspace, Via: "import", Many: true}
}

func (r *run) actor() workspaces.Actor {
	return workspaces.Actor{User: r.who.User, Origin: r.origin()}
}

// lookAround reads what the workspace has, with the rights of the person.
func lookAround(ctx context.Context, d *db.DB, who db.Who) (h here, err error) {
	err = d.Read(ctx, who, func(tx *db.Tx) (err error) {
		h, err = around(ctx, tx)
		return err
	})
	return h, err
}

func around(ctx context.Context, tx *db.Tx) (h here, err error) {
	if err = tx.May(ctx, access.ImportsRun, uuid.Nil); err != nil {
		return h, err
	}
	if h.people, err = tx.PeopleForImport(ctx); err != nil {
		return h, err
	}
	if h.fields, err = tx.Fields(ctx); err != nil {
		return h, err
	}
	if h.types, err = tx.TaskTypes(ctx); err != nil {
		return h, err
	}
	h.labels, err = tx.Labels(ctx)
	return h, err
}

// batch writes some tasks with everything that belongs to them. Whatever is interrupted is found and completed later,
// because an item gets its stamp last.
func (r *run) batch(ctx context.Context, some []Outline) error {
	ids := make([]string, 0, len(some))
	at := make(map[string]int, len(some))
	for n, o := range some {
		if _, twice := at[o.ID]; o.ID != "" && !twice {
			at[o.ID] = r.done + n
			ids = append(ids, o.ID)
		}
	}
	known, err := r.known(ctx, "task", ids)
	if err != nil {
		return err
	}
	counts := func(id string) bool { return at[id] >= r.resumed }
	var ask []string
	for _, o := range some {
		k := known[o.ID]
		if o.ID != "" && k.Stamp != nil && *k.Stamp == o.Stamp {
			if counts(o.ID) {
				r.result.Unchanged++
			}
		} else if o.ID != "" {
			ask = append(ask, o.ID)
		}
	}
	var items []Item
	if len(ask) > 0 {
		if items, err = r.source.items(ctx, ask); err != nil {
			return err
		}
		_, now := r.source.settings()
		for _, p := range now.People[len(r.mapping.People):] { // Jira names more of them on the way
			r.people[p.From] = p.User
		}
		r.mapping.People = now.People
	}
	outlines := map[string]Outline{}
	for _, o := range some {
		outlines[o.ID] = o
	}
	for _, id := range ask {
		if !slices.ContainsFunc(items, func(i Item) bool { return i.ID == id }) {
			i := Item{Outline: outlines[id], Key: outlines[id].Name}
			i.leaveOut("", "not_sent")
			items = append(items, i)
		}
	}
	for n := range items {
		items[n].Outline = outlines[items[n].ID]
		items[n].Problems = append(slices.Clone(r.faults[items[n].ID]), items[n].Problems...)
	}
	if err := r.name(ctx, items); err != nil {
		return refused(err)
	}
	written, err := r.write(ctx, items, counts)
	if err != nil {
		return refused(err)
	}
	if !r.trial {
		for n := range items {
			if task, ok := written[items[n].ID]; ok {
				if err := r.attach(ctx, &items[n], task, counts(items[n].ID)); err != nil {
					return err
				}
			}
		}
	}
	return r.stamp(ctx, some, items, written, counts)
}

func (r *run) known(ctx context.Context, kind string, ids []string) (map[string]gen.ImportItemsRow, error) {
	var known map[string]gen.ImportItemsRow
	err := r.DB.Work(ctx, func(tx *db.Tx) (err error) {
		known, err = r.items(ctx, tx, kind, ids)
		return err
	})
	return known, err
}

func (r *run) items(ctx context.Context, tx *db.Tx, kind string, ids []string) (map[string]gen.ImportItemsRow, error) {
	rows, err := tx.ImportItems(ctx, gen.ImportItemsParams{Import: r.id, Kind: kind, Ids: ids})
	known := make(map[string]gen.ImportItemsRow, len(rows))
	for _, row := range rows {
		known[row.SourceID] = row
	}
	return known, err
}

// note is a line of import_items.
type note struct {
	Kind    string     `json:"kind"`
	Source  string     `json:"source_id"`
	Target  *uuid.UUID `json:"target_id"`
	Problem *string    `json:"problem"`
	Version *int32     `json:"version"`
	Stamp   *string    `json:"stamp"`
}

func (r *run) noteAll(ctx context.Context, tx *db.Tx, notes []note) error {
	if len(notes) == 0 {
		return nil
	}
	text, err := json.Marshal(notes)
	if err != nil {
		return err
	}
	return tx.NoteItems(ctx, gen.NoteItemsParams{Import: r.id, Items: text, IsTrial: r.trial})
}

// begin takes the import for a transaction. Two runs of the same one, after a server was killed, take turns here.
func (r *run) begin(ctx context.Context, tx *db.Tx) error {
	if err := tx.ActAs(ctx, gen.ActAsParams{UserID: r.who.User, WorkspaceID: r.who.Workspace}); err != nil {
		return err
	}
	is, err := tx.LockImport(ctx, r.id)
	if err != nil {
		return db.Found(err)
	}
	if is.State != "running" || is.Run != r.turn {
		return ErrOver
	}
	return tx.May(ctx, access.ImportsRun, uuid.Nil)
}

// stamp notes the problems, and that these tasks are finished.
func (r *run) stamp(ctx context.Context, some []Outline, items []Item, written map[string]uuid.UUID, counts func(string) bool) error {
	var notes []note
	add := func(o Outline, problems []ImportProblem, isFinished bool) error {
		n := note{Kind: "task", Source: o.ID, Stamp: &o.Stamp}
		if n.Source == "" {
			n.Source = cmp.Or(o.Name, "line "+strconv.Itoa(o.Line))
		}
		if r.trial || !isFinished {
			n.Stamp = nil
		} else if slices.ContainsFunc(problems, func(p ImportProblem) bool { return p.Code == "not_now" || p.Code == "no_access" }) {
			n.Stamp = new("") // the task is finished, and still the next import looks at it again
		}
		var err error
		if n.Problem, err = stored(problems); err != nil {
			return err
		}
		if n.Problem != nil || n.Stamp != nil {
			notes = append(notes, n)
		}
		return nil
	}
	for _, i := range items {
		_, isWritten := written[i.ID]
		// What somebody has changed here is listed again each time.
		if err := add(i.Outline, i.Problems, isWritten && !slices.ContainsFunc(i.Problems, func(p ImportProblem) bool { return p.Code == "changed_here" })); err != nil {
			return err
		}
	}
	for n, o := range some {
		if o.ID != "" {
			continue
		}
		isTask := o.Fault != "incomplete"
		if err := add(o, []ImportProblem{{Line: o.Line, Name: o.Name, Code: o.Fault, LeftOut: isTask}}, false); err != nil {
			return err
		}
		if isTask && r.done+n >= r.resumed {
			r.result.LeftOut++
		}
	}
	r.done += len(some)
	result, err := json.Marshal(r.result)
	if err != nil {
		return err
	}
	return r.DB.Work(ctx, func(tx *db.Tx) error {
		if err := r.begin(ctx, tx); err != nil {
			return refused(err)
		}
		if err := r.noteAll(ctx, tx, notes); err != nil {
			return err
		}
		return tx.ProgressImport(ctx, gen.ProgressImportParams{ID: r.id, Done: int32(max(r.done, r.resumed)), Failed: int32(r.result.LeftOut), Result: result}) // #nosec G115 -- far fewer
	})
}

// colours are for what comes over without one.
var colours = []string{"gray", "blue", "cyan", "green", "amber", "red", "pink", "violet"}

func colourOf(name string) string {
	sum := 0
	for _, r := range name {
		sum += int(r)
	}
	return colours[sum%len(colours)]
}

func iconOf(name string) string {
	switch {
	case hasWord(name, "bug fehler defect erreur défaut error"):
		return "bug"
	case hasWord(name, "story feature idea idee"):
		return "lightbulb"
	}
	return "flag"
}

func cut(text string, most int) string {
	if letters := []rune(text); len(letters) > most {
		return strings.TrimSpace(string(letters[:most]))
	}
	return text
}

// name makes the labels and types that are missing. In a trial run it only gives them an id.
func (r *run) name(ctx context.Context, items []Item) error {
	newTypes, newLabels := map[string]string{}, map[string]string{}
	for n := range items {
		i := &items[n]
		if i.Type = cut(strings.Join(strings.Fields(i.Type), " "), 40); i.Type != "" {
			if _, ok := r.types[strings.ToLower(i.Type)]; !ok {
				newTypes[strings.ToLower(i.Type)] = i.Type
			}
		}
		var labels []string
		for _, label := range i.Labels {
			label = cut(strings.Join(strings.Fields(label), " "), 40)
			lower := strings.ToLower(label)
			if label == "" || slices.ContainsFunc(labels, func(l string) bool { return strings.EqualFold(l, label) }) {
				continue
			}
			if _, ok := r.labels[lower]; !ok && newLabels[lower] == "" {
				if len(r.labels)+len(newLabels) >= mostLabels {
					i.tell("labels", "too_many_labels", label)
					continue
				}
				newLabels[lower] = label
			}
			labels = append(labels, label)
		}
		i.Labels = labels
	}
	if len(newTypes)+len(newLabels) == 0 {
		return nil
	}
	if r.trial {
		for lower := range newTypes {
			r.types[lower] = uuid.New()
		}
		for lower := range newLabels {
			r.labels[lower] = uuid.New()
		}
		return nil
	}
	if err := r.DB.Change(ctx, r.who, func(tx *db.Tx) error {
		var about exports.About
		if e, ok := r.source.(*exported); ok {
			about = e.about
		}
		for _, lower := range slices.Sorted(maps.Keys(newTypes)) {
			icon, colour := lookOf(about.Types, lower)
			if t, err := workspaces.AddType(ctx, tx, r.actor(), newTypes[lower], cmp.Or(icon, iconOf(lower)), cmp.Or(colour, colourOf(lower))); err == nil {
				r.types[lower] = t.ID
			} else if !isInvalid(err) { // there are too many; the tasks get the usual type
				return err
			}
		}
		for _, lower := range slices.Sorted(maps.Keys(newLabels)) {
			_, colour := lookOf(about.Labels, lower)
			if l, err := workspaces.AddLabel(ctx, tx, r.actor(), newLabels[lower], cmp.Or(colour, colourOf(lower))); err == nil {
				r.labels[lower] = l.ID
			} else if !isInvalid(err) {
				return err
			}
		}
		return nil
	}); !errors.Is(err, workspaces.ErrLabelTaken) && !errors.Is(err, workspaces.ErrTypeTaken) {
		return err
	}
	// Somebody has made one of them at this moment. What this transaction made is gone again.
	h, err := lookAround(ctx, r.DB, r.who)
	if err != nil {
		return err
	}
	r.know(h)
	return r.name(ctx, items)
}

func (r *run) know(h here) {
	r.here, r.types, r.labels = h, map[string]uuid.UUID{}, map[string]uuid.UUID{}
	for _, t := range h.types {
		if t.ArchivedAt == nil {
			r.types[strings.ToLower(t.Name)] = t.ID
		}
		if t.IsDefault {
			r.types[""] = t.ID
		}
	}
	for _, l := range h.labels {
		r.labels[strings.ToLower(l.Name)] = l.ID
	}
}

func isInvalid(err error) bool {
	_, ok := errors.AsType[identity.Invalid](err)
	return ok
}

// attach brings the files and links of a task that is there. Each file is a step of its own, because it can be large.
func (r *run) attach(ctx context.Context, i *Item, task uuid.UUID, counts bool) error {
	if parent := r.linked[i.ID]; parent != "" {
		i.Links = append(i.Links, Link{Kind: "relates", To: parent})
	}
	others := make([]string, len(i.Links))
	for n, l := range i.Links {
		others[n] = l.To
	}
	if len(others) > 0 {
		if err := r.DB.Work(ctx, func(tx *db.Tx) error {
			if err := r.begin(ctx, tx); err != nil {
				return refused(err)
			}
			known, err := r.items(ctx, tx, "task", others)
			if err != nil {
				return err
			}
			for _, l := range i.Links {
				other := known[l.To].TargetID
				if other != nil {
					if sees, err := r.sees(ctx, tx, *other); err != nil {
						return err
					} else if !sees {
						i.tell("links", "no_such_task", cmp.Or(l.Name, l.To))
						continue
					}
				}
				if other == nil {
					if !r.exists[l.To] { // otherwise it comes later, and brings the link too
						i.tell("links", "no_such_task", cmp.Or(l.Name, l.To))
					}
					continue
				}
				from, to := task, *other
				kind := l.Kind
				if turned, ok := strings.CutSuffix(kind, " by"); ok {
					from, to, kind = to, from, turned
				}
				n, err := tx.LinkImported(ctx, gen.LinkImportedParams{FromTask: from, ToTask: to, Kind: kind})
				if err != nil {
					return err
				}
				if counts {
					r.result.Links += int(n)
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	if len(i.Files) == 0 {
		return nil
	}
	ids := make([]string, len(i.Files))
	for n, f := range i.Files {
		ids[n] = f.ID
	}
	known, err := r.known(ctx, "file", ids)
	if err != nil {
		return err
	}
	for _, f := range i.Files {
		if known[f.ID].TargetID != nil {
			continue
		}
		problem, err := r.file(ctx, i, f, task)
		if err != nil {
			return err
		}
		if problem != "" {
			i.tell("files", problem, f.Name)
		} else if counts {
			r.result.Files++
		}
	}
	return nil
}

// sees tells whether the person of the import can see a task, which somebody may have moved since it came.
func (r *run) sees(ctx context.Context, tx *db.Tx, task uuid.UUID) (bool, error) {
	project, err := tx.ProjectOfTask(ctx, task)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, p := range r.places {
		if p.id == project {
			return true, nil
		}
	}
	err = tx.May(ctx, access.ProjectRead, project)
	if errors.Is(err, access.ErrHidden) || errors.Is(err, access.ErrForbidden) {
		return false, nil
	}
	return err == nil, err
}

// called gives the name of somebody of the source.
func (r *run) called(from string) string {
	for _, p := range r.mapping.People {
		if p.From == from {
			return cmp.Or(p.Name, from)
		}
	}
	return from
}

// externally says who wrote something: somebody with an account, or a name.
func (r *run) externally(from string) (author *uuid.UUID, name *string) {
	if from == "" {
		return nil, nil
	}
	if author = r.people[from]; author != nil {
		return author, nil
	}
	return nil, new(cut(r.called(from), 200))
}

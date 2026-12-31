package imports

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/projects"
)

// jira is a Jira Data Center as a source, asked through its REST interface of version 2. The names in the types below are
// those of https://docs.atlassian.com/software/jira/docs/api/REST/9.17.0/.
type jira struct {
	*asker
	isTrial bool
	options Options
	mapping Mapping
	found   Found
	here    here
	epic    string                 // the field that names the epic of an issue
	custom  map[string]jiraField   // every extra field that there is
	choices map[string][]string    // the values of the extra fields that have some to choose from
	lost    map[string]int         // extra fields with a value that have no place here
	met     map[string]foundPerson // everybody who is named anywhere
	hidden  int
	desk    map[string]bool // issues of a service desk
	unsure  []string        // projects whose issues could not be counted
	kept    int             // bytes of the outline in memory
	listed  int             // issues in it
	held    atomic.Int64    // bytes of the items that are being fetched
}

type (
	jiraField struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Custom bool   `json:"custom"`
		Schema struct {
			Type   string `json:"type"`
			Items  string `json:"items"`
			Custom string `json:"custom"`
		} `json:"schema"`
	}
	jiraUser struct {
		Name         string `json:"name"`
		Key          string `json:"key"`
		EmailAddress string `json:"emailAddress"`
		DisplayName  string `json:"displayName"`
	}
	jiraName struct {
		ID   string `json:"id"`
		Key  string `json:"key"`
		Name string `json:"name"`
	}
	jiraIssue struct {
		ID     string                     `json:"id"`
		Key    string                     `json:"key"`
		Fields map[string]json.RawMessage `json:"fields"`
	}
	jiraComment struct {
		ID         string          `json:"id"`
		Author     *jiraUser       `json:"author"`
		Body       string          `json:"body"`
		Created    string          `json:"created"`
		Updated    string          `json:"updated"`
		Visibility json.RawMessage `json:"visibility"`
	}
	jiraComments struct {
		Total    int           `json:"total"`
		Comments []jiraComment `json:"comments"`
	}
	jiraFile struct {
		ID       string    `json:"id"`
		Filename string    `json:"filename"`
		Author   *jiraUser `json:"author"`
		Created  string    `json:"created"`
		Size     int64     `json:"size"`
	}
	jiraLink struct {
		Type         jiraName   `json:"type"`
		InwardIssue  *jiraIssue `json:"inwardIssue"`
		OutwardIssue *jiraIssue `json:"outwardIssue"`
	}
)

const (
	issuesInOutline = 1000 // Jira may give fewer
	issuesWhole     = 50
	sampledIssues   = 100
	mostComments    = 5000  // of an issue
	mostChoices     = 300   // of an extra field, as in the package workspaces
	largestOutline  = 250e6 // bytes that are kept while an import runs
	largestBatch    = 150e6 // bytes of the items that are fetched together
	largestComments = 60e6  // bytes of those of one issue
)

// size counts everything, because all of it stays in memory, also what no Jira would send.
func (i jiraIssue) size() int {
	size := 50 + len(i.ID) + len(i.Key)
	for name, value := range i.Fields {
		size += 50 + len(name) + len(value)
	}
	return size
}

func (c jiraComment) size() int {
	size := 100 + len(c.ID) + len(c.Body) + len(c.Created) + len(c.Updated) + len(c.Visibility)
	if u := c.Author; u != nil {
		size += len(u.Name) + len(u.Key) + len(u.EmailAddress) + len(u.DisplayName)
	}
	return size
}

// projectKey is what may stand in a query. Administrators of Jira can allow other keys, but not signs that mean something there.
var projectKey = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,254}$`)

var issueID = regexp.MustCompile(`^\d{1,19}$`)

func (j *jira) settings() (Options, Mapping) { return j.options, j.mapping }

// isConfigured tells whether it is known what is in each of the projects that were chosen.
func isConfigured(o Options, m Mapping) bool {
	return len(o.Chosen) > 0 && !slices.ContainsFunc(o.Chosen, func(key string) bool {
		return !slices.ContainsFunc(m.Projects, func(p IntoProject) bool { return p.From == key })
	})
}

// kinds of the extra fields of Jira that have a counterpart. All others become text.
var kindsOfJira = map[string]string{
	"textfield": "text", "textarea": "text", "float": "number", "datepicker": "date", "datetime": "date", "select": "select", "radiobuttons": "select",
	"multiselect": "multi_select", "multicheckboxes": "multi_select", "labels": "multi_select", "userpicker": "person", "url": "url",
}

// kind gives what a field becomes, and false for those that only Jira needs, such as the order of its boards.
func (f jiraField) kind() (string, bool) {
	from, name, _ := strings.Cut(f.Schema.Custom, ":")
	if strings.HasPrefix(from, "com.pyxis.greenhopper") || strings.Contains(from, "development-integration") || strings.HasPrefix(from, "com.atlassian.servicedesk") {
		return "", false
	}
	return cmp.Or(kindsOfJira[name], "text"), true
}

// look asks what there is: first which projects, and for those that were chosen what somebody has to decide about them.
// isTaken tells whether another project has a key already.
func (j *jira) look(ctx context.Context, isTaken func(string) (bool, error)) error {
	var info struct {
		DeploymentType string `json:"deploymentType"`
		Version        string `json:"version"`
	}
	if err := j.ask(ctx, "GET", "/rest/api/2/serverInfo", nil, &info); errors.Is(err, errGone) || err == nil && info.Version == "" {
		return Failure("jira_address")
	} else if err != nil {
		return err
	}
	if info.DeploymentType == "Cloud" {
		return Failure("jira_cloud")
	}
	var all []jiraName
	if err := j.ask(ctx, "GET", "/rest/api/2/project", nil, &all); err != nil {
		return err
	}
	j.found = Found{NotTaken: []NotTaken{{What: "history"}, {What: "sprints"}, {What: "worklogs"}, {What: "permissions"}, {What: "workflows"}, {What: "boards"}}}
	for _, p := range all {
		if projectKey.MatchString(p.Key) && len(j.found.Projects) < mostValues {
			j.found.Projects = append(j.found.Projects, FoundProject{Key: p.Key, Name: cut(p.Name, 200)})
		}
	}
	slices.SortFunc(j.found.Projects, func(a, b FoundProject) int { return cmp.Compare(a.Key, b.Key) })
	j.options.Chosen = slices.DeleteFunc(j.options.Chosen, func(key string) bool {
		return !slices.ContainsFunc(j.found.Projects, func(p FoundProject) bool { return p.Key == key })
	})
	if len(j.options.Chosen) == 0 {
		return nil
	}
	if err := j.lookAtFields(ctx); err != nil {
		return err
	}
	has := map[string]bool{}
	for n := range j.found.Projects {
		p := &j.found.Projects[n]
		if !slices.Contains(j.options.Chosen, p.Key) {
			continue
		}
		some, err := j.search(ctx, "project = \""+p.Key+"\" order by created desc", 0, sampledIssues, []string{"*all"})
		for most := sampledIssues / 5; errors.Is(err, Failure("jira_too_much")) && most > 0; most /= 5 {
			some, err = j.search(ctx, "project = \""+p.Key+"\" order by created desc", 0, most, []string{"*all"})
		}
		if err != nil {
			return err
		}
		p.Tasks = some.Total
		j.found.Tasks += some.Total
		for _, i := range some.Issues {
			for id, value := range i.Fields {
				has[id] = has[id] || !isEmpty(value)
			}
		}
		if err := j.lookAt(ctx, *p, isTaken); err != nil {
			return err
		}
	}
	j.suggestFields(has)
	var priorities []jiraName
	if err := j.ask(ctx, "GET", "/rest/api/2/priority", nil, &priorities); err != nil {
		return err
	}
	var names []string
	for _, p := range priorities[:min(len(priorities), 200)] {
		names = append(names, p.Name)
	}
	j.mapping.intoPriorities(names)
	return nil
}

// lookAt reads the statuses of a project, and suggests where it goes.
func (j *jira) lookAt(ctx context.Context, p FoundProject, isTaken func(string) (bool, error)) error {
	if slices.ContainsFunc(j.mapping.Projects, func(is IntoProject) bool { return is.From == p.Key }) {
		return nil
	}
	var types []struct {
		Statuses []struct {
			Name           string `json:"name"`
			StatusCategory struct {
				Key string `json:"key"`
			} `json:"statusCategory"`
		} `json:"statuses"`
	}
	if err := j.ask(ctx, "GET", "/rest/api/2/project/"+p.Key+"/statuses", nil, &types); err != nil {
		return err
	}
	var names []string
	for _, t := range types {
		for _, s := range t.Statuses {
			if len(names) >= 200 || len(s.Name) > 500 || slices.Contains(names, s.Name) {
				continue
			}
			names = append(names, s.Name)
			category := categoryOf(s.Name)
			switch s.StatusCategory.Key {
			case "new":
				if category != "backlog" {
					category = "todo"
				}
			case "indeterminate":
				category = "in_progress"
			case "done":
				if category != "cancelled" {
					category = "done"
				}
			}
			j.mapping.Statuses = append(j.mapping.Statuses, IntoStatus{Project: p.Key, From: s.Name, Category: category})
		}
	}
	into := IntoProject{From: p.Key, Key: strings.ReplaceAll(p.Key, "_", ""), Name: cut(p.Name, 120)}
	into.Key = into.Key[:min(len(into.Key), 10)]
	for n := 2; ; n++ {
		taken, err := isTaken(into.Key)
		if err != nil {
			return err
		}
		if !taken && !slices.ContainsFunc(j.mapping.Projects, func(is IntoProject) bool { return is.Key == into.Key }) && (projects.New{Key: into.Key, Name: "x"}).Check() == nil {
			break
		}
		number := strconv.Itoa(n)
		into.Key = p.Key[:min(len(p.Key), 10-len(number), max(1, strings.IndexByte(p.Key+"_", '_')))] + number
	}
	j.mapping.Projects = append(j.mapping.Projects, into)
	return nil
}

func (j *jira) lookAtFields(ctx context.Context) error {
	var all []jiraField
	if err := j.ask(ctx, "GET", "/rest/api/2/field", nil, &all); err != nil {
		return err
	}
	j.custom = map[string]jiraField{}
	for _, f := range all {
		if strings.HasSuffix(f.Schema.Custom, ":gh-epic-link") {
			j.epic = f.ID
		}
		if _, ok := f.kind(); ok && f.Custom {
			j.custom[f.ID] = f
		}
	}
	return nil
}

// suggestFields takes the extra fields that are in use. A field with the same name that the workspace has is used again.
func (j *jira) suggestFields(has map[string]bool) {
	for id, f := range j.custom {
		if !has[id] || len(j.options.Fields) >= 500 || slices.ContainsFunc(j.options.Fields, func(s SourceField) bool { return s.ID == id }) {
			continue
		}
		kind, _ := f.kind()
		s := SourceField{ID: id, Name: cut(f.Name, 200), Kind: kind, As: "new"}
		if is, ok := j.here.field(Field{Name: f.Name}); ok {
			s.As = "field:" + is.ID.String()
		}
		j.options.Fields = append(j.options.Fields, s)
	}
	slices.SortFunc(j.options.Fields, func(a, b SourceField) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID)) })
}

func (j *jira) fields() []Field {
	var all []Field
	for _, s := range j.options.Fields {
		f := Field{Key: s.ID, Name: s.Name, Kind: s.Kind, Options: j.choices[s.ID]}
		if id, ok := strings.CutPrefix(s.As, "field:"); ok {
			f.ID = id
		} else if s.As != "new" {
			continue
		}
		all = append(all, f)
	}
	return all
}

type searched struct {
	Total  int         `json:"total"`
	Issues []jiraIssue `json:"issues"`
}

func (j *jira) search(ctx context.Context, query string, from, most int, fields []string) (some searched, err error) {
	err = j.ask(ctx, "POST", "/rest/api/2/search", map[string]any{"jql": query, "startAt": from, "maxResults": most, "fields": fields, "validateQuery": false}, &some)
	if errors.Is(err, errGone) {
		err = Failure("jira_address")
	}
	return some, err
}

func isEmpty(value json.RawMessage) bool {
	switch text := strings.TrimSpace(string(value)); text {
	case "", "null", `""`, "[]", "{}":
		return true
	}
	return false
}

func read[T any](fields map[string]json.RawMessage, name string) (value T) {
	_ = json.Unmarshal(fields[name], &value) // what is of another kind counts as empty
	return value
}

func readTime(text string) *time.Time {
	for _, layout := range []string{"2006-01-02T15:04:05.999-0700", time.RFC3339, time.DateOnly} {
		if at, err := time.Parse(layout, text); err == nil {
			return new(at.UTC())
		}
	}
	return nil
}

// person remembers somebody, and gives the name under which the mapping knows them.
func (j *jira) person(u *jiraUser) string {
	if u == nil {
		return ""
	}
	name := cut(cmp.Or(u.Name, u.Key, u.DisplayName), 500)
	if _, ok := j.met[name]; !ok && name != "" {
		j.met[name] = foundPerson{from: name, name: u.DisplayName, email: u.EmailAddress}
		if !slices.ContainsFunc(j.mapping.People, func(p IntoPerson) bool { return p.From == name }) && len(j.mapping.People) < mostValues {
			j.mapping.People = append(j.mapping.People, IntoPerson{From: name, Name: cut(u.DisplayName, 500), User: j.here.person(u.EmailAddress, u.DisplayName)})
		}
	}
	return name
}

func (j *jira) account(name string) *uuid.UUID {
	for _, p := range j.mapping.People {
		if p.From == name {
			return p.User
		}
	}
	return nil
}

func (j *jira) outline(ctx context.Context) ([]Outline, error) {
	if err := j.lookAtFields(ctx); err != nil {
		return nil, err
	}
	j.choices, j.lost, j.met, j.hidden = map[string][]string{}, map[string]int{}, map[string]foundPerson{}, 0
	j.desk, j.unsure, j.kept, j.listed = map[string]bool{}, nil, 0, 0
	asked := []string{"updated", "parent", "assignee", "reporter", "status", "priority", "security"}
	if j.epic != "" {
		asked = append(asked, j.epic)
	}
	var chosen []SourceField
	for _, f := range j.options.Fields {
		if (f.Kind == "select" || f.Kind == "multi_select") && f.As != "" {
			chosen, asked = append(chosen, f), append(asked, f.ID)
		}
	}
	var issues []jiraIssue
	of := map[string]string{} // project of each issue
	keys := map[string]string{}
	for _, project := range j.options.Chosen {
		var about struct {
			Kind string `json:"projectTypeKey"`
		}
		if err := j.ask(ctx, "GET", "/rest/api/2/project/"+project, nil, &about); err != nil && !errors.Is(err, errGone) {
			return nil, err
		}
		some, err := j.issuesOf(ctx, project, asked)
		if err != nil {
			return nil, err
		}
		for _, i := range some {
			if about.Kind == "service_desk" || about.Kind == "" { // better none than those that the customer must not see
				j.desk[i.ID] = true
			}
			if _, twice := of[i.ID]; !twice && issueID.MatchString(i.ID) {
				of[i.ID], keys[i.Key] = project, i.ID
				issues = append(issues, i)
			}
		}
	}
	all := make([]Outline, len(issues))
	for n, i := range issues {
		o := &all[n]
		*o = Outline{ID: i.ID, Project: of[i.ID], Name: i.Key}
		if at := strings.LastIndexByte(i.Key, '-'); at > 0 {
			if number, err := strconv.ParseInt(i.Key[at+1:], 10, 32); err == nil {
				o.Number = int32(number)
			}
		}
		// Whoever could not see it in Jira would see it here, because there is nothing like it.
		if !isEmpty(i.Fields["security"]) {
			o.ID, o.Fault = "", "restricted"
			delete(keys, i.Key)
			j.hidden++
			continue
		}
		assignee, reporter := j.person(read[*jiraUser](i.Fields, "assignee")), j.person(read[*jiraUser](i.Fields, "reporter"))
		status, priority := read[jiraName](i.Fields, "status").Name, read[jiraName](i.Fields, "priority").Name
		for _, f := range chosen {
			for _, value := range texts(i.Fields[f.ID]) {
				if len(j.choices[f.ID]) < mostChoices && !slices.Contains(j.choices[f.ID], value) {
					j.choices[f.ID] = append(j.choices[f.ID], value)
				}
			}
		}
		// The task is written again when Jira has another version of it, or when it becomes something else here.
		o.Stamp = j.stamp(read[string](i.Fields, "updated"), o.Project, assignee, reporter, status, priority)
	}
	for n, i := range issues {
		if all[n].ID == "" {
			continue
		}
		above := read[jiraName](i.Fields, "parent").Key
		if above == "" && j.epic != "" {
			above = read[string](i.Fields, j.epic)
		}
		if id, ok := keys[above]; ok {
			all[n].Parent = id
		} else {
			all[n].LostParent = above
		}
	}
	for _, project := range j.unsure {
		all = append(all, Outline{Name: project, Fault: "incomplete"})
	}
	return all, nil
}

func (j *jira) stamp(updated, project, assignee, reporter, status, priority string) string {
	parts := []any{updated, j.options.Fields, j.account(assignee), j.account(reporter)}
	for _, s := range j.mapping.Statuses {
		if s.Project == project && s.From == status {
			parts = append(parts, s)
		}
	}
	for _, p := range j.mapping.Priorities {
		if p.From == priority {
			parts = append(parts, p)
		}
	}
	text, _ := json.Marshal(parts) // nothing in it can fail
	hash := sha256.Sum256(text)
	return hex.EncodeToString(hash[:16])
}

// issuesOf names every issue of a project. While somebody deletes one, the pages shift and another one can be missed. Then
// the numbers do not agree, and it begins again.
func (j *jira) issuesOf(ctx context.Context, project string, fields []string) (all []jiraIssue, err error) {
	size := 0
	for range 3 {
		all, size = nil, 0
		for {
			some, err := j.search(ctx, "project = \""+project+"\" order by key asc", len(all), issuesInOutline, fields)
			if err != nil {
				return nil, err
			}
			all = append(all, some.Issues...)
			for _, i := range some.Issues {
				size += i.size()
			}
			if j.listed+len(all) > MostRows || j.kept+size > largestOutline {
				return nil, Failure("jira_too_much")
			}
			if len(all) == some.Total {
				j.kept, j.listed = j.kept+size, j.listed+len(all)
				return all, nil
			}
			if len(some.Issues) == 0 || len(all) > some.Total {
				break
			}
		}
	}
	j.kept, j.listed = j.kept+size, j.listed+len(all)
	j.unsure = append(j.unsure, project)
	return all, nil // the next run brings what is missing
}

func (j *jira) items(ctx context.Context, ids []string) ([]Item, error) {
	asked := []string{"summary", "description", "issuetype", "status", "priority", "assignee", "reporter", "created", "updated", "resolutiondate", "duedate",
		"labels", "components", "fixVersions", "comment", "attachment", "issuelinks", "security"}
	for _, f := range j.options.Fields {
		if f.As != "" {
			asked = append(asked, f.ID)
		}
	}
	if j.isTrial { // to say what is left out
		for id := range j.custom {
			if !slices.Contains(asked, id) {
				asked = append(asked, id)
			}
		}
	}
	type answer struct {
		issues []jiraIssue
		err    error
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	j.held.Store(0)
	var answers []chan answer
	for some := range slices.Chunk(ids, issuesWhole) {
		got := make(chan answer, 1)
		answers = append(answers, got)
		go func() {
			issues, err := j.whole(ctx, some, asked)
			got <- answer{issues, err}
		}()
	}
	var all []Item
	for _, got := range answers {
		a := <-got
		if a.err != nil {
			return nil, a.err
		}
		for _, i := range a.issues {
			item, err := j.item(ctx, i)
			if errors.Is(err, errNoRoom) {
				continue
			}
			if err != nil {
				return nil, err
			}
			all = append(all, item)
		}
	}
	return all, nil
}

// errNoRoom means that an issue does not fit into memory beside the others. The next import, which has less to do, asks for it again.
var errNoRoom = errors.New("too much at once")

// whole asks for these issues. Jira may give fewer at once than it was asked for. One that is too large is missing.
func (j *jira) whole(ctx context.Context, ids, fields []string) (all []jiraIssue, err error) {
	for seen := 0; ; {
		some, err := j.search(ctx, "id in ("+strings.Join(ids, ",")+") order by key asc", seen, len(ids), fields)
		isTooMuch := errors.Is(err, Failure("jira_too_much"))
		if isTooMuch && len(ids) == 1 {
			comments := slices.Index(fields, "comment")
			if comments < 0 {
				return nil, nil
			}
			all, err := j.whole(ctx, ids, slices.Delete(slices.Clone(fields), comments, comments+1))
			for _, i := range all {
				if i.Fields != nil {
					i.Fields["comment"] = json.RawMessage(`{"total":1}`) // item asks for them in smaller parts, and learns how many there are
				}
			}
			return all, err
		}
		if isTooMuch { // long texts; fewer at once may fit
			first, err := j.whole(ctx, ids[:len(ids)/2], fields)
			if err != nil {
				return nil, err
			}
			second, err := j.whole(ctx, ids[len(ids)/2:], fields)
			return append(first, second...), err
		}
		if err != nil {
			return nil, err
		}
		for _, i := range some.Issues {
			if size := int64(i.size()); j.held.Add(size) > largestBatch {
				j.held.Add(-size)
			} else {
				all = append(all, i)
			}
		}
		if seen += len(some.Issues); len(some.Issues) == 0 || seen >= min(some.Total, len(ids)) {
			return all, nil
		}
	}
}

func (j *jira) item(ctx context.Context, from jiraIssue) (Item, error) {
	f := from.Fields
	if !isEmpty(f["security"]) { // since the list was made
		hidden := Item{Outline: Outline{ID: from.ID}, Key: from.Key}
		hidden.leaveOut("", "restricted")
		return hidden, nil
	}
	i := Item{Outline: Outline{ID: from.ID}, Key: from.Key, Title: read[string](f, "summary"), Type: read[jiraName](f, "issuetype").Name,
		Status: read[jiraName](f, "status").Name, Priority: read[jiraName](f, "priority").Name,
		Assignee: j.person(read[*jiraUser](f, "assignee")), Author: j.person(read[*jiraUser](f, "reporter")),
		Due: readTime(read[string](f, "duedate")), Created: readTime(read[string](f, "created")), Updated: readTime(read[string](f, "updated")), Completed: readTime(read[string](f, "resolutiondate")),
		Labels: read[[]string](f, "labels"), Custom: map[string]any{}}
	for _, c := range read[[]jiraName](f, "components") {
		i.Labels = append(i.Labels, "component: "+c.Name)
	}
	for _, v := range read[[]jiraName](f, "fixVersions") {
		i.Labels = append(i.Labels, "version: "+v.Name)
	}
	i.Description = j.markdown(&i, "description", read[string](f, "description"), longestDescription)
	for _, s := range j.options.Fields {
		if value := f[s.ID]; s.As != "" && !isEmpty(value) {
			i.Custom[s.ID] = j.value(s.Kind, value)
		}
	}
	for id, field := range j.custom {
		if !isEmpty(f[id]) && !slices.ContainsFunc(j.options.Fields, func(s SourceField) bool { return s.ID == id && s.As != "" }) {
			j.lost[field.Name]++
		}
	}
	said := read[jiraComments](f, "comment")
	if j.desk[from.ID] && said.Total > 0 { // the team also writes there what the customer must not see
		i.tell("comments", "service_comments", "")
		said = jiraComments{}
	}
	size, atOnce, isCut := 0, 1000, false
	for len(said.Comments) < said.Total && len(said.Comments) < mostComments && size < largestComments {
		var more jiraComments
		err := j.ask(ctx, "GET", "/rest/api/2/issue/"+from.ID+"/comment?maxResults="+strconv.Itoa(atOnce)+"&startAt="+strconv.Itoa(len(said.Comments)), nil, &more)
		if errors.Is(err, Failure("jira_too_much")) {
			if atOnce == 1 {
				isCut = true
				break
			}
			atOnce = max(1, atOnce/4)
			continue
		}
		if err != nil && !errors.Is(err, errGone) {
			return i, err
		}
		if more.Total > 0 {
			said.Total = more.Total
		}
		if len(more.Comments) == 0 {
			break
		}
		said.Comments = append(said.Comments, more.Comments...)
		page := 0
		for _, c := range more.Comments {
			page += c.size()
		}
		size += page
		if j.held.Add(int64(page)) > largestBatch {
			return i, errNoRoom
		}
	}
	if isCut || max(len(said.Comments), said.Total) > mostComments || size >= largestComments {
		said.Comments = said.Comments[:min(len(said.Comments), mostComments)]
		i.tell("comments", "too_many_comments", "")
	}
	for _, c := range said.Comments {
		author := j.person(c.Author)
		if !isEmpty(c.Visibility) { // only some could read it there
			i.tell("comments", "restricted_comment", j.met[author].name)
			continue
		}
		comment := Comment{ID: c.ID, Author: author, Body: j.markdown(&i, "comments", c.Body, longestComment), Created: readTime(c.Created)}
		if c.Updated != c.Created {
			comment.Edited = readTime(c.Updated)
		}
		i.Comments = append(i.Comments, comment)
	}
	for _, a := range read[[]jiraFile](f, "attachment") {
		if issueID.MatchString(a.ID) {
			i.Files = append(i.Files, File{ID: a.ID, Name: a.Filename, Author: j.person(a.Author), Bytes: a.Size, Created: readTime(a.Created), open: j.file(a)})
		}
	}
	for _, l := range read[[]jiraLink](f, "issuelinks") {
		kind := "relates"
		switch name := strings.ToLower(l.Type.Name); {
		case strings.Contains(name, "block"):
			kind = "blocks"
		case strings.Contains(name, "duplicate"):
			kind = "duplicates"
		}
		if other := l.OutwardIssue; other != nil {
			i.Links = append(i.Links, Link{Kind: kind, To: other.ID, Name: other.Key})
		}
		if other := l.InwardIssue; other != nil {
			if kind != "relates" {
				kind += " by"
			}
			i.Links = append(i.Links, Link{Kind: kind, To: other.ID, Name: other.Key})
		}
	}
	return i, nil
}

func (j *jira) markdown(i *Item, field, text string, most int) string {
	if len([]rune(text)) > most {
		text = cut(text, most)
		i.tell(field, "cut", "")
	}
	w := &wiki{mention: func(name string) string {
		if person := j.account(name); person != nil {
			return "[@](user:" + person.String() + ")"
		}
		return "@" + escape(cmp.Or(j.met[name].name, name), true)
	}}
	out := w.markdown(text)
	for _, what := range w.unknown {
		i.tell(field, "markup", what)
	}
	return out
}

// file opens an attachment at the address that somebody has typed, and not at the one in the answer, which could lead elsewhere.
func (j *jira) file(a jiraFile) func(context.Context) (io.ReadCloser, error) {
	return func(ctx context.Context) (io.ReadCloser, error) {
		in, err := j.open(ctx, http.MethodGet, "/secure/attachment/"+a.ID+"/"+url.PathEscape(a.Filename), nil, longestFile)
		if failure, ok := errors.AsType[Failure](err); ok && (failure == "jira_address" || failure == "jira_token" || failure == "jira_unreachable") {
			// This file cannot be had, or nothing can any more.
			var me jiraUser
			if err := j.ask(ctx, "GET", "/rest/api/2/myself", nil, &me); err != nil {
				return nil, err
			}
			if failure == "jira_unreachable" {
				return nil, errNotNow
			}
			return nil, errGone
		}
		return in, err
	}
}

// texts gives the words in a value of an extra field, whatever it is made of.
func texts(value json.RawMessage) []string {
	var any any
	if json.Unmarshal(value, &any) != nil {
		return nil
	}
	return textsOf(any)
}

func textsOf(value any) []string {
	switch v := value.(type) {
	case string:
		if v = strings.TrimSpace(v); v != "" {
			return []string{v}
		}
	case float64:
		return []string{strconv.FormatFloat(v, 'f', -1, 64)}
	case bool:
		return []string{strconv.FormatBool(v)}
	case []any:
		var all []string
		for _, one := range v {
			all = append(all, textsOf(one)...)
		}
		return all
	case map[string]any:
		for _, name := range []string{"value", "displayName", "name", "key"} {
			if text, ok := v[name].(string); ok && text != "" {
				if child, ok := v["child"].(map[string]any); ok { // a choice below a choice
					text = strings.Join(append([]string{text}, textsOf(child)...), " / ")
				}
				return []string{text}
			}
		}
	}
	return nil
}

func (j *jira) value(kind string, value json.RawMessage) any {
	switch kind {
	case "person":
		var u jiraUser
		if json.Unmarshal(value, &u) == nil {
			return j.person(&u)
		}
	case "multi_select":
		return texts(value)
	case "date":
		if at := readTime(strings.Join(texts(value), "")); at != nil {
			return at.Format(time.DateOnly)
		}
	}
	return strings.Join(texts(value), ", ")
}

// summary is what a trial run has found out beside the tasks.
func (j *jira) summary() Found {
	j.found.NotTaken = slices.DeleteFunc(j.found.NotTaken, func(n NotTaken) bool { return n.What == "field" })
	for name, count := range j.lost {
		j.found.NotTaken = append(j.found.NotTaken, NotTaken{What: "field", Name: name, Count: count})
	}
	slices.SortStableFunc(j.found.NotTaken, func(a, b NotTaken) int { return cmp.Compare(a.Name, b.Name) })
	return j.found
}

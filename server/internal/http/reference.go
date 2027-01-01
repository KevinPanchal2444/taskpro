package http

import (
	"bytes"
	"compress/gzip"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
)

// The page for people who write scripts: made from the same description that the tests compare with the endpoints, so it
// cannot tell anything else than the server does.

//go:embed reference
var referenceFiles embed.FS

// summaries says in one sentence what an endpoint does, for all that an API token can reach.
var summaries = func() (all map[string]string) {
	source, err := referenceFiles.ReadFile("reference/summaries.json")
	if err == nil {
		err = json.Unmarshal(source, &all)
	}
	if err != nil {
		panic(err) // the file is part of the program
	}
	return all
}()

var examples = []struct{ File, Title string }{
	{"one_task.sh", "Create one task (Bash and curl)"},
	{"from_table.py", "Create tasks from a table (Python)"},
	{"from_table.ps1", "Create tasks from a table (PowerShell)"},
	{"receive.py", "Receive the messages of a webhook (Python)"},
}

func (s *Server) referencePages() {
	description := sync.OnceValues(func() ([]byte, error) { return json.Marshal(s.api.OpenAPI()) })
	style, err := referenceFiles.ReadFile("reference/page.css")
	if err != nil {
		panic(err)
	}
	s.document("GET /api/v1/openapi.json", "application/json", description)
	s.document("GET /api/docs.css", "text/css; charset=utf-8", func() ([]byte, error) { return style, nil })
	s.document("GET /api/docs", "text/html; charset=utf-8", func() ([]byte, error) {
		source, err := description()
		if err != nil {
			return nil, err
		}
		return referencePage(source, s.URL, s.Version)
	})
}

// document serves something that is the same for everybody. It is made and compressed once, when somebody asks for it.
func (s *Server) document(pattern, kind string, content func() ([]byte, error)) {
	type made struct{ plain, packed []byte }
	get := sync.OnceValues(func() (m made, err error) {
		if m.plain, err = content(); err != nil {
			return made{}, err
		}
		var small bytes.Buffer
		to, _ := gzip.NewWriterLevel(&small, gzip.BestCompression) // fails only for a wrong level
		_, _ = to.Write(m.plain)                                   // memory takes everything
		_ = to.Close()
		m.packed = small.Bytes()
		return m, nil
	})
	s.handle(pattern, func(w http.ResponseWriter, r *http.Request) {
		m, err := get()
		if err != nil {
			Fail(w, r, err)
			return
		}
		w.Header().Set("Content-Type", kind)
		w.Header().Set("Vary", "Accept-Encoding")
		out := m.plain
		if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			w.Header().Set("Content-Encoding", "gzip")
			out = m.packed
		}
		_, _ = w.Write(out) // fails only when the client is gone
	}, access.Public)
}

// What the page needs of an OpenAPI description.
type (
	schema struct {
		Ref         string             `json:"$ref"`
		Type        any                `json:"type"` // a text or a list of texts
		Format      string             `json:"format"`
		Enum        []string           `json:"enum"`
		Items       *schema            `json:"items"`
		AnyOf       []schema           `json:"anyOf"`
		Properties  map[string]*schema `json:"properties"`
		Required    []string           `json:"required"`
		Description string             `json:"description"`
		Minimum     *float64           `json:"minimum"`
		Maximum     *float64           `json:"maximum"`
		MaxItems    *int               `json:"maxItems"`
		Default     any                `json:"default"`
	}
	content struct {
		Content map[string]struct{ Schema schema } `json:"content"`
	}
	operation struct {
		Summary    string `json:"summary"`
		Parameters []struct {
			Name, In, Description string
			Required              bool
			Schema                schema
		} `json:"parameters"`
		RequestBody content            `json:"requestBody"`
		Responses   map[string]content `json:"responses"`
	}
)

// What the page shows.
type (
	piece struct{ Text, To string }
	line  struct {
		Name, About string
		Type        []piece
		Required    bool
	}
	describedEndpoint struct {
		ID, Method, Path, Summary, Scope string
		Needs                            []access.Permission
		Parameters, Body, Answer         []line
	}
	group struct {
		ID, Name  string
		Endpoints []describedEndpoint
	}
	object struct {
		Name   string
		Fields []line
	}
)

var groupNames = map[string]string{"": "Workspace", "leave": "Workspace", "task-keys": "Tasks", "task-types": "Types of tasks", "comments": "Comments", "notification-settings": "Notifications", "statuses": "Projects", "stream": "Changes", "links": "Tasks"}

func groupOf(path string) string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 3 && (parts[2] == "comments" || parts[2] == "files") {
		return strings.ToUpper(parts[2][:1]) + parts[2][1:]
	}
	if name, ok := groupNames[parts[0]]; ok {
		return name
	}
	return strings.ToUpper(parts[0][:1]) + parts[0][1:]
}

func referencePage(source []byte, server, version string) ([]byte, error) {
	var api struct {
		Paths      map[string]map[string]operation
		Components struct{ Schemas map[string]*schema }
	}
	if err := json.Unmarshal(source, &api); err != nil {
		return nil, err
	}
	b := book{schemas: api.Components.Schemas, shown: map[string]bool{}}
	groups := map[string]*group{}
	for _, path := range slices.Sorted(maps.Keys(api.Paths)) {
		for _, method := range slices.SortedFunc(maps.Keys(api.Paths[path]), byMethod) {
			op, pattern := api.Paths[path][method], strings.ToUpper(method)+" "+path
			scope := access.All().ScopeOfToken(pattern)
			if scope == "" {
				continue
			}
			short := strings.TrimPrefix(path, inWorkspace)
			e := describedEndpoint{ID: strings.Trim(strings.NewReplacer("/", "-", "{", "", "}", "").Replace(method+short), "-"), Method: strings.ToUpper(method), Path: short,
				Summary: op.Summary, Scope: scope, Needs: access.All().Endpoints[pattern], Body: b.fieldsOf(op.RequestBody)}
			for _, p := range op.Parameters {
				if p.Name != "workspace_id" {
					e.Parameters = append(e.Parameters, line{p.Name, p.Description, append(b.typeOf(p.Schema), piece{Text: limitsOf(p.Schema) + ", in the " + p.In}), p.Required})
				}
			}
			for status, answer := range op.Responses {
				if strings.HasPrefix(status, "2") {
					e.Answer = b.fieldsOf(answer)
				}
			}
			for i := range e.Answer {
				e.Answer[i].Required = false // it is always there, and nobody has to send it
			}
			name := groupOf(short)
			if groups[name] == nil {
				groups[name] = &group{ID: strings.ReplaceAll(strings.ToLower("about "+name), " ", "-"), Name: name}
			}
			groups[name].Endpoints = append(groups[name].Endpoints, e)
		}
	}
	b.named("Problem")
	data := struct {
		Server, Version string
		PerMinute       int
		Groups          []*group
		Objects         []object
		Examples        []struct{ Title, Text string }
		Kinds           []string // of events
	}{Server: server, Version: version, PerMinute: perMinuteOfToken, Kinds: feed.ForWebhooks, Groups: slices.SortedFunc(maps.Values(groups), func(a, b *group) int { return strings.Compare(a.Name, b.Name) })}
	for i := 0; i < len(b.waiting); i++ { // describing one can bring others
		data.Objects = append(data.Objects, object{b.waiting[i], b.properties(b.schemas[b.waiting[i]])})
	}
	slices.SortFunc(data.Objects, func(a, b object) int { return strings.Compare(a.Name, b.Name) })
	for _, e := range examples {
		text, err := referenceFiles.ReadFile("reference/examples/" + e.File)
		if err != nil {
			return nil, err
		}
		data.Examples = append(data.Examples, struct{ Title, Text string }{e.Title, string(text)})
	}
	page, err := template.ParseFS(referenceFiles, "reference/page.html")
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	err = page.ExecuteTemplate(&out, "page.html", data)
	return out.Bytes(), err
}

var methods = []string{"get", "post", "put", "patch", "delete"}

func byMethod(a, b string) int { return slices.Index(methods, a) - slices.Index(methods, b) }

// book notes which objects the page has to describe.
type book struct {
	schemas map[string]*schema
	shown   map[string]bool
	waiting []string
}

// named gives the link to an object.
func (b *book) named(name string) piece {
	if !b.shown[name] {
		b.shown[name] = true
		b.waiting = append(b.waiting, name)
	}
	return piece{name, name}
}

// fieldsOf describes a body. Its own schema is shown at once, and only what lies inside gets a link.
func (b *book) fieldsOf(c content) []line {
	for kind, one := range c.Content {
		if kind != "application/json" {
			return []line{{Name: kind, Type: []piece{{Text: "as it is, without JSON around it"}}, About: one.Schema.Description}}
		}
		if ref := strings.TrimPrefix(one.Schema.Ref, "#/components/schemas/"); ref != "" {
			return b.properties(b.schemas[ref])
		}
		return b.properties(&one.Schema)
	}
	return nil
}

func (b *book) properties(s *schema) (fields []line) {
	for _, name := range slices.Sorted(maps.Keys(s.Properties)) {
		p := s.Properties[name]
		fields = append(fields, line{name, p.Description, append(b.typeOf(*p), piece{Text: limitsOf(*p)}), slices.Contains(s.Required, name)})
	}
	return fields
}

func limitsOf(s schema) (text string) {
	switch {
	case s.Minimum != nil && s.Maximum != nil:
		text = fmt.Sprintf(", %v to %v", *s.Minimum, *s.Maximum)
	case s.Minimum != nil:
		text = fmt.Sprintf(", at least %v", *s.Minimum)
	case s.Maximum != nil:
		text = fmt.Sprintf(", at most %v", *s.Maximum)
	}
	if s.MaxItems != nil {
		text += fmt.Sprintf(", at most %d", *s.MaxItems)
	}
	if s.Default != nil {
		text += fmt.Sprintf(", %v if it is missing", s.Default)
	}
	return text
}

func (b *book) typeOf(s schema) []piece {
	text := func(text string) []piece { return []piece{{Text: text}} }
	if s.Ref != "" {
		return []piece{b.named(strings.TrimPrefix(s.Ref, "#/components/schemas/"))}
	}
	var kinds []string
	switch t := s.Type.(type) {
	case string:
		kinds = []string{t}
	case []any:
		for _, one := range t {
			kinds = append(kinds, fmt.Sprint(one))
		}
	}
	var out []piece
	add := func(more []piece) {
		if len(out) > 0 {
			out = append(out, piece{Text: " or "})
		}
		out = append(out, more...)
	}
	for _, one := range s.AnyOf {
		add(b.typeOf(one))
	}
	for _, kind := range kinds {
		switch {
		case kind == "array" && s.Items != nil:
			add(append(text("list of "), b.typeOf(*s.Items)...))
		case kind == "string" && len(s.Enum) > 0:
			add(text(strings.Join(s.Enum, " | ")))
		case kind == "string" && s.Format != "":
			add(text(map[string]string{"uuid": "id", "date": "day", "date-time": "moment"}[s.Format]))
		default:
			add(text(kind))
		}
	}
	if len(out) == 0 {
		return text("anything")
	}
	return out
}

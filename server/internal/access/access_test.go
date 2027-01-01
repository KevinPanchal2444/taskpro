package access

import (
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "write the guide's page about permissions again")

func TestConstantsAreTheFile(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "access.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var constants, names []string
	ast.Inspect(file, func(n ast.Node) bool {
		if spec, ok := n.(*ast.ValueSpec); ok {
			if kind, ok := spec.Type.(*ast.Ident); ok && kind.Name == "Permission" {
				value, err := strconv.Unquote(spec.Values[0].(*ast.BasicLit).Value)
				if err != nil {
					t.Fatal(err)
				}
				constants = append(constants, value)
				if plain := strings.NewReplacer(".", "", "_", "").Replace(value); !strings.EqualFold(spec.Names[0].Name, plain) {
					t.Errorf("the constant %s holds %q", spec.Names[0].Name, value)
				}
			}
		}
		return true
	})
	for _, p := range All().Permissions {
		names = append(names, string(p.Name))
	}
	if !slices.Equal(constants, names) {
		t.Errorf("access.go and permissions.json must have the same permissions in the same order:\n%v\n%v", constants, names)
	}
}

// A wrong name in permissions.json would otherwise be a right that nobody ever gets.
func TestFileFitsTogether(t *testing.T) {
	rules := All()
	for _, p := range rules.Permissions {
		if own := !strings.Contains(string(p.Name), "."); p.Allows == "" || own && p.Scope != string(p.Name) || !own && p.Scope != "workspace" && p.Scope != "project" {
			t.Errorf("%s: scope %q, allows %q", p.Name, p.Scope, p.Allows)
		}
	}
	for scope, roles := range map[string][]map[string][]string{"workspace": {rules.Workspace, rules.WorkspaceIfAllowed}, "project": {rules.Project}} {
		for _, list := range roles {
			for role, names := range list {
				for _, name := range names {
					if got := Permission(name).Scope(); got != scope {
						t.Errorf("%s has %q, whose scope is %q and not %q", role, name, got, scope)
					}
				}
			}
		}
	}
	for kind, roles := range rules.InProjects {
		for role := range rules.Workspace {
			if is := roles[role]; is != "manager" && is != "default" && is != "given" {
				t.Errorf("what %s is in a project of the kind %s: %q", role, kind, is)
			}
		}
	}
	endpoint := regexp.MustCompile(`^(GET|POST|PUT|PATCH|DELETE) /`)
	for pattern, needs := range rules.Endpoints {
		if !endpoint.MatchString(pattern) || len(needs) == 0 || slices.ContainsFunc(needs, func(p Permission) bool { return p.Scope() == "" }) {
			t.Errorf("%q needs %q; expected a method, a path and known permissions", pattern, needs)
		}
	}
}

const guide = "../../../docs/admin/en/permissions.md"

func TestGuide(t *testing.T) {
	made := page()
	if *update {
		if err := os.MkdirAll(filepath.Dir(guide), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(guide, []byte(made), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	committed, err := os.ReadFile(guide)
	if err != nil || string(committed) != made {
		t.Errorf("%s is not what permissions.json says. Nobody edits it; run: go run ./tools/dev gen (%v)", guide, err)
	}
}

func page() string {
	rules := All()
	var s strings.Builder
	s.WriteString("<!-- Made from server/internal/access/permissions.json by `go run ./tools/dev gen`. Do not edit. -->\n# Permissions\n")
	table := func(title, scope string, fixed map[string][]string, roles ...string) {
		fmt.Fprintf(&s, "\n## %s\n\n| Permission | Allows |", title)
		for _, role := range roles {
			fmt.Fprintf(&s, " %s |", strings.ToUpper(role[:1])+role[1:])
		}
		s.WriteString("\n|---|---|" + strings.Repeat(":-:|", len(roles)) + "\n")
		for _, p := range rules.Permissions {
			if p.Scope != scope {
				continue
			}
			fmt.Fprintf(&s, "| `%s` | %s |", p.Name, p.Allows)
			for _, role := range roles {
				mark := "no"
				switch name := string(p.Name); {
				case role == "guest" && p.Name == WorkspaceRead:
					mark = "own projects" // the access rules show a guest nothing else of the workspace
				case slices.Contains(fixed[role], name):
					mark = "yes"
				case scope == "workspace" && slices.Contains(rules.WorkspaceIfAllowed[role], name):
					mark = "switch"
				}
				fmt.Fprintf(&s, " %s |", mark)
			}
			s.WriteString("\n")
		}
	}
	table("In a workspace", "workspace", rules.Workspace, "owner", "admin", "member", "guest")
	s.WriteString("\n\"Switch\" means that the workspace decides whether members may do this. It is on at the beginning.\n")
	table("In a project", "project", rules.Project, "manager", "contributor", "commenter", "viewer")
	s.WriteString("\nAn archived project is read-only for everybody. A manager can bring it back.\n\n## Who is what in a project\n\n" +
		"| Role in the workspace | Project open to the workspace | Private project |\n|---|---|---|\n")
	is := map[string]string{"manager": "Manager", "default": "The project's default role", "given": "Only what they were given in the project"}
	for _, role := range []string{"owner", "admin", "member", "guest"} {
		fmt.Fprintf(&s, "| %s | %s | %s |\n", strings.ToUpper(role[:1])+role[1:], is[rules.InProjects["workspace"][role]], is[rules.InProjects["private"][role]])
	}
	s.WriteString("\nWho has a default role and one of their own gets what either allows. Owners and admins see that a private project exists, its name and " +
		"its managers, and can join it. The project sees that they joined.\n\n## Other kinds of access\n\n| Name | Who |\n|---|---|\n")
	for _, p := range rules.Permissions {
		if p.Scope == string(p.Name) {
			fmt.Fprintf(&s, "| `%s` | %s |\n", p.Name, p.Allows)
		}
	}
	return s.String()
}

func TestScopeOfToken(t *testing.T) {
	rules := All()
	for scope, endpoints := range rules.Tokens {
		if !slices.Contains(append([]string{"never"}, scopes...), scope) {
			t.Errorf("nothing uses the list %q", scope)
		}
		for _, endpoint := range endpoints {
			if _, exists := rules.Endpoints[endpoint]; !exists || strings.HasPrefix(endpoint, "GET ") != (scope == "manage") {
				t.Errorf("%s: %q does not exist, or is in no need of a list: a GET needs read, and everything else manage", scope, endpoint)
			}
		}
	}
	const w = "/api/v1/workspaces/{workspace_id}"
	for endpoint, want := range map[string]string{
		"GET " + w: "read", "GET " + w + "/tasks/{id}": "read", "POST " + w + "/tasks/query": "read", "POST " + w + "/tasks": "write", "POST " + w + "/tasks/{id}/purge": "manage",
		"PATCH " + w + "/members/{user_id}": "manage", "GET " + w + "/webhooks": "manage", "GET " + w + "/webhooks/{id}/deliveries": "manage", "PUT " + w + "/owners/{user_id}": "", "DELETE " + w: "", "GET /api/v1/me": "", "GET /api/v1/admin/providers": "", "POST /api/v1/workspaces": "",
	} {
		if got := rules.ScopeOfToken(endpoint); got != want {
			t.Errorf("%s needs %q, want %q", endpoint, got, want)
		}
		for i, scope := range scopes {
			if may := rules.TokenMay(scope, endpoint); may != (want != "" && i >= slices.Index(scopes, want)) {
				t.Errorf("%s with %s: %v", endpoint, scope, may)
			}
		}
	}
	if rules.TokenMay("", "GET "+w) || rules.TokenMay("everything", "GET "+w) {
		t.Error("an unknown scope opens something")
	}
	for endpoint, needs := range rules.Endpoints {
		if (needs[0] == OwnersManage || needs[0] == WorkspaceDelete || needs[0] == Self || needs[0] == Instance) && rules.ScopeOfToken(endpoint) != "" {
			t.Errorf("a token reaches %s", endpoint)
		}
	}
}

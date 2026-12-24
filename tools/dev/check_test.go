package main

import (
	"reflect"
	"testing"
)

func TestPageScripts(t *testing.T) {
	got := pageScripts(map[string]chunk{
		"index.html":                        {File: "start.js", Imports: []string{"_shared.js"}, DynamicImports: []string{"src/features/account/Security.tsx"}},
		"_shared.js":                        {File: "shared.js", Imports: []string{"index.html"}},
		"_fields.js":                        {File: "fields.js", Imports: []string{"_shared.js"}},
		"src/routes/SignIn.tsx":             {File: "signin.js", Imports: []string{"_fields.js", "index.html"}, IsDynamicEntry: true},
		"src/routes/Start.tsx":              {File: "choice.js", IsDynamicEntry: true},
		"src/routes/Board.tsx":              {File: "board.js", DynamicImports: []string{"src/editor/Editor.tsx"}, IsDynamicEntry: true},
		"src/editor/Editor.tsx":             {File: "editor.js", IsDynamicEntry: true},
		"src/features/account/Security.tsx": {File: "security.js", IsDynamicEntry: true},
		// What always comes with a page of somebody who is signed in.
		"src/features/account/Again.tsx": {File: "again.js", Imports: []string{"_fields.js"}},
		"src/routes/Account.tsx":         {File: "account.js"},
		"src/routes/Workspace.tsx":       {File: "workspace.js"},
	})
	want := map[string][]string{
		"index.html":                        {"start.js", "shared.js"},
		"src/routes/SignIn.tsx":             {"start.js", "signin.js", "shared.js", "fields.js"},
		"src/routes/Start.tsx":              {"start.js", "choice.js", "again.js", "shared.js", "fields.js"},
		"src/routes/Board.tsx":              {"start.js", "board.js", "workspace.js", "again.js", "shared.js", "fields.js"},
		"src/features/account/Security.tsx": {"start.js", "security.js", "account.js", "again.js", "shared.js", "fields.js"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%v", got)
	}
}

package main

import (
	"reflect"
	"testing"
)

func TestPageScripts(t *testing.T) {
	got := pageScripts(map[string]chunk{
		"index.html":                 {File: "start.js", Imports: []string{"_shared.js"}, DynamicImports: []string{"src/features/Board.tsx"}},
		"_shared.js":                 {File: "shared.js", Imports: []string{"index.html"}},
		"_fields.js":                 {File: "fields.js", Imports: []string{"_shared.js"}},
		"src/routes/signin/Page.tsx": {File: "signin.js", Imports: []string{"_fields.js", "index.html"}, IsDynamicEntry: true},
		"src/features/Board.tsx":     {File: "board.js", DynamicImports: []string{"src/editor/Editor.tsx"}, IsDynamicEntry: true},
		"src/editor/Editor.tsx":      {File: "editor.js", IsDynamicEntry: true},
	})
	want := map[string][]string{
		"index.html":                 {"start.js", "shared.js"},
		"src/routes/signin/Page.tsx": {"start.js", "signin.js", "shared.js", "fields.js"},
		"src/features/Board.tsx":     {"start.js", "board.js", "shared.js"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%v", got)
	}
}

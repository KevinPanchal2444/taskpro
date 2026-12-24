package main

import (
	"reflect"
	"testing"
)

func TestPageScripts(t *testing.T) {
	got := pageScripts(map[string]chunk{
		"index.html":                 {File: "start.js", Imports: []string{"_shared.js"}},
		"_shared.js":                 {File: "shared.js", Imports: []string{"index.html"}},
		"_fields.js":                 {File: "fields.js", Imports: []string{"_shared.js"}},
		"src/routes/signin/Page.tsx": {File: "signin.js", Imports: []string{"_fields.js", "index.html"}, IsDynamicEntry: true},
		"src/editor/Editor.tsx":      {File: "editor.js", IsDynamicEntry: true},
	})
	want := map[string][]string{
		"index.html":                 {"start.js", "shared.js"},
		"src/routes/signin/Page.tsx": {"start.js", "signin.js", "shared.js", "fields.js"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%v", got)
	}
}

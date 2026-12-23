package main

import "testing"

func TestCommitFault(t *testing.T) {
	other := "Somebody <somebody@example.com>"
	for _, c := range []struct {
		name, author, committer, message string
		ok                               bool
	}{
		{"owner", owner, owner, "Cards keep their place", true},
		{"merged on the website", owner, website, "Cards keep their place", true},
		{"other author", other, owner, "x", false},
		{"other committer", owner, other, "x", false},
		{"owner's name with another address", "Kevin Panchal <a@example.com>", owner, "x", false},
		{"co-author", owner, owner, "x\n\nCo-Authored-By: " + other, false},
		{"co-author in small letters", owner, owner, "x\n\nco-authored-by: " + other, false},
		{"tool named as maker", owner, owner, "x\n\nGenerated with a tool", false},
	} {
		if err := commitFault(c.author, c.committer, c.message); (err == nil) != c.ok {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

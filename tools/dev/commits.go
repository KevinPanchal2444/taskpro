package main

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
)

const (
	owner = "Kevin Panchal <127644091+KevinPanchal2444@users.noreply.github.com>"
	// GitHub is the committer of changes merged on its website.
	website = "GitHub <noreply@github.com>"
)

var credit = regexp.MustCompile(`(?im)^\s*co-authored-by\s*:|\bgenerated (with|by)\b`)

// commitFault says why a commit may not enter the history, or returns nil.
func commitFault(author, committer, message string) error {
	if author != owner {
		return fmt.Errorf("author is %s, must be %s", author, owner)
	}
	if committer != owner && committer != website {
		return fmt.Errorf("committer is %s, must be %s", committer, owner)
	}
	if line := credit.FindString(message); line != "" {
		return fmt.Errorf("message must not contain %q", strings.TrimSpace(line))
	}
	return nil
}

func checkHistory(root string) error {
	out, err := output(root, "git", "log", "-z", "--format=%h%x1f%an <%ae>%x1f%cn <%ce>%x1f%B")
	if err != nil {
		return err
	}
	var faults []error
	for _, commit := range strings.Split(strings.Trim(out, "\x00"), "\x00") {
		f := strings.SplitN(commit, "\x1f", 4)
		if len(f) != 4 {
			return fmt.Errorf("cannot read commit %q", commit)
		}
		if err := commitFault(f[1], f[2], f[3]); err != nil {
			faults = append(faults, fmt.Errorf("commit %s: %w", f[0], err))
		}
	}
	return errors.Join(faults...)
}

// checkNewCommit runs before a commit is made, called by .githooks/commit-msg.
func checkNewCommit(messageFile string) error {
	message, err := os.ReadFile(messageFile)
	if err != nil {
		return err
	}
	who := map[string]string{"GIT_AUTHOR_IDENT": "", "GIT_COMMITTER_IDENT": ""}
	for name := range who {
		out, err := output(".", "git", "var", name)
		if err != nil {
			return err
		}
		who[name] = out[:strings.LastIndex(out, ">")+1] // without the time
	}
	return commitFault(who["GIT_AUTHOR_IDENT"], who["GIT_COMMITTER_IDENT"], string(message))
}

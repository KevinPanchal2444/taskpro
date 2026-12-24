package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// On a new computer `go list` also tells which packages it loads. That is no part of its answer, but of its faults.
func TestOutputIsOnlyTheAnswer(t *testing.T) {
	switch os.Getenv("TASKPRO_TEST_SPEAKS") {
	case "fault":
		defer os.Exit(1)
		fallthrough
	case "answer":
		fmt.Fprintln(os.Stderr, "go: downloading")
		fmt.Println("answer")
		return
	}
	t.Setenv("TASKPRO_TEST_SPEAKS", "answer")
	out, err := output(".", os.Args[0], "-test.run=^TestOutputIsOnlyTheAnswer$")
	if err != nil || !strings.HasPrefix(out, "answer") || strings.Contains(out, "downloading") {
		t.Errorf("%q, %v", out, err)
	}
	t.Setenv("TASKPRO_TEST_SPEAKS", "fault")
	if _, err := output(".", os.Args[0], "-test.run=^TestOutputIsOnlyTheAnswer$"); err == nil || !strings.Contains(err.Error(), "downloading") || !strings.Contains(err.Error(), "answer") {
		t.Error(err)
	}
}

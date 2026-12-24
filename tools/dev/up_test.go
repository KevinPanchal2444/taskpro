package main

import (
	"os"
	"strings"
	"testing"
)

func TestSamePostgresAsInTests(t *testing.T) {
	text, err := os.ReadFile("../../server/internal/db/dbtest/dbtest.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), postgres) {
		t.Error("the example and the tests use different versions of PostgreSQL")
	}
}

package deploy

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// Nothing of the source and its history gets into the image: Docker sees only the folders that are named, and the last
// stage takes only the program.
func TestImageHoldsOnlyTheProgram(t *testing.T) {
	ignored, err := os.ReadFile("Dockerfile.dockerignore")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Fields(string(ignored))
	if lines[0] != "*" || slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, "!") && strings.Contains(l, ".git") }) {
		t.Errorf("Docker sees more than it needs: %q", lines)
	}
	stages, err := os.ReadFile("Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	var copied []string
	for line := range strings.Lines(string(stages[strings.LastIndex(string(stages), "\nFROM "):])) {
		if strings.HasPrefix(line, "COPY ") || strings.HasPrefix(line, "ADD ") {
			copied = append(copied, strings.TrimSpace(line))
		}
	}
	if want := []string{"COPY --from=program /taskpro /usr/local/bin/taskpro"}; !slices.Equal(copied, want) {
		t.Errorf("the image takes %q, want %q", copied, want)
	}
}

package files

import (
	"path"
	"strings"
	"unicode"
)

const longestName = 255

// Name makes a name out of what a client sends: without folders, and without signs that hide what the file is.
func Name(sent string) string {
	sent = path.Base(strings.ReplaceAll(strings.ToValidUTF8(sent, ""), `\`, "/"))
	name := []rune(strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, sent)))
	if len(name) == 0 || strings.Trim(string(name), "./") == "" {
		return "file"
	}
	if ending := []rune(path.Ext(string(name))); len(name) > longestName && len(ending) <= 20 {
		return string(name[:longestName-len(ending)]) + string(ending)
	}
	return string(name[:min(len(name), longestName)])
}

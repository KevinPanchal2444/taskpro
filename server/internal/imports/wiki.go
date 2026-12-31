package imports

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// wiki turns the markup of Jira into Markdown. What it does not know stays as it was written, and is told.
type wiki struct {
	mention func(name string) string // Markdown for somebody who is named
	unknown []string                 // what has no counterpart
}

var (
	blockMacro  = regexp.MustCompile(`\{(code|noformat|quote|panel)(?::([^{}\n]*))?\}`)
	wikiHeading = regexp.MustCompile(`^\s*h([1-6])\.\s*(.*)$`)
	wikiQuote   = regexp.MustCompile(`^\s*bq\.\s*(.*)$`)
	wikiList    = regexp.MustCompile(`^\s*([*#]+|-+)\s+(\S.*)$`)
	wikiRule    = regexp.MustCompile(`^\s*-{4,}\s*$`)
	wikiMacro   = regexp.MustCompile(`^\{([a-zA-Z][\w-]*)(?::[^{}\n]*)?\}`)
	wikiImage   = regexp.MustCompile(`^!([^\s!|][^!|\n]*\.\w{2,5}|https?://[^\s!|]+)(\|[^!\n]*)?!`)
	webAddress  = regexp.MustCompile(`^https?://[^\s<>"\\|\]{}]*[^\s<>"\\|\]{}'.,:;!?)*_]`)
	language    = regexp.MustCompile(`^[a-zA-Z0-9+#-]{1,20}$`)
	orderedLine = regexp.MustCompile(`^(\d{1,9})([.)])(\s|$)`)
	backquotes  = regexp.MustCompile("`+")
	onlyLine    = regexp.MustCompile(`^(=+|-+)\s*$`)
)

func (w *wiki) markdown(text string) string {
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u00a0", " ", "&nbsp;", " ").Replace(text)
	return strings.TrimSpace(strings.Join(w.blocks(text, 0), "\n\n"))
}

const signs = "!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~"

const deepestWiki = 8 // blocks in blocks, and marks in marks

// blocks takes apart what stands around other text: code, quotes and panels. Everything between them goes by lines.
func (w *wiki) blocks(text string, depth int) (all []string) {
	for text != "" {
		at := blockMacro.FindStringSubmatchIndex(text)
		if at == nil || depth > deepestWiki {
			return append(all, w.lines(text)...)
		}
		name, options := text[at[2]:at[3]], ""
		if at[4] >= 0 {
			options = text[at[4]:at[5]]
		}
		end := strings.Index(text[at[1]:], "{"+name+"}")
		if end < 0 { // it has no end, so it is text
			w.tell("{" + name + "}")
			before := text[:at[0]]
			rest := w.blocks(text[at[1]:], depth+1)
			return append(append(all, w.lines(before)...), append([]string{`{` + name + `}`}, rest...)...)
		}
		all = append(all, w.lines(text[:at[0]])...)
		inside := text[at[1] : at[1]+end]
		text = text[at[1]+end+len(name)+2:]
		switch name {
		case "code", "noformat":
			all = append(all, fenced(inside, options))
		default:
			parts := w.blocks(inside, depth+1)
			for option := range strings.SplitSeq(options, "|") {
				if title, ok := strings.CutPrefix(option, "title="); ok && strings.TrimSpace(title) != "" {
					parts = append([]string{"**" + escape(strings.TrimSpace(title), true) + "**"}, parts...)
				}
			}
			if len(parts) > 0 {
				all = append(all, before("> ", strings.Join(parts, "\n\n")))
			}
		}
	}
	return all
}

func (w *wiki) tell(what string) {
	if len(w.unknown) < 20 && !slices.Contains(w.unknown, what) {
		w.unknown = append(w.unknown, what)
	}
}

func before(sign, text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(sign+line, " ")
	}
	return strings.Join(lines, "\n")
}

func fenced(code, options string) string {
	fence := "```"
	for _, run := range backquotes.FindAllString(code, -1) {
		if len(run) >= len(fence) {
			fence = run + "`"
		}
	}
	name := ""
	for option := range strings.SplitSeq(options, "|") {
		if key, value, ok := strings.Cut(option, "="); ok && key == "language" {
			option = value
		} else if ok {
			continue
		}
		if language.MatchString(option) {
			name = strings.ToLower(option)
		}
	}
	return fence + name + "\n" + strings.Trim(code, "\n") + "\n" + fence
}

type listLine struct{ signs, text string }

// lines takes paragraphs, headings, lists and tables.
func (w *wiki) lines(text string) (all []string) {
	var paragraph []string
	var list []listLine
	var rows []string
	end := func() {
		if len(paragraph) > 0 {
			all = append(all, strings.Join(paragraph, "\\\n"))
		}
		if len(list) > 0 {
			all = append(all, listed(list))
		}
		if len(rows) > 0 {
			all = append(all, w.table(rows))
		}
		paragraph, list, rows = nil, nil, nil
	}
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimRight(line, " \t")
		plain := strings.TrimSpace(line)
		if len(rows) > 0 && !strings.HasPrefix(plain, "|") {
			end()
		}
		if found := wikiHeading.FindStringSubmatch(line); found != nil {
			end()
			if title := w.inline(found[2], 0); title != "" {
				all = append(all, strings.Repeat("#", int(found[1][0]-'0'))+" "+title)
			}
		} else if found := wikiQuote.FindStringSubmatch(line); found != nil {
			end()
			all = append(all, "> "+w.start(found[1]))
		} else if wikiRule.MatchString(line) {
			end()
			all = append(all, "---")
		} else if found := wikiList.FindStringSubmatch(line); found != nil && !(strings.HasPrefix(found[1], "--")) {
			if len(paragraph) > 0 {
				end()
			}
			list = append(list, listLine{found[1], w.start(found[2])})
		} else if strings.HasPrefix(plain, "|") && len(plain) > 1 {
			if len(rows) == 0 {
				end()
			}
			rows = append(rows, plain)
		} else if plain == "" {
			end()
		} else if len(list) > 0 { // it goes on in the same entry
			last := &list[len(list)-1]
			last.text += "\\\n" + w.start(plain)
		} else {
			paragraph = append(paragraph, w.start(plain))
		}
	}
	end()
	return all
}

// listed writes a list. In Jira each line names all its levels, such as *# for a number within a dot.
func listed(list []listLine) string {
	var out []string
	numbers := make([]int, 0, 8)
	was := ""
	for n, line := range list {
		signs := line.signs
		if len(signs) > 6 {
			signs = signs[:6]
		}
		if n == 0 { // nothing can stand below an entry that is not there
			signs = signs[len(signs)-1:]
		} else if len(signs) > len(was)+1 {
			signs = signs[:len(was)] + signs[len(signs)-1:]
		}
		numbers = append(numbers[:min(len(numbers), len(signs))], make([]int, max(0, len(signs)-len(numbers)))...)
		if len(was) < len(signs) || was[:len(signs)] != signs {
			numbers[len(signs)-1] = 0
		}
		numbers[len(signs)-1]++
		indent := ""
		for _, sign := range signs[:len(signs)-1] {
			indent += map[bool]string{true: "   ", false: "  "}[sign == '#']
		}
		sign, more := "- ", "  "
		if signs[len(signs)-1] == '#' {
			sign, more = "1. ", "   " // the first number counts, and Markdown counts on
		}
		out = append(out, indent+sign+strings.ReplaceAll(line.text, "\n", "\n"+indent+more))
		was = signs
	}
	return strings.Join(out, "\n")
}

func (w *wiki) table(rows []string) string {
	var out []string
	columns := 0
	var all [][]string
	hasHead := strings.HasPrefix(rows[0], "||")
	for _, row := range rows {
		cells := cellsOf(row)
		for i, cell := range cells {
			cells[i] = strings.ReplaceAll(w.start(strings.TrimSpace(cell)), "|", `\|`)
		}
		columns = max(columns, len(cells))
		all = append(all, cells)
	}
	if !hasHead {
		all = append([][]string{nil}, all...)
	}
	for n, cells := range all {
		cells = append(cells, make([]string, columns-len(cells))...)
		out = append(out, "| "+strings.Join(cells, " | ")+" |")
		if n == 0 {
			out = append(out, "|"+strings.Repeat(" --- |", columns))
		}
	}
	return strings.Join(out, "\n")
}

// cellsOf divides a row at | and ||, but not within a link, a picture or a macro.
func cellsOf(row string) (cells []string) {
	row = strings.TrimLeft(row, "|")
	row = strings.TrimRight(strings.TrimRight(row, " "), "|")
	from, open, closed := 0, 0, strings.LastIndexAny(row, "]}")
	for i := 0; i < len(row); i++ {
		switch row[i] {
		case '\\':
			i++
		case '[', '{':
			open++
		case ']', '}':
			open = max(0, open-1)
		case '|':
			if open > 0 && i < closed {
				continue
			}
			cells = append(cells, row[from:i])
			for i+1 < len(row) && row[i+1] == '|' && row[from] != '|' {
				i++
			}
			from, open = i+1, 0
		}
	}
	return append(cells, row[min(from, len(row)):])
}

// start is a line of text. Its first sign must not make a heading or a list out of it.
func (w *wiki) start(text string) string {
	out := w.inline(text, 0)
	switch {
	case out == "":
	case strings.ContainsRune("#>+", rune(out[0])), strings.HasPrefix(out, "- "), onlyLine.MatchString(out):
		return `\` + out
	}
	if found := orderedLine.FindStringSubmatchIndex(out); found != nil {
		return out[:found[4]] + `\` + out[found[4]:]
	}
	return out
}

// marks of Jira, and what stands for them in Markdown. Nothing does for the last three.
var marks = map[byte]string{'*': "**", '_': "*", '-': "~~", '+': "", '^': "", '~': ""}

func (w *wiki) inline(text string, depth int) string {
	var out strings.Builder
	var endless [256]bool // signs that nothing closes any more, so that nobody looks for it again
	from := 0             // of the plain text that waits
	plain := func(to int) {
		out.WriteString(escape(text[from:to], isEdge(text, from, to)))
	}
	replace := func(at, end int, by string) int {
		plain(at)
		out.WriteString(by)
		from = end
		return end
	}
	for i := 0; i < len(text); {
		rest := text[i:]
		switch c := text[i]; {
		case strings.HasPrefix(rest, `\\`):
			i = replace(i, i+2, "\\\n")
		case c == '\\' && len(rest) > 1 && strings.IndexByte(signs, rest[1]) >= 0:
			i = replace(i, i+2, escape(rest[1:2], true))
		case strings.HasPrefix(rest, "{{"):
			end := -1
			if !endless[c] {
				end = strings.Index(rest, "}}")
				endless[c] = end < 0
			}
			if end > 2 {
				i = replace(i, i+end+2, asCode(rest[2:end]))
			} else {
				i += 2
			}
		case strings.HasPrefix(rest, "http"):
			address := ""
			if !isWordBefore(text, i) { // first, because an address can be as long as the text
				address = webAddress.FindString(rest)
			}
			if address != "" {
				i = replace(i, i+len(address), "<"+address+">")
			} else {
				i++
			}
		case c == '[' && !endless[c]:
			endless[c] = strings.IndexByte(rest, ']') < 0
			if by, length := w.link(rest, depth); length > 0 {
				i = replace(i, i+length, by)
			} else {
				i++
			}
		case c == '!':
			if found := wikiImage.FindStringSubmatch(rest); found != nil && !isWordBefore(text, i) {
				name := escape(found[1], true)
				if strings.HasPrefix(found[1], "http") {
					name = "<" + found[1] + ">"
				}
				i = replace(i, i+len(found[0]), name)
			} else {
				i++
			}
		case c == '{':
			found := wikiMacro.FindStringSubmatch(rest)
			if found == nil {
				i++
				continue
			}
			if name := strings.ToLower(found[1]); name == "color" || name == "anchor" {
				i = replace(i, i+len(found[0]), "")
				continue
			}
			w.tell("{" + found[1] + "}")
			i += len(found[0])
		case strings.HasPrefix(rest, "??"):
			if end := strings.Index(rest[2:], "??"); end > 0 && depth < deepestWiki {
				i = replace(i, i+end+4, "*"+w.inline(strings.TrimSpace(rest[2:2+end]), depth+1)+"*")
			} else {
				i += 2
			}
		default:
			by, isMark := marks[c]
			if !isMark || depth >= deepestWiki || isWordBefore(text, i) {
				i++
				continue
			}
			end := -1
			if canOpen(rest) && !endless[c] {
				end = endOfMark(rest)
				endless[c] = end < 0
			}
			if end < 0 {
				i++
				continue
			}
			inside := w.inline(rest[1:end], depth+1)
			if strings.TrimSpace(inside) == "" {
				i++
				continue
			}
			i = replace(i, i+end+1, by+inside+by)
		}
	}
	plain(len(text))
	return out.String()
}

func isEdge(text string, from, to int) bool { return from == 0 && to == len(text) }

func isWordBefore(text string, i int) bool {
	r, _ := utf8.DecodeLastRuneInString(text[:i])
	return i > 0 && (unicode.IsLetter(r) || unicode.IsDigit(r))
}

func canOpen(text string) bool {
	next, _ := utf8.DecodeRuneInString(text[1:])
	return len(text) >= 3 && !unicode.IsSpace(next) && text[1] != text[0]
}

// endOfMark finds the sign that closes the one at the beginning. Like in Jira, it stands right after a word and before none.
func endOfMark(text string) int {
	for i := 2; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case text[0]:
			last, _ := utf8.DecodeLastRuneInString(text[:i])
			next, _ := utf8.DecodeRuneInString(text[i+1:])
			if !unicode.IsSpace(last) && last != rune(text[0]) && (i+1 == len(text) || !unicode.IsLetter(next) && !unicode.IsDigit(next) && next != rune(text[0])) {
				return i
			}
		}
	}
	return -1
}

func asCode(text string) string {
	fence := "`"
	for _, run := range backquotes.FindAllString(text, -1) {
		if len(run) >= len(fence) {
			fence = run + "`"
		}
	}
	if len(fence) > 1 {
		return fence + " " + text + " " + fence
	}
	return fence + text + fence
}

// link takes [text|address], [address], [~name], [^file] and [#place]. The length is 0 if it is none of them.
func (w *wiki) link(text string, depth int) (by string, length int) {
	end := strings.IndexByte(text, ']')
	if end < 2 || strings.ContainsAny(text[1:end], "[\n") {
		return "", 0
	}
	inside := text[1:end]
	switch inside[0] {
	case '~':
		return w.mention(strings.TrimPrefix(inside[1:], "accountid:")), end + 1
	case '^':
		return escape(inside[1:], true), end + 1
	}
	parts := strings.Split(inside, "|")
	name, address := "", strings.TrimSpace(parts[0])
	if len(parts) > 1 {
		name, address = strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
	}
	isOpened := webAddress.FindString(address) != "" && !strings.ContainsAny(address, " <>") || strings.HasPrefix(address, "mailto:") && !strings.ContainsAny(address, " <>")
	switch {
	case isOpened && (name == "" || name == address):
		return "<" + address + ">", end + 1
	case isOpened:
		return "[" + w.inline(name, depth+1) + "](<" + address + ">)", end + 1
	case strings.HasPrefix(address, "#") && len(address) > 1:
		if name == "" {
			name = address[1:]
		}
		return w.inline(name, depth+1), end + 1
	}
	return "", 0
}

// escape keeps signs from meaning something in Markdown.
func escape(text string, isAll bool) string {
	var out strings.Builder
	for i := 0; i < len(text); i++ {
		c := text[i]
		is := strings.IndexByte("\\`*[]<", c) >= 0
		switch c {
		case '_': // within a word it means nothing
			next, _ := utf8.DecodeRuneInString(text[i+1:])
			is = !isWordBefore(text, i) || !unicode.IsLetter(next) && !unicode.IsDigit(next) || !isAll && (i == 0 || i == len(text)-1)
		case '~':
			is = i+1 < len(text) && text[i+1] == '~' || i > 0 && text[i-1] == '~'
		case '&':
			is = i+1 < len(text) && (text[i+1] == '#' || unicode.IsLetter(rune(text[i+1])))
		}
		if is {
			out.WriteByte('\\')
		}
		out.WriteByte(c)
	}
	return out.String()
}

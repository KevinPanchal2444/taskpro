package imports

import (
	"bytes"
	"encoding/binary"
	"encoding/csv"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

const (
	MostRows      = 50_000
	mostColumns   = 200
	LargestTable  = 50e6 // bytes
	previewedRows = 10
)

// Reasons why a table cannot be read at all.
var (
	errTooManyRows    = errors.New("too_many_rows")
	errTooManyColumns = errors.New("too_many_columns")
	errNoTable        = errors.New("no_table")
)

// Format says how a table is written. What is empty in a request is found out.
type Format struct {
	Charset   string `json:"charset,omitempty" enum:"utf-8,utf-16le,utf-16be,windows-1250,windows-1251,windows-1252,windows-1254"`
	Separator string `json:"separator,omitempty" enum:"comma,semicolon,tab,pipe"`
	Dates     string `json:"dates,omitempty" enum:"ymd,dmy,mdy" doc:"The order of day, month and year"`
}

var charsets = map[string]*charmap.Charmap{"windows-1250": charmap.Windows1250, "windows-1251": charmap.Windows1251, "windows-1252": charmap.Windows1252, "windows-1254": charmap.Windows1254}

// The first one counts if two fit equally well.
var separators = []struct {
	name string
	sign rune
}{{"comma", ','}, {"semicolon", ';'}, {"tab", '\t'}, {"pipe", '|'}}

// table is a file with its first line as the names of the columns.
type table struct {
	Format
	columns []string
	rows    []line
}

type line struct {
	number int // where it begins in the file, from 1
	cells  []string
}

func (l line) cell(i int) string {
	if i < 0 || i >= len(l.cells) {
		return ""
	}
	return l.cells[i]
}

// readTable finds out what f leaves open. The dates are found out later, because only some columns have any.
func readTable(content []byte, f Format) (*table, error) {
	text, charset := decode(content, f.Charset)
	t := &table{Format: Format{Charset: charset, Separator: f.Separator, Dates: f.Dates}}
	skipped := 0
	// Excel writes and reads this line, so that others know the separator.
	if first, rest, ok := strings.Cut(text, "\n"); ok && len(strings.TrimSpace(first)) == 5 && strings.HasPrefix(strings.ToLower(first), "sep=") {
		text, skipped = rest, 1
	}
	if t.Separator == "" {
		t.Separator = findSeparator(text)
	}
	in, row := reader(text, t.Separator)
	for {
		row.cells = 0
		cells, err := in.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if errors.Is(err, errTooManyColumns) || len(cells) > mostColumns {
			return nil, errTooManyColumns
		}
		if err != nil {
			return nil, errNoTable
		}
		at, _ := in.FieldPos(0)
		if strings.TrimSpace(strings.Join(cells, "")) == "" {
			continue
		}
		if t.columns == nil {
			for _, name := range cells {
				t.columns = append(t.columns, strings.TrimSpace(name))
			}
			continue
		}
		if len(t.rows) == MostRows {
			return nil, errTooManyRows
		}
		t.rows = append(t.rows, line{at + skipped, cells})
	}
	if t.columns == nil {
		return nil, errNoTable
	}
	return t, nil
}

// oneRow ends the reading when a row has far more separators than any table. The reader of Go keeps about 50 bytes for each
// cell of a row before anybody can count them, so a small file could fill the memory.
type oneRow struct {
	io.Reader
	sign  byte
	cells int // since somebody has set it to 0
}

const mostSeparators = 100_000 // also those within a long text

func (r *oneRow) Read(p []byte) (int, error) {
	if r.cells > mostSeparators {
		return 0, errTooManyColumns
	}
	n, err := r.Reader.Read(p)
	r.cells += bytes.Count(p[:n], []byte{r.sign})
	return n, err
}

func reader(text, separator string) (*csv.Reader, *oneRow) {
	row := &oneRow{Reader: strings.NewReader(text), sign: ','}
	in := csv.NewReader(row)
	in.FieldsPerRecord, in.LazyQuotes = -1, true
	for _, s := range separators {
		if s.name == separator {
			in.Comma, row.sign = s.sign, byte(s.sign) // #nosec G115 -- all four are ASCII
		}
	}
	return in, row
}

// decode gives the text as UTF-8, without signs that PostgreSQL cannot store.
func decode(content []byte, charset string) (text, used string) {
	marks := []struct{ charset, mark string }{{"utf-8", "\xEF\xBB\xBF"}, {"utf-16le", "\xFF\xFE"}, {"utf-16be", "\xFE\xFF"}}
	if charset == "" {
		for _, m := range marks {
			if bytes.HasPrefix(content, []byte(m.mark)) {
				charset = m.charset
			}
		}
	}
	if charset == "" {
		if charset = "utf-8"; !utf8.Valid(content) {
			charset = "windows-1252" // what Excel writes in Western Europe and America
		}
	}
	for _, m := range marks {
		if m.charset == charset {
			content = bytes.TrimPrefix(content, []byte(m.mark))
		}
	}
	switch charset {
	case "utf-8":
		text = string(content)
	case "utf-16le", "utf-16be":
		var order binary.ByteOrder = binary.LittleEndian
		if charset == "utf-16be" {
			order = binary.BigEndian
		}
		units := make([]uint16, len(content)/2)
		for i := range units {
			units[i] = order.Uint16(content[2*i:])
		}
		text = string(utf16.Decode(units))
	default:
		known := charsets[charset]
		var out strings.Builder
		for _, b := range content {
			out.WriteRune(known.DecodeByte(b))
		}
		text = out.String()
	}
	return strings.ReplaceAll(strings.ToValidUTF8(text, "�"), "\x00", ""), charset
}

// findSeparator takes the one with which most of the first rows have as many cells as the names of the columns.
func findSeparator(text string) string {
	best, most := "comma", 0
	for _, s := range separators {
		in, row := reader(text, s.name)
		columns, score := 0, 0
		for range 50 {
			row.cells = 0
			cells, err := in.Read()
			if err != nil {
				break
			}
			if columns == 0 {
				columns = len(cells)
			}
			if columns > 1 && len(cells) == columns {
				score += 10 + min(columns, 9)
			}
		}
		if score > most {
			best, most = s.name, score
		}
	}
	return best
}

// day matches 2026-12-31, 31.12.2026, 12/31/26 and what may follow: a time of the day.
var day = regexp.MustCompile(`^(\d{1,4})([-./])\s?(\d{1,2})[-./]\s?(\d{1,4})\.?(?:[T,\s]+(.+))?$`)

// findDates looks at all dates of a table. sure is false if each of them could be read in two ways.
func findDates(values []string) (order string, sure bool) {
	first, second, dots := 0, 0, false
	for _, value := range values {
		p := day.FindStringSubmatch(strings.TrimSpace(value))
		if p == nil {
			continue
		}
		if len(p[1]) == 4 {
			return "ymd", true
		}
		a, _ := strconv.Atoi(p[1])
		b, _ := strconv.Atoi(p[3])
		first, second, dots = max(first, a), max(second, b), dots || p[2] == "."
	}
	switch {
	case first > 12 || first > 0 && dots:
		return "dmy", true
	case second > 12:
		return "mdy", true
	case first == 0:
		return "ymd", true // no date at all
	}
	return "dmy", false
}

var hours = []string{"15:04:05.999999999Z07:00", "15:04:05Z0700", "15:04:05", "15:04", "3:04:05 PM", "3:04 PM", "15:04:05 -0700", "15:04:05 MST"}

// readDate gives the moment. Without a time it is the beginning of the day in UTC.
func readDate(value, order string) (time.Time, bool) {
	p := day.FindStringSubmatch(strings.TrimSpace(value))
	if p == nil {
		return time.Time{}, false
	}
	y, m, d := p[1], p[3], p[4]
	if len(p[1]) != 4 {
		if d, m, y = p[1], p[3], p[4]; order == "mdy" {
			d, m = m, d
		}
	}
	if len(y) == 2 {
		y = "20" + y
	}
	at, err := time.Parse("2006-1-2", y+"-"+strings.TrimLeft(m, "0")+"-"+strings.TrimLeft(d, "0"))
	if err != nil || at.Year() < 1900 {
		return time.Time{}, false
	}
	clock := strings.ToUpper(strings.TrimSpace(p[5]))
	if clock == "" {
		return at, true
	}
	for _, form := range hours {
		if t, err := time.Parse(form, clock); err == nil {
			return time.Date(at.Year(), at.Month(), at.Day(), t.Hour(), t.Minute(), t.Second(), 0, t.Location()).UTC(), true
		}
	}
	return time.Time{}, false
}

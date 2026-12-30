package http

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
)

const (
	searchesPerMinute = 60
	mostHits          = 50
	mostSearchWords   = 8
	longestPassage    = 300
)

func (s *Server) searchEndpoint() {
	workspaceEndpoint(s, "GET", "/search", access.WorkspaceRead, func(ctx context.Context, who db.Who, run func(*db.Tx) error) error {
		// Each one weighs as much as several of the requests that a person may send in a minute.
		if err := s.limits.count("search "+who.User.String(), perMinute/searchesPerMinute); err != nil {
			return err
		}
		if err := s.searches.enter(ctx, who.User.String()); err != nil {
			return err
		}
		defer s.searches.leave(who.User.String())
		return s.DB.Search(ctx, who, run)
	}, search)
}

// Mark is a found word in a text.
type Mark struct {
	Start int `json:"start" doc:"Where the word begins, counted from 0 in UTF-16 code units, as JavaScript counts"`
	End   int `json:"end" doc:"Where it has ended, counted in the same way"`
}

type SearchHit struct {
	TaskItem
	TitleMarks   []Mark     `json:"title_marks" doc:"The found words in the title"`
	CommentID    *uuid.UUID `json:"comment_id" nullable:"true" doc:"The comment from which the passage comes. null: it comes from the description"`
	Passage      string     `json:"passage" doc:"A piece of the text, as it was written and without marks. Never HTML. Empty if the task has no description"`
	PassageMarks []Mark     `json:"passage_marks" doc:"The found words in the passage"`
}

type searchAnswer struct {
	Body struct {
		Items      []SearchHit `json:"items" doc:"At most 50. First the task that has this key or number, then hits in the title, in the description and in a comment; of equal ones the newest first"`
		Meant      *string     `json:"meant" doc:"The present key of the one task that has the key, an old key or the number that was searched for. It is the first of the items"`
		OnlyNewest bool        `json:"only_newest" doc:"The words are so common that only the newest hits were ranked"`
	}
}

func search(ctx context.Context, tx *db.Tx, in *struct {
	Q        string    `query:"q" maxLength:"200" doc:"Up to eight words, which must all occur. The last one may be incomplete from two letters on. \"Quotation marks\" find exactly these words in this order. A key such as OPS-12 or a number finds the task"`
	Project  uuid.UUID `query:"project_id" doc:"Only in this project"`
	Category string    `query:"status_category" enum:"backlog,todo,in_progress,done,cancelled" doc:"Only tasks whose status is of this kind"`
	Assignee uuid.UUID `query:"assignee_id" doc:"Only tasks of this person"`
}) (*searchAnswer, error) {
	project, category, assignee := given(in.Project), given(in.Category), given(in.Assignee)
	var out searchAnswer
	out.Body.Items = []SearchHit{}
	words, err := searchWords(in.Q)
	if err != nil || words.all == "" {
		return &out, err
	}
	ids, err := tasksMeant(ctx, tx, in.Q)
	if err != nil {
		return nil, err
	}
	if len(ids) > 0 {
		if ids, err = tx.FilterTasks(ctx, gen.FilterTasksParams{Ids: ids, Project: project, Category: category, Assignee: assignee}); err != nil {
			return nil, err
		}
	}
	isMeant := len(ids) == 1
	found, err := tx.SearchTasks(ctx, gen.SearchTasksParams{Words: words.all, Project: project, Category: category, Assignee: assignee})
	if err != nil {
		return nil, err
	}
	comments, from := map[uuid.UUID]*uuid.UUID{}, []uuid.UUID{}
	for _, f := range found {
		comments[f.TaskID], out.Body.OnlyNewest = given(f.CommentID), f.OnlyNewest
		from = append(from, f.CommentID)
		if !slices.Contains(ids, f.TaskID) {
			ids = append(ids, f.TaskID)
		}
	}
	ids = ids[:min(len(ids), mostHits)]
	items, err := taskItems(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	passages, err := tx.Passages(ctx, gen.PassagesParams{Words: words.all, AnyWord: words.each, Together: words.together, Found: words.one, Tasks: ids, Comments: from})
	if err != nil {
		return nil, err
	}
	texts := map[uuid.UUID]gen.PassagesRow{}
	for _, p := range passages {
		texts[p.ID] = p
	}
	for _, item := range items {
		hit := SearchHit{TaskItem: item, CommentID: comments[item.ID]}
		_, hit.TitleMarks = marked(texts[item.ID].Title, len(texts[item.ID].Title))
		hit.Passage, hit.PassageMarks = marked(texts[item.ID].Passage, longestPassage)
		out.Body.Items = append(out.Body.Items, hit)
	}
	if isMeant && len(items) > 0 {
		out.Body.Meant = &items[0].Key
	}
	return &out, nil
}

// given is nil for a filter that was not sent.
func given[T comparable](value T) *T {
	if value == *new(T) {
		return nil
	}
	return &value
}

var taskNumber = regexp.MustCompile(`^[1-9][0-9]{0,8}$`)

// tasksMeant finds the task with this key, or those with this number.
func tasksMeant(ctx context.Context, tx *db.Tx, q string) ([]uuid.UUID, error) {
	q = strings.ToUpper(strings.TrimSpace(q))
	if parts := taskKey.FindStringSubmatch(q); parts != nil {
		number, err := strconv.ParseInt(parts[2], 10, 32)
		if err != nil {
			return nil, err
		}
		id, err := tx.TaskByKey(ctx, gen.TaskByKeyParams{Key: parts[1], Number: int32(number)})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return []uuid.UUID{id}, err
	}
	if !taskNumber.MatchString(q) {
		return nil, nil
	}
	number, err := strconv.ParseInt(q, 10, 32)
	if err != nil {
		return nil, err
	}
	return tx.TasksWithNumber(ctx, int32(number))
}

var (
	oneQuote = strings.NewReplacer("“", `"`, "”", `"`, "„", `"`) // phones write these by themselves
	inQuery  = strings.NewReplacer(`\`, `\\`, `'`, `''`)
)

// wanted is what somebody searches for. Without a word all of it is empty.
type wanted struct {
	all, each     string // for to_tsquery: all words must occur, or each one counts alone
	together, one string // regular expressions of PostgreSQL that find in a text all words after each other, or one of them
}

const (
	noWord  = `[^[:alnum:]]` // unlike \W also an underscore, as the search sees it
	wordEnd = `(?![[:alnum:]])`
)

func searchWords(q string) (w wanted, err error) {
	var parts, places []string
	count, open := 0, false // open: the last part is a word that may be incomplete
	pieces := strings.Split(oneQuote.Replace(strings.ToValidUTF8(q, " ")), `"`)
	for i, piece := range pieces {
		var words, plain []string
		for word := range strings.FieldsFuncSeq(piece, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
			if strings.ContainsFunc(word, isWordRune) {
				words = append(words, inQuery.Replace(word))
				plain = append(plain, regexp.QuoteMeta(strings.TrimFunc(word, func(r rune) bool { return !isWordRune(r) })))
			}
		}
		if len(words) == 0 {
			continue
		}
		count += len(words)
		if open = i%2 == 0 || i == len(pieces)-1; open { // without its second mark a phrase is still being typed
			for _, word := range words {
				parts = append(parts, "'"+word+"'")
			}
			places = append(places, plain...)
		} else {
			parts = append(parts, "'"+strings.Join(words, " ")+"'")
			places = append(places, strings.Join(plain, noWord+"+"))
		}
	}
	if count > mostSearchWords {
		return w, Fault{Code: ValidationFailed, Fields: []FieldFault{{"q", "too_many", "Search for eight words at most"}}}
	}
	if len(parts) == 0 {
		return w, nil
	}
	for i := range places {
		places[i] += wordEnd
	}
	if open {
		letters := 0
		for _, r := range parts[len(parts)-1] {
			if isWordRune(r) {
				letters++
			}
		}
		if letters >= 2 {
			parts[len(parts)-1] += ":*"
			places[len(places)-1] = strings.TrimSuffix(places[len(places)-1], wordEnd)
		}
	}
	const begin = "(?i)(?:^|" + noWord + ")(?:"
	return wanted{strings.Join(parts, " & "), strings.Join(parts, " | "),
		begin + strings.Join(places, noWord+"+") + ")", begin + strings.Join(places, "|") + ")"}, nil
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }

// marked takes the characters around the found words out of a text and says where these stand. A text with more than most
// characters, because it has no spaces, is cut near the first one.
func marked(text string, most int) (string, []Mark) {
	all, marks := []rune(text), []Mark{}
	if len(all) > most {
		from := 0
		for i, r := range all {
			if r == 1 {
				from = max(0, min(i-most/3, len(all)-most))
				break
			}
		}
		all = all[from : from+most]
	}
	var out strings.Builder
	at, start := 0, -1
	for _, r := range all {
		switch r {
		case 1:
			start = at
			continue
		case 2:
			if start >= 0 {
				marks = append(marks, Mark{start, at})
			}
			start = -1
			continue
		case 3:
			r = '<'
		}
		out.WriteRune(r)
		at += utf16.RuneLen(r)
	}
	if start >= 0 && start < at {
		marks = append(marks, Mark{start, at})
	}
	return out.String(), marks
}

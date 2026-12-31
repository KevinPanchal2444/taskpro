package imports

import (
	"encoding/json"
	"slices"
)

// ImportProblem says what of the source does not come over as it is. The page has a sentence for each Code.
type ImportProblem struct {
	Line    int    `json:"line,omitempty" doc:"In the file, if it is a table"`
	Name    string `json:"name,omitempty" doc:"What the source calls the task"`
	Field   string `json:"field,omitempty"`
	Code    string `json:"code"`
	Value   string `json:"value,omitempty" doc:"What stands in the source, at most 200 characters"`
	LeftOut bool   `json:"left_out,omitempty" doc:"The whole task does not come over. Otherwise only this value"`
}

const longestValue = 200

func short(value string) string {
	if letters := []rune(value); len(letters) > longestValue {
		return string(letters[:longestValue-1]) + "…"
	}
	return value
}

func (i *Item) tell(field, code, value string) {
	i.Problems = append(i.Problems, ImportProblem{Line: i.Line, Name: short(i.name()), Field: field, Code: code, Value: short(value)})
}

func (i *Item) leaveOut(field, code string) {
	i.tell(field, code, "")
	i.Problems[len(i.Problems)-1].LeftOut = true
}

func (i *Item) isLeftOut() bool {
	return slices.ContainsFunc(i.Problems, func(p ImportProblem) bool { return p.LeftOut })
}

func stored(problems []ImportProblem) (*string, error) {
	if len(problems) == 0 {
		return nil, nil
	}
	text, err := json.Marshal(problems)
	if err != nil {
		return nil, err
	}
	return new(string(text)), nil
}

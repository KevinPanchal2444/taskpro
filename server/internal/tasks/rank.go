package tasks

import "strings"

// A rank is a text whose bytes give the place of a task in the manual order of its project. A move changes only the task
// that moves, because there is always room between two ranks. None ends in 0, or nothing would fit before it.
const (
	digits = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	width  = 8
	step   = 62 * 62 * 62 * 62
	top    = step * step
)

// between gives a rank between two others. "" means that there is none on that side. before must be less than after.
func between(before, after string) string {
	switch {
	case before == "" && after == "":
		return encode(top / 2)
	case after == "":
		if n := decode(before) + step; n < top {
			return encode(n)
		}
	case before == "":
		if n := decode(after) - step; n > 0 {
			return encode(n)
		}
	}
	return middle(before, after)
}

// IsRank tells whether a text from elsewhere can be a rank.
func IsRank(text string) bool {
	return text != "" && len(text) <= longestRank && !strings.HasSuffix(text, "0") && strings.Trim(text, digits) == ""
}

// After gives a rank behind the last one, which is "" if there is none.
func After(last string) string { return between(last, "") }

func middle(before, after string) string {
	var out strings.Builder
	for i := 0; ; i++ {
		x, y := 0, len(digits)
		if i < len(before) {
			x = strings.IndexByte(digits, before[i])
		}
		if after != "" {
			y = 0
			if i < len(after) {
				y = strings.IndexByte(digits, after[i])
			}
		}
		if y-x > 1 {
			out.WriteByte(digits[(x+y)/2])
			return out.String()
		}
		out.WriteByte(digits[x])
		if x != y {
			after = "" // from here on everything is before it
		}
	}
}

func encode(n int) string {
	var out [width]byte
	for i := width - 1; i >= 0; i-- {
		out[i] = digits[n%62]
		n /= 62
	}
	return strings.TrimRight(string(out[:]), "0")
}

func decode(rank string) (n int) {
	for i := range width {
		n *= 62
		if i < len(rank) {
			n += strings.IndexByte(digits, rank[i])
		}
	}
	return n
}

// longestRank is far more than an order needs. Only moving to the same spot again and again gets there.
const longestRank = 32

// spread gives ranks to n tasks with the same room between all of them.
func spread(n int) []string {
	ranks := make([]string, n)
	for i := range ranks {
		ranks[i] = encode(top / (n + 1) * (i + 1))
	}
	return ranks
}

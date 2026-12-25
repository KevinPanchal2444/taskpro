package tasks

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestRanks(t *testing.T) {
	text, err := os.ReadFile("../../../testdata/ranks.json")
	if err != nil {
		t.Fatal(err)
	}
	var samples []struct{ Before, After, Rank string }
	if err := json.Unmarshal(text, &samples); err != nil || len(samples) < 50 {
		t.Fatal(len(samples), err)
	}
	for _, s := range samples {
		if got := between(s.Before, s.After); got != s.Rank {
			t.Errorf("between %q and %q: %q, want %q", s.Before, s.After, got, s.Rank)
		}
	}

	// Anywhere at random, and always at the same place, which makes the longest ranks.
	random := rand.New(rand.NewPCG(1, 2))
	for name, place := range map[string]func(n int) int{"random": func(n int) int { return random.IntN(n + 1) }, "first": func(int) int { return 0 },
		"last": func(n int) int { return n }, "second": func(n int) int { return min(n, 1) }} {
		var ranks []string
		for range 3000 {
			i, before, after := place(len(ranks)), "", ""
			if i > 0 {
				before = ranks[i-1]
			}
			if i < len(ranks) {
				after = ranks[i]
			}
			r := between(before, after)
			if r <= before || after != "" && r >= after || strings.HasSuffix(r, "0") {
				t.Fatalf("%s: %q is not between %q and %q", name, r, before, after)
			}
			ranks = slices.Insert(ranks, i, r)
		}
	}
}

// A million moves of 2,000 tasks to random places, with spreading out when a rank gets too long.
func TestAMillionMoves(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 4))
	ranks := spread(2000)
	if !slices.IsSorted(ranks) || slices.ContainsFunc(ranks, func(r string) bool { return strings.HasSuffix(r, "0") }) {
		t.Fatal("spread gives no order")
	}
	longest, spreads := 0, 0
	for n := range 1_000_000 {
		from, to := random.IntN(2000), random.IntN(2000)
		if n%4 == 0 {
			to = 1000 // the same spot again and again
		}
		ranks = slices.Delete(ranks, from, from+1)
		before, after := "", ""
		if to > 0 {
			before = ranks[to-1]
		}
		if to < len(ranks) {
			after = ranks[to]
		}
		r := between(before, after)
		if r <= before || after != "" && r >= after {
			t.Fatalf("move %d: %q is not between %q and %q", n, r, before, after)
		}
		ranks = slices.Insert(ranks, to, r)
		longest = max(longest, len(r))
		if len(r) > longestRank {
			ranks, spreads = spread(2000), spreads+1
		}
	}
	t.Logf("longest rank %d, spread out %d times", longest, spreads)
}

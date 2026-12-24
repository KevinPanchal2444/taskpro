// Package common knows the most common passwords. The list itself is not in the program, only a part of each hash.
package common

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"slices"
	"sort"
	"strings"
)

// The first four bytes of each hash, sorted. With 100,000 entries, one good password in 43,000 is refused by chance.
const size = 4

//go:embed common.bin
var filter []byte

// Contains tells whether the password is a common one. Capital letters make no difference.
func Contains(password string) bool { return contains(filter, password) }

func contains(filter []byte, password string) bool {
	h := short(password)
	_, found := sort.Find(len(filter)/size, func(i int) int { return bytes.Compare(h, filter[i*size:][:size]) })
	return found
}

// Filter makes the filter from a list.
func Filter(passwords []string) []byte {
	var all [][]byte
	for _, p := range passwords {
		all = append(all, short(p))
	}
	slices.SortFunc(all, bytes.Compare)
	return bytes.Join(slices.CompactFunc(all, bytes.Equal), nil)
}

func short(password string) []byte {
	h := sha256.Sum256([]byte(strings.ToLower(password)))
	return h[:size]
}

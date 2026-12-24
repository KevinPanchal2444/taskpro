package common

import (
	"fmt"
	"slices"
	"testing"
)

func TestContains(t *testing.T) {
	for password, want := range map[string]bool{
		"password": true, "PassWord": true, "trustno1": true, "football": true,
		"passwort of nobody": false, "": false, "kettle-orbit-lantern": false,
	} {
		if Contains(password) != want {
			t.Errorf("%q: want %t", password, want)
		}
	}
	if len(filter)%size != 0 || len(filter) < 1000*size {
		t.Errorf("the filter has %d bytes; it is broken or almost empty", len(filter))
	}
}

func TestFilter(t *testing.T) {
	var list []string
	for i := range 100_000 {
		list = append(list, fmt.Sprintf("common-%d", i))
	}
	large := Filter(append(list, list[:100]...))
	if len(large) > len(list)*size || !slices.Equal(large, Filter(list)) {
		t.Errorf("%d bytes for %d passwords, some of them twice", len(large), len(list))
	}
	for _, p := range list {
		if !contains(large, p) {
			t.Fatalf("%s is missing", p)
		}
	}
	wrong := 0
	for i := range 100_000 {
		if contains(large, fmt.Sprintf("good-%d", i)) {
			wrong++
		}
	}
	if wrong > 12 { // about 2 are expected
		t.Errorf("%d of 100,000 good passwords are refused", wrong)
	}
}

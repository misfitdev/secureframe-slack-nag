package nag

import (
	"reflect"
	"testing"
)

func TestParseSet(t *testing.T) {
	valid := []string{"dm", "channel", "admin"}
	cases := []struct {
		name  string
		value string
		want  map[string]bool
	}{
		{"empty defaults to all", "", map[string]bool{"dm": true, "channel": true, "admin": true}},
		{"all", "all", map[string]bool{"dm": true, "channel": true, "admin": true}},
		{"none", "none", map[string]bool{}},
		{"single", "dm", map[string]bool{"dm": true}},
		{"comma list", "dm,admin", map[string]bool{"dm": true, "admin": true}},
		{"case and whitespace", "  DM , Admin ", map[string]bool{"dm": true, "admin": true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseSet(c.value, valid)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("ParseSet(%q) = %v, want %v", c.value, got, c.want)
			}
		})
	}
}

func TestSortedKeys(t *testing.T) {
	m := map[string]*personIssues{
		"charlie@x": {},
		"alice@x":   {},
		"bob@x":     {},
	}
	got := sortedKeys(m)
	want := []string{"alice@x", "bob@x", "charlie@x"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("sortedKeys = %v, want %v", got, want)
	}
}

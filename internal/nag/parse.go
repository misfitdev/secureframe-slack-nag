package nag

import (
	"fmt"
	"strings"
)

// ParseSet parses a --target/--output value into a set of allowed keys.
// "all" (the default) selects every key, "none" selects nothing, and any other
// value is a comma list validated against valid.
func ParseSet(value string, valid []string) (map[string]bool, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "all":
		m := make(map[string]bool, len(valid))
		for _, k := range valid {
			m[k] = true
		}
		return m, nil
	case "none":
		return map[string]bool{}, nil
	}
	allowed := make(map[string]bool, len(valid))
	for _, k := range valid {
		allowed[k] = true
	}
	m := map[string]bool{}
	for _, part := range strings.Split(value, ",") {
		p := strings.ToLower(strings.TrimSpace(part))
		if p == "" {
			continue
		}
		if !allowed[p] {
			return nil, fmt.Errorf("unknown value %q (valid: %s, or all|none)", part, strings.Join(valid, ", "))
		}
		m[p] = true
	}
	return m, nil
}

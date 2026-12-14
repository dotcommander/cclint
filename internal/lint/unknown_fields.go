package lint

import (
	"fmt"
	"strings"

	"github.com/dotcommander/cclint/internal/cue"
)

// unknownFieldCheck models the per-component divergences of the unknown-field
// lint as data (not as branching code), so adding a component or changing a
// message is a one-site data edit. The three real asymmetries are: the field
// label, the message suffix style, and the line-finder (YAML vs JSON).
type unknownFieldCheck struct {
	known    map[string]bool // valid field set for this component
	label    string          // e.g. "frontmatter field" or "plugin field"
	suffix   string          // pre-rendered suffix appended after the field name (may be empty)
	findLine func(contents, key string) int
}

// checkUnknownFields emits a "suggestion" for every key in data not present in
// c.known. Message shape: "Unknown <label> '<key>'<suffix>", optionally
// followed by " — did you mean '<field>'?" when suggestKnownField finds
// exactly one close known-field candidate. Every existing caller's exact
// message is preserved before the appended hint by constructing c.suffix at
// the call site.
func checkUnknownFields(data map[string]any, filePath, contents string, c unknownFieldCheck) []cue.ValidationError {
	var errors []cue.ValidationError
	for key := range data {
		if !c.known[key] {
			message := fmt.Sprintf("Unknown %s '%s'%s", c.label, key, c.suffix)
			if field, ok := suggestKnownField(key, c.known); ok {
				message += fmt.Sprintf(" — did you mean '%s'?", field)
			}
			errors = append(errors, cue.ValidationError{
				File:     filePath,
				Message:  message,
				Severity: cue.SeveritySuggestion,
				Source:   cue.SourceCClintObserve,
				Line:     c.findLine(contents, key),
			})
		}
	}
	return errors
}

// suggestKnownField finds the known field that a misspelled unknown key most
// likely intended. Both sides are normalized (lowercase, `-`/`_`/spaces
// removed) before comparison. A suggestion is reported only when exactly one
// candidate qualifies:
//   - keys shorter than 4 normalized characters never suggest;
//   - a candidate must sit at edit distance 1 from the key, or distance 2
//     when the normalized key has 9+ characters;
//   - a key that is a known field plus a prefix or suffix of 2+ characters
//     (normalized containment with key length − field length ≥ 2, e.g.
//     "description_zh" or "en_description") names a different field, so that
//     field is excluded as a candidate;
//   - two candidates tied at the same accepted distance cancel out.
func suggestKnownField(key string, known map[string]bool) (string, bool) {
	normKey := normalizeFieldKey(key)
	if len(normKey) < 4 {
		return "", false
	}
	maxDist := 1
	if len(normKey) >= 9 {
		maxDist = 2
	}
	best := ""
	bestDist := maxDist + 1
	tie := false
	for field := range known {
		normField := normalizeFieldKey(field)
		if len(normKey)-len(normField) >= 2 && strings.Contains(normKey, normField) {
			continue
		}
		dist := editDistance(normKey, normField)
		if dist > maxDist {
			continue
		}
		if dist < bestDist {
			best, bestDist, tie = field, dist, false
			continue
		}
		if dist == bestDist {
			tie = true
		}
	}
	if tie || bestDist > maxDist {
		return "", false
	}
	return best, true
}

// normalizeFieldKey lowercases s and strips '-', '_' and spaces so that
// kebab-case, snake_case and spaced spellings compare equal.
func normalizeFieldKey(s string) string {
	return strings.ToLower(strings.NewReplacer("-", "", "_", "", " ", "").Replace(s))
}

// editDistance computes the Levenshtein distance between a and b using a
// plain two-row dynamic-programming table.
func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	curr := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		curr[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			curr[j] = min(prev[j]+1, curr[j-1]+1, prev[j-1]+cost)
		}
		prev, curr = curr, prev
	}
	return prev[len(b)]
}

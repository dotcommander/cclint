package baseline

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"sort"
	"strings"

	"github.com/dotcommander/cclint/internal/cue"
	"github.com/dotcommander/cclint/internal/discovery"
	"github.com/dotcommander/cclint/internal/publication"
)

// Baseline represents a snapshot of known issues that should be ignored
type Baseline struct {
	Version      string         `json:"version"`
	CreatedAt    string         `json:"created_at"`
	Fingerprints []string       `json:"fingerprints"`
	index        map[string]int // Immutable accepted occurrence counts
}

// CreateBaseline creates a new baseline from a list of validation errors
func CreateBaseline(issues []cue.ValidationError) *Baseline {
	fingerprints := make([]string, 0, len(issues))
	index := make(map[string]int)

	for _, issue := range issues {
		fp := fingerprint(issue)
		fingerprints = append(fingerprints, fp)
		index[fp]++
	}

	// Sort for deterministic output
	sort.Strings(fingerprints)

	return &Baseline{
		Version:      "1.2",
		Fingerprints: fingerprints,
		index:        index,
	}
}

// LoadBaseline loads a baseline from a JSON file
func LoadBaseline(path string) (*Baseline, error) {
	data, _, err := discovery.ReadRegularFileBounded(path, discovery.MaxComponentFileBytes)
	if err != nil {
		return nil, fmt.Errorf("failed to read baseline file: %w", err)
	}

	var b Baseline
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, fmt.Errorf("failed to parse baseline file: %w", err)
	}

	if err := b.validate(); err != nil {
		return nil, err
	}
	b.index = make(map[string]int, len(b.Fingerprints))
	for _, fp := range b.Fingerprints {
		// Legacy snapshots recorded membership only, even for repeated issues.
		if b.Version == "1.2" || b.index[fp] == 0 {
			b.index[fp]++
		}
	}
	return &b, nil
}

func (b *Baseline) validate() error {
	if b.Version != "1.0" && b.Version != "1.1" && b.Version != "1.2" {
		return fmt.Errorf("unsupported baseline version %q", b.Version)
	}
	if b.Fingerprints == nil {
		return fmt.Errorf("baseline fingerprints must be an array")
	}

	validFingerprint := regexp.MustCompile(`^[0-9a-f]{64}$`)
	for i, fp := range b.Fingerprints {
		if !validFingerprint.MatchString(fp) {
			return fmt.Errorf("invalid baseline fingerprint at index %d", i)
		}
	}
	return nil
}

// SaveBaseline saves the baseline to a JSON file
func (b *Baseline) SaveBaseline(path string) error {
	return b.save(func(data []byte) error { return replaceBaseline(path, data) })
}

// SaveBound publishes a snapshot to the destination approved during preflight.
// The caller owns the destination and must close it.
func (b *Baseline) SaveBound(d *publication.Destination) error {
	return b.save(d.Publish)
}

func (b *Baseline) save(publish func([]byte) error) error {
	// Encode an empty snapshot as an array, never JSON null.
	snapshot := *b
	if snapshot.Fingerprints == nil {
		snapshot.Fingerprints = []string{}
	}
	if err := snapshot.validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal baseline: %w", err)
	}

	if int64(len(data)) > discovery.MaxComponentFileBytes {
		return fmt.Errorf("failed to write baseline: %w", discovery.ErrFileTooLarge)
	}

	if err := publish(data); err != nil {
		return fmt.Errorf("failed to write baseline file: %w", err)
	}

	return nil
}

// Budget tracks the remaining accepted occurrences for one lint invocation.
// Consume in summary, result and severity order.
type Budget struct {
	version   string
	remaining map[string]int
}

// NewBudget creates an independent matching budget without changing the snapshot.
func (b *Baseline) NewBudget() *Budget {
	if b == nil {
		return nil
	}
	return &Budget{version: b.Version, remaining: maps.Clone(b.index)}
}

// Consume spends at most one matching occurrence.
func (b *Budget) Consume(issue cue.ValidationError) bool {
	fp := match(b.remaining, b.version, issue)
	if fp == "" {
		return false
	}
	b.remaining[fp]--
	return true
}

// IsKnown reports snapshot membership without consuming an occurrence.
func (b *Baseline) IsKnown(issue cue.ValidationError) bool {
	return match(b.index, b.Version, issue) != ""
}

func match(counts map[string]int, version string, issue cue.ValidationError) string {
	if fp := fingerprint(issue); counts[fp] > 0 {
		return fp
	}
	if version == "1.0" {
		if fp := legacyFingerprint(issue); counts[fp] > 0 {
			return fp
		}
	}
	return ""
}

// fingerprint creates a stable hash of an issue for comparison
// Uses: file path + source + normalized message pattern
func fingerprint(issue cue.ValidationError) string {
	// Normalize the message to create a stable pattern
	// Remove specific values that might change while keeping the pattern
	msg := normalizeMessage(issue.Message)

	// Create fingerprint from file + source + normalized message
	// We don't include line numbers as they may shift
	data := fmt.Sprintf("%s|%s|%s", issue.File, issue.Source, msg)

	hash := sha256.Sum256([]byte(data))
	return fmt.Sprintf("%x", hash)
}

// normalizeMessage normalizes error messages to create stable patterns
// Replaces specific values with placeholders to match similar issues
func legacyNormalizeMessage(msg string) string {
	// Replace double-quoted strings with placeholder
	msg = regexp.MustCompile(`"[^"]+"`).ReplaceAllString(msg, `"*"`)

	// Replace single-quoted strings with placeholder
	// Match only when surrounded by whitespace/start/end to avoid contractions
	msg = regexp.MustCompile(`(^|\s)'([^']+)'(\s|$)`).ReplaceAllString(msg, `$1'*'$3`)

	// Replace numbers with placeholder (except version-like patterns)
	msg = regexp.MustCompile(`\b\d+\b`).ReplaceAllString(msg, `N`)

	// Normalize whitespace
	msg = strings.Join(strings.Fields(msg), " ")

	return msg
}

// legacyFingerprint retains exact 1.0 matching for the same file and source.
func legacyFingerprint(issue cue.ValidationError) string {
	hash := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%s", issue.File, issue.Source, legacyNormalizeMessage(issue.Message))))
	return fmt.Sprintf("%x", hash)
}

func normalizeMessage(msg string) string {
	var out strings.Builder
	for i := 0; i < len(msg); {
		q := msg[i]
		// Apostrophes within words are not quote delimiters.
		if (q == '\'' || q == '"') && !(q == '\'' && i > 0 && isWord(msg[i-1])) {
			end := i + 1
			for end < len(msg) {
				if msg[end] == '\\' {
					end += 2
					continue
				}
				if msg[end] == q {
					break
				}
				end++
			}
			if end < len(msg) && end > i+1 && !(q == '\'' && end+1 < len(msg) && isWord(msg[end+1])) {
				out.WriteByte(q)
				out.WriteByte('*')
				out.WriteByte(q)
				i = end + 1
				continue
			}
		}
		out.WriteByte(q)
		i++
	}
	// A version is an indivisible token; numeric count normalization must not
	// erase changes to versions mentioned without quoting.
	msg = out.String()
	version := regexp.MustCompile(`\b[0-9]+\.[0-9]+(?:\.[0-9]+)?(?:-[A-Za-z0-9.-]+)?(?:\+[A-Za-z0-9.-]+)?\b`)
	spans := version.FindAllStringIndex(msg, -1)
	var normalized strings.Builder
	previous := 0
	numbers := regexp.MustCompile(`\b\d+\b`)
	for _, span := range spans {
		normalized.WriteString(numbers.ReplaceAllString(msg[previous:span[0]], "N"))
		normalized.WriteString(msg[span[0]:span[1]])
		previous = span[1]
	}
	normalized.WriteString(numbers.ReplaceAllString(msg[previous:], "N"))
	return strings.Join(strings.Fields(normalized.String()), " ")
}
func isWord(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '_'
}

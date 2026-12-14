package baseline

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dotcommander/cclint/internal/cue"
	"github.com/dotcommander/cclint/internal/discovery"
)

func TestAuditBaselineSerializedLimit(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "baseline.json")
	b := CreateBaseline(nil)
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	b.CreatedAt = strings.Repeat("x", int(discovery.MaxComponentFileBytes)-len(data))
	if err := b.SaveBaseline(path); err != nil {
		t.Fatal(err)
	}
	b.CreatedAt += "x"
	if err := b.SaveBaseline(path); !errors.Is(err, discovery.ErrFileTooLarge) {
		t.Fatalf("oversized save: %v", err)
	}
	got, err := LoadBaseline(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.CreatedAt != b.CreatedAt[:len(b.CreatedAt)-1] {
		t.Fatal("oversized save changed the previous snapshot")
	}
}

func TestAuditBaselineVersions(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "baseline.json")
	issue := cue.ValidationError{File: "agent.md", Message: "version 2.3"}
	for version, fp := range map[string]string{"1.0": legacyFingerprint(issue), "1.1": fingerprint(issue), "1.2": fingerprint(issue)} {
		b := &Baseline{Version: version, Fingerprints: []string{fp, fp}}
		if err := b.SaveBaseline(path); err != nil {
			t.Fatal(err)
		}
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		got, err := LoadBaseline(path)
		if err != nil || got.Version != version || !got.IsKnown(issue) {
			t.Fatalf("version %s did not match: %v", version, err)
		}
		for range 2 {
			budget := got.NewBudget()
			if !budget.Consume(issue) || budget.Consume(issue) != (version == "1.2") || budget.Consume(issue) {
				t.Fatalf("incorrect occurrence counts for version %s", version)
			}
		}
		if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
			t.Fatalf("version %s changed on read: %v", version, err)
		}
	}
}

func TestAuditBaselineRejectsMalformedFields(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "baseline.json")
	for name, fields := range map[string]map[string]any{
		"missing version":      {"fingerprints": []string{}},
		"unknown version":      {"version": "2.0", "fingerprints": []string{}},
		"numeric version":      {"version": 1, "fingerprints": []string{}},
		"missing fingerprints": {"version": "1.0"},
		"null fingerprints":    {"version": "1.1", "fingerprints": nil},
		"wrong type":           {"version": "1.1", "fingerprints": ""},
		"null entry":           {"version": "1.1", "fingerprints": []any{nil}},
		"short digest":         {"version": "1.2", "fingerprints": []string{"abcd"}},
		"nonhex digest":        {"version": "1.1", "fingerprints": []string{strings.Repeat("z", 64)}},
	} {
		data, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := LoadBaseline(path); err == nil || got != nil {
			t.Errorf("%s: got (%v, %v)", name, got, err)
		}
	}
}

package baseline

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/dotcommander/cclint/internal/cue"
	"github.com/dotcommander/cclint/internal/discovery"
)

func TestCreateBaseline(t *testing.T) {
	issues := []cue.ValidationError{
		{
			File:     "agents/test-agent.md",
			Message:  "Name 'test-agent' doesn't match filename 'other-name'",
			Severity: "error",
			Source:   "cclint-observation",
		},
		{
			File:     "commands/test-command.md",
			Message:  "Missing required field 'name'",
			Severity: "error",
			Source:   "anthropic-docs",
		},
		// A repeated issue must add another accepted occurrence.
		{
			File:     "agents/test-agent.md",
			Message:  "Name 'test-agent' doesn't match filename 'other-name'",
			Severity: "error",
			Source:   "cclint-observation",
		},
	}

	baseline := CreateBaseline(issues)

	if baseline.Version != "1.2" {
		t.Errorf("Expected version 1.2, got %s", baseline.Version)
	}

	if len(baseline.Fingerprints) != 3 || !slices.IsSorted(baseline.Fingerprints) {
		t.Errorf("Expected 3 sorted fingerprints, got %d", len(baseline.Fingerprints))
	}

	// Check index is built
	if len(baseline.index) != 2 {
		t.Errorf("Expected index with 2 entries, got %d", len(baseline.index))
	}
}

func TestIsKnown(t *testing.T) {
	issue1 := cue.ValidationError{
		File:     "agents/test.md",
		Message:  "Name 'test' doesn't match filename 'other'",
		Severity: "error",
		Source:   "cclint-observation",
	}

	issue2 := cue.ValidationError{
		File:     "commands/cmd.md",
		Message:  "Missing required field 'name'",
		Severity: "error",
		Source:   "anthropic-docs",
	}

	baseline := CreateBaseline([]cue.ValidationError{issue1})

	if !baseline.IsKnown(issue1) {
		t.Error("Expected issue1 to be known in baseline")
	}

	if baseline.IsKnown(issue2) {
		t.Error("Expected issue2 to not be known in baseline")
	}
}

func TestSaveAndLoadBaseline(t *testing.T) {
	tmpDir := t.TempDir()
	baselinePath := filepath.Join(tmpDir, ".cclintbaseline.json")

	issues := []cue.ValidationError{
		{
			File:     "agents/test.md",
			Message:  "Some error message",
			Severity: "error",
			Source:   "cclint-observation",
		},
	}

	// Create and save baseline
	original := CreateBaseline(issues)
	original.CreatedAt = time.Now().UTC().Format(time.RFC3339)

	if err := original.SaveBaseline(baselinePath); err != nil {
		t.Fatalf("Failed to save baseline: %v", err)
	}

	// Verify file exists
	if _, err := os.Stat(baselinePath); err != nil {
		t.Fatalf("Baseline file not created: %v", err)
	}

	// Load baseline
	loaded, err := LoadBaseline(baselinePath)
	if err != nil {
		t.Fatalf("Failed to load baseline: %v", err)
	}

	// Verify contents
	if loaded.Version != original.Version {
		t.Errorf("Version mismatch: expected %s, got %s", original.Version, loaded.Version)
	}

	if len(loaded.Fingerprints) != len(original.Fingerprints) {
		t.Errorf("Fingerprint count mismatch: expected %d, got %d",
			len(original.Fingerprints), len(loaded.Fingerprints))
	}

	// Verify index is rebuilt
	if len(loaded.index) != len(original.Fingerprints) {
		t.Errorf("Index not rebuilt: expected %d entries, got %d",
			len(original.Fingerprints), len(loaded.index))
	}

	// Verify we can check issues
	if !loaded.IsKnown(issues[0]) {
		t.Error("Expected loaded baseline to recognize original issue")
	}
}

func TestNormalizeMessage(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{
			input:    "Name 'test-agent' doesn't match filename 'other-name'",
			expected: "Name '*' doesn't match filename '*'",
		},
		{
			input:    "Agent is 250 lines. Best practice: keep under 220 lines",
			expected: "Agent is N lines. Best practice: keep under N lines",
		},
		{
			input:    `Missing required field "name"`,
			expected: `Missing required field "*"`,
		},
		{
			input:    "Extra   whitespace   here",
			expected: "Extra whitespace here",
		},
	}

	for _, tt := range tests {
		result := normalizeMessage(tt.input)
		if result != tt.expected {
			t.Errorf("normalizeMessage(%q)\nExpected: %q\nGot:      %q",
				tt.input, tt.expected, result)
		}
	}
}

func TestFingerprintStability(t *testing.T) {
	// Same issue should produce same fingerprint
	issue := cue.ValidationError{
		File:     "agents/test.md",
		Message:  "Name 'test' doesn't match filename 'other'",
		Severity: "error",
		Source:   "cclint-observation",
		Line:     10, // Line number shouldn't affect fingerprint
	}

	fp1 := fingerprint(issue)

	// Change line number
	issue.Line = 20
	fp2 := fingerprint(issue)

	if fp1 != fp2 {
		t.Error("Fingerprint changed when only line number changed")
	}

	// Change message content
	issue.Message = "Name 'different' doesn't match filename 'another'"
	fp3 := fingerprint(issue)

	if fp1 != fp3 {
		t.Error("Fingerprint changed when only specific values in message changed (should normalize)")
	}

	// Change message pattern
	issue.Message = "Completely different error"
	fp4 := fingerprint(issue)

	if fp1 == fp4 {
		t.Error("Fingerprint didn't change when message pattern changed")
	}
}

func TestLoadNonexistentBaseline(t *testing.T) {
	_, err := LoadBaseline("/nonexistent/path/.cclintbaseline.json")
	if err == nil {
		t.Error("Expected error when loading nonexistent baseline")
	}
}

func TestLoadInvalidJSON(t *testing.T) {
	tmpDir := t.TempDir()
	baselinePath := filepath.Join(tmpDir, ".cclintbaseline.json")

	// Write invalid JSON
	if err := os.WriteFile(baselinePath, []byte("invalid json"), 0644); err != nil {
		t.Fatalf("Failed to write test file: %v", err)
	}

	_, err := LoadBaseline(baselinePath)
	if err == nil {
		t.Error("Expected error when loading invalid JSON")
	}
}

func TestRefreshPublishesNewBaselineAtomically(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "baseline.json")
	old := &Baseline{Version: "1.0"}
	if err := old.SaveBaseline(path); err != nil {
		t.Fatal(err)
	}
	// A second name for the old inode makes in-place truncation observable.
	previous := filepath.Join(dir, "previous.json")
	if err := os.Link(path, previous); err != nil {
		t.Fatal(err)
	}
	if err := CreateBaseline(nil).SaveBaseline(path); err != nil {
		t.Fatal(err)
	}
	got, err := LoadBaseline(previous)
	if err != nil || got.Version != old.Version {
		t.Fatalf("previous snapshot changed: %+v, %v", got, err)
	}
	got, err = LoadBaseline(path)
	if err != nil || got.Version != CreateBaseline(nil).Version {
		t.Fatalf("new snapshot: %+v, %v", got, err)
	}
}

func TestSaveBaselineRejectsSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks require elevated privileges on Windows")
	}

	victimDir := t.TempDir()
	victimPath := filepath.Join(victimDir, "victim.txt")
	want := []byte("original victim content")
	if err := os.WriteFile(victimPath, want, 0600); err != nil {
		t.Fatal(err)
	}

	linkDir := t.TempDir()
	linkPath := filepath.Join(linkDir, "baseline.json")
	if err := os.Symlink(victimPath, linkPath); err != nil {
		t.Fatal(err)
	}

	err := CreateBaseline(nil).SaveBaseline(linkPath)
	if err == nil {
		t.Fatal("expected SaveBaseline to reject symlink")
	}

	got, err := os.ReadFile(victimPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("victim file modified: got %q, want %q", got, want)
	}
}

func TestLoadBaselineRejectsOversizedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "oversized.json")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(discovery.MaxComponentFileBytes + 1); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	_, err = LoadBaseline(path)
	if !errors.Is(err, discovery.ErrFileTooLarge) {
		t.Fatalf("expected ErrFileTooLarge, got %v", err)
	}
}

func TestLoadBaselineRejectsNonRegularFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks and /dev/zero not applicable on Windows")
	}

	path := filepath.Join(t.TempDir(), "baseline.json")
	if err := os.Symlink("/dev/zero", path); err != nil {
		t.Fatal(err)
	}

	_, err := LoadBaseline(path)
	if !errors.Is(err, discovery.ErrNonRegularFile) {
		t.Fatalf("expected ErrNonRegularFile, got %v", err)
	}
}

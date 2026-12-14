package lint

import (
	"testing"

	"github.com/dotcommander/cclint/internal/cue"
	"github.com/dotcommander/cclint/internal/scoring"
)

// Guards the load-blocking score cap: a component Claude Code refuses to load
// (unloadable name characters, empty skill file) cannot show a passing tier.

func TestCapScoreForLoadBlocking(t *testing.T) {
	t.Parallel()

	t.Run("load-blocking error caps 100 to 59 with tier C", func(t *testing.T) {
		t.Parallel()

		result := &LintResult{
			Quality: &scoring.QualityScore{Overall: 100, Tier: scoring.TierFromScore(100)},
			Errors: []cue.ValidationError{
				{
					Message:      "Skill folder name 'bad name' contains spaces; Claude Code ignores such skills until renamed (v2.1.299+)",
					Severity:     cue.SeverityError,
					LoadBlocking: true,
				},
			},
		}

		capScoreForLoadBlocking(result)

		if result.Quality.Overall != 59 {
			t.Errorf("Overall = %d, want 59", result.Quality.Overall)
		}
		if result.Quality.Tier != "C" {
			t.Errorf("Tier = %q, want %q", result.Quality.Tier, "C")
		}
	})

	t.Run("non-load-blocking error leaves the score unchanged", func(t *testing.T) {
		t.Parallel()

		result := &LintResult{
			Quality: &scoring.QualityScore{Overall: 92, Tier: scoring.TierFromScore(92)},
			Errors: []cue.ValidationError{
				{
					Message:  "Name must be lowercase alphanumeric with hyphens only",
					Severity: cue.SeverityError,
				},
			},
		}

		capScoreForLoadBlocking(result)

		if result.Quality.Overall != 92 {
			t.Errorf("Overall = %d, want unchanged 92", result.Quality.Overall)
		}
		if result.Quality.Tier != "A" {
			t.Errorf("Tier = %q, want unchanged %q", result.Quality.Tier, "A")
		}
	})

	t.Run("clean result unchanged", func(t *testing.T) {
		t.Parallel()

		result := &LintResult{
			Quality: &scoring.QualityScore{Overall: 88, Tier: scoring.TierFromScore(88)},
		}

		capScoreForLoadBlocking(result)

		if result.Quality.Overall != 88 {
			t.Errorf("Overall = %d, want unchanged 88", result.Quality.Overall)
		}
		if result.Quality.Tier != "A" {
			t.Errorf("Tier = %q, want unchanged %q", result.Quality.Tier, "A")
		}
	})

	t.Run("load-blocking error below the cap keeps its score", func(t *testing.T) {
		t.Parallel()

		result := &LintResult{
			Quality: &scoring.QualityScore{Overall: 42, Tier: scoring.TierFromScore(42)},
			Errors: []cue.ValidationError{
				{
					Message:      "Skill file is empty",
					Severity:     cue.SeverityError,
					LoadBlocking: true,
				},
			},
		}

		capScoreForLoadBlocking(result)

		if result.Quality.Overall != 42 {
			t.Errorf("Overall = %d, want unchanged 42", result.Quality.Overall)
		}
		if result.Quality.Tier != "D" {
			t.Errorf("Tier = %q, want %q", result.Quality.Tier, "D")
		}
	})

	t.Run("nil quality is a no-op", func(t *testing.T) {
		t.Parallel()

		result := &LintResult{
			Errors: []cue.ValidationError{
				{Message: "Command file name 'bad!name' contains !; Claude Code ignores such commands until renamed (v2.1.299+)", Severity: cue.SeverityError, LoadBlocking: true},
			},
		}

		capScoreForLoadBlocking(result)

		if result.Quality != nil {
			t.Errorf("Quality = %+v, want nil", result.Quality)
		}
	})
}

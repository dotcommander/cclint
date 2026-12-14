package lint

import (
	"strings"
	"testing"

	"github.com/dotcommander/cclint/internal/cue"
)

// Guards the consolidated checkUnknownFields path (internal/lint/unknown_fields.go) — all 5 components must keep their exact message + severity.

// findUnknownErr returns the first error whose message begins with "Unknown ".
func findUnknownErr(errs []cue.ValidationError) (cue.ValidationError, bool) {
	for _, e := range errs {
		if strings.HasPrefix(e.Message, "Unknown ") {
			return e, true
		}
	}
	return cue.ValidationError{}, false
}

func TestUnknownFieldMessagesPreserved(t *testing.T) {
	t.Parallel()

	const filePath = "test.md"
	data := func() map[string]any { return map[string]any{"zzz": true} }

	cases := []struct {
		name string
		// run exercises the component's real unknown-field path.
		run func() []cue.ValidationError
		// check asserts the message shape for this component.
		check func(t *testing.T, msg string)
	}{
		{
			name: "agent",
			run:  func() []cue.ValidationError { return validateUnknownFields(data(), filePath, "") },
			check: func(t *testing.T, msg string) {
				const want = "Unknown frontmatter field 'zzz'. Valid fields: "
				if !strings.HasPrefix(msg, want) {
					t.Errorf("agent message = %q, want prefix %q", msg, want)
				}
			},
		},
		{
			name: "command",
			run:  func() []cue.ValidationError { return validateCommandSpecific(data(), filePath, "") },
			check: func(t *testing.T, msg string) {
				const want = "Unknown frontmatter field 'zzz'. Valid fields: "
				if !strings.HasPrefix(msg, want) {
					t.Errorf("command message = %q, want prefix %q", msg, want)
				}
			},
		},
		{
			name: "output-style",
			run:  func() []cue.ValidationError { return NewOutputStyleLinter().ValidateSpecific(data(), filePath, "") },
			check: func(t *testing.T, msg string) {
				const want = "Unknown frontmatter field 'zzz'. Valid fields: "
				if !strings.HasPrefix(msg, want) {
					t.Errorf("output-style message = %q, want prefix %q", msg, want)
				}
			},
		},
		{
			name: "skill",
			run:  func() []cue.ValidationError { return checkUnknownSkillFields(data(), filePath, "") },
			check: func(t *testing.T, msg string) {
				const want = "Unknown frontmatter field 'zzz'. See https://agentskills.io/specification for valid fields"
				if msg != want {
					t.Errorf("skill message = %q, want %q", msg, want)
				}
			},
		},
		{
			name: "plugin",
			run:  func() []cue.ValidationError { return validateUnknownPluginFields(data(), filePath, "") },
			check: func(t *testing.T, msg string) {
				const want = "Unknown plugin field 'zzz'"
				if msg != want {
					t.Errorf("plugin message = %q, want %q", msg, want)
				}
			},
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			errs := tc.run()
			e, ok := findUnknownErr(errs)
			if !ok {
				t.Fatalf("%s: no error with prefix %q in %d returned errors", tc.name, "Unknown ", len(errs))
			}
			tc.check(t, e.Message)
			if e.Severity != "suggestion" {
				t.Errorf("%s: Severity = %q, want %q", tc.name, e.Severity, "suggestion")
			}
		})
	}
}

func TestSuggestKnownField(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		key   string
		known map[string]bool
		want  string
		ok    bool
	}{
		{
			name:  "snake_case matches kebab-case field",
			key:   "allowed_tools",
			known: knownSkillFields,
			want:  "allowed-tools",
			ok:    true,
		},
		{
			name:  "long snake_case matches kebab-case field",
			key:   "disable_model_invocation",
			known: knownSkillFields,
			want:  "disable-model-invocation",
			ok:    true,
		},
		{
			name:  "short key never suggests",
			key:   "mod",
			known: knownSkillFields,
			want:  "",
			ok:    false,
		},
		{
			name:  "known field plus 2+ char suffix is not a typo",
			key:   "description_zh",
			known: knownSkillFields,
			want:  "",
			ok:    false,
		},
		{
			name:  "known field plus 2+ char prefix is not a typo",
			key:   "en_description",
			known: knownSkillFields,
			want:  "",
			ok:    false,
		},
		{
			name:  "tie cancels the suggestion",
			key:   "nodel",
			known: map[string]bool{"model": true, "nodal": true},
			want:  "",
			ok:    false,
		},
		{
			name:  "unrelated key has no candidate",
			key:   "qwartzjelly",
			known: knownSkillFields,
			want:  "",
			ok:    false,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, ok := suggestKnownField(tc.key, tc.known)
			if ok != tc.ok || got != tc.want {
				t.Errorf("suggestKnownField(%q) = (%q, %v), want (%q, %v)", tc.key, got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestCheckUnknownFieldsSuggestionAppended(t *testing.T) {
	t.Parallel()

	const filePath = "skills/demo/SKILL.md"
	errs := checkUnknownSkillFields(map[string]any{"allowed_tools": true}, filePath, "")
	if len(errs) != 1 {
		t.Fatalf("got %d errors, want 1", len(errs))
	}
	const want = "Unknown frontmatter field 'allowed_tools'. " +
		"See https://agentskills.io/specification for valid fields — did you mean 'allowed-tools'?"
	if errs[0].Message != want {
		t.Errorf("message = %q, want %q", errs[0].Message, want)
	}
}

func TestCheckUnknownFieldsNoCandidateKeepsOldMessage(t *testing.T) {
	t.Parallel()

	const filePath = "skills/demo/SKILL.md"
	const key = "qwartzjelly"
	if _, ok := suggestKnownField(key, knownSkillFields); ok {
		t.Fatalf("precondition: %q unexpectedly produced a suggestion", key)
	}
	errs := checkUnknownSkillFields(map[string]any{key: true}, filePath, "")
	if len(errs) != 1 {
		t.Fatalf("got %d errors, want 1", len(errs))
	}
	const want = "Unknown frontmatter field 'qwartzjelly'. " +
		"See https://agentskills.io/specification for valid fields"
	if errs[0].Message != want {
		t.Errorf("message = %q, want exact %q", errs[0].Message, want)
	}
}

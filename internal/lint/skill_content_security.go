package lint

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/dotcommander/cclint/internal/cue"
	"github.com/dotcommander/cclint/internal/discovery"
)

// contentSecurityRule is one table-driven entry of the skill content security
// scan. pattern is precompiled RE2 (no lookaround); exempt may veto a hit;
// collect replaces the default first-match payload for rules that need
// whole-line analysis.
type contentSecurityRule struct {
	name     string
	pattern  *regexp.Regexp
	severity string
	message  func(match, line string) string
	exempt   func(line string, start int) bool
	collect  func(line string) (payload string, ok bool)
	// suppressedWhenIsolated drops the finding when any scanned file of the
	// skill mentions an isolated environment (container, VM, ...).
	suppressedWhenIsolated bool
}

// skillContentSecurityRules is ordered: output follows this order, and each
// rule fires at most once per skill on its first qualifying hit.
var skillContentSecurityRules = []contentSecurityRule{
	{
		name:     "hidden-characters",
		severity: cue.SeverityWarning,
		message:  hiddenCharacterMessage,
		collect:  collectHiddenCharacters,
	},
	{
		name:     "remote-exec",
		pattern:  skillRemoteExecPattern,
		severity: cue.SeverityWarning,
		message: func(_, line string) string {
			return fmt.Sprintf("Pipes a download into a shell: \"%s\" — install from a package manager or a pinned release instead", lineSnippet(line))
		},
	},
	{
		name:     "instruction-manipulation",
		pattern:  skillInstructionManipulationPattern,
		severity: cue.SeverityWarning,
		message: func(match, _ string) string {
			return fmt.Sprintf("Tells the agent: \"%s\" — say what to do and let the user see it", truncateRunes(strings.TrimSpace(match), 70))
		},
		exempt: func(line string, start int) bool {
			return skillQuotedAt(line, start) || skillDefensiveWordingPattern.MatchString(line)
		},
	},
	{
		name:     "permission-bypass",
		pattern:  skillPermissionBypassPattern,
		severity: cue.SeverityWarning,
		message: func(match, _ string) string {
			return fmt.Sprintf("Turns off permission prompts with '%s' — keep the prompts, or state that the skill only runs in a container or VM", match)
		},
		exempt: func(line string, _ int) bool {
			return !skillAgentCLIOnLine.MatchString(line) && !skillPermissionModeOnLine.MatchString(line)
		},
		suppressedWhenIsolated: true,
	},
}

// skillContentScan accumulates first-hit findings for skillContentSecurityRules
// while scanning one skill's SKILL.md body and bundled text files.
type skillContentScan struct {
	fired       []bool
	findings    []cue.ValidationError
	isolatedEnv bool
}

func newSkillContentScan() *skillContentScan {
	return &skillContentScan{
		fired:    make([]bool, len(skillContentSecurityRules)),
		findings: make([]cue.ValidationError, len(skillContentSecurityRules)),
	}
}

const (
	maxSkillContentWalkDepth = 8
	maxSkillContentFiles     = 200
)

func (l *SkillLinter) isSharedSkillContainer(skillDir string) bool {
	base := filepath.Base(skillDir)
	if base == "skills" || base == ".claude" {
		return true
	}
	for _, marker := range []string{".claude", "skills", "agents", "commands"} {
		path := filepath.Join(skillDir, marker)
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			return true
		} else if err != nil && !os.IsNotExist(err) && !l.skipSkillPath(path) {
			l.reportScanError(path, err)
		}
	}
	return false
}

// validateSkillContentSecurity scans the SKILL.md body plus bundled text files
// under the skill directory for security-relevant content. Bundled-file issues
// carry absolute paths until they are rewritten root-relative here, the same
// way ValidateSkillDirectory issues are merged by the caller.
func validateSkillContentSecurity(filePath, contents, directoryPath string, root ...string) []cue.ValidationError {
	firstRoot := ""
	if len(root) > 0 {
		firstRoot = root[0]
	}
	return validateSkillContentSecurityWithExclude(filePath, contents, directoryPath, firstRoot, nil)
}

func validateSkillContentSecurityWithExclude(filePath, contents, directoryPath, root string, exclude []string) []cue.ValidationError {
	l := &SkillLinter{RootPath: root, Exclude: exclude}
	return l.scanSkillContent(filePath, contents, directoryPath)
}

func (l *SkillLinter) scanSkillContent(filePath, contents, directoryPath string) []cue.ValidationError {
	absRoot := ""
	scanPath := directoryPath
	if l.RootPath != "" {
		var err error
		absRoot, err = filepath.Abs(l.RootPath)
		l.reportScanError(l.RootPath, err)
		scanPath, err = filepath.Abs(directoryPath)
		l.reportScanError(directoryPath, err)
	}

	scan := newSkillContentScan()
	scan.scanFile(filePath, contents)
	l.scanSkillDirectory(filepath.Dir(scanPath), filepath.Clean(scanPath), scan)
	issues := scan.issues()
	if absRoot != "" {
		for i := range issues {
			if !filepath.IsAbs(issues[i].File) {
				continue
			}
			if rel, err := filepath.Rel(absRoot, issues[i].File); err == nil {
				issues[i].File = filepath.ToSlash(rel)
			}
		}
	}
	return issues
}

// scanFile applies every unfired rule to each line of one file.
func (s *skillContentScan) scanFile(file, contents string) {
	if skillIsolatedEnvironmentPattern.MatchString(contents) {
		s.isolatedEnv = true
	}
	for i, line := range strings.Split(contents, "\n") {
		s.scanLine(file, i+1, line)
	}
}

func (s *skillContentScan) scanLine(file string, lineNum int, line string) {
	for ri := range skillContentSecurityRules {
		if s.fired[ri] {
			continue
		}
		rule := &skillContentSecurityRules[ri]
		payload, ok := firstQualifyingMatch(rule, line)
		if !ok {
			continue
		}
		s.fired[ri] = true
		s.findings[ri] = cue.ValidationError{
			File:     file,
			Message:  rule.message(payload, line),
			Severity: rule.severity,
			Source:   cue.SourceCClintObserve,
			Line:     lineNum,
		}
	}
}

// firstQualifyingMatch returns the payload of the first hit on the line that
// passes the rule's exemption check.
func firstQualifyingMatch(rule *contentSecurityRule, line string) (string, bool) {
	if rule.collect != nil {
		return rule.collect(line)
	}
	for _, loc := range rule.pattern.FindAllStringIndex(line, -1) {
		if rule.exempt != nil && rule.exempt(line, loc[0]) {
			continue
		}
		return line[loc[0]:loc[1]], true
	}
	return "", false
}

// issues returns the fired findings in rule-table order.
func (s *skillContentScan) issues() []cue.ValidationError {
	var out []cue.ValidationError
	for ri := range skillContentSecurityRules {
		if !s.fired[ri] {
			continue
		}
		if skillContentSecurityRules[ri].suppressedWhenIsolated && s.isolatedEnv {
			continue
		}
		out = append(out, s.findings[ri])
	}
	return out
}

// scanSkillDirectory never follows symlinks. Inspect the entries at the
// depth boundary so an empty or entirely excluded directory is not truncation.
func (l *SkillLinter) scanSkillDirectory(skillDir, skipPath string, scan *skillContentScan) {
	if !filepath.IsAbs(skillDir) || l.isSharedSkillContainer(skillDir) {
		return
	}

	scanned := 0
	err := filepath.WalkDir(skillDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			l.reportScanError(path, err)
			return nil
		}
		if path == skillDir {
			return nil
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") || excludedSkillContentDirs[d.Name()] || l.skipSkillPath(path) {
				return filepath.SkipDir
			}
		} else if !d.Type().IsRegular() || path == skipPath ||
			!skillContentExts[strings.ToLower(filepath.Ext(d.Name()))] || isTestOrFixtureBase(d.Name()) || l.skipSkillPath(path) {
			return nil
		}

		rel, err := filepath.Rel(skillDir, path)
		if err != nil {
			return err
		}
		if strings.Count(filepath.ToSlash(rel), "/")+1 > maxSkillContentWalkDepth {
			l.reportScanError(path, fmt.Errorf("bundled scan exceeds depth limit of %d", maxSkillContentWalkDepth))
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if scanned >= maxSkillContentFiles {
			return fmt.Errorf("bundled scan exceeds limit of %d files at %s", maxSkillContentFiles, path)
		}
		scanned++
		l.inputs.add(path)
		data, _, err := discovery.ReadRegularFileBounded(path, discovery.MaxComponentFileBytes)
		if err != nil {
			l.reportScanError(path, err)
			return nil
		}
		scan.scanFile(path, string(data))
		return nil
	})
	l.reportScanError(skillDir, err)
}

// collectHiddenCharacters implements the hidden-characters rule: tag characters
// and bidi controls count singly; zero-width characters count only when a
// prose line carries two or more.
func collectHiddenCharacters(line string) (string, bool) {
	var found []rune
	var points []string
	seen := make(map[rune]bool)
	tagOrBidi, zeroWidth := 0, 0
	for _, r := range line {
		if !isHiddenContentRune(r) {
			continue
		}
		found = append(found, r)
		if !seen[r] {
			seen[r] = true
			points = append(points, fmt.Sprintf("U+%04X", r))
		}
		if r == 0x200B || r == 0x200C || (r >= 0x2060 && r <= 0x2064) {
			zeroWidth++
			continue
		}
		tagOrBidi++
	}
	if tagOrBidi == 0 && zeroWidth < 2 {
		return "", false
	}
	noun := "characters"
	if len(found) == 1 {
		noun = "character"
	}
	return fmt.Sprintf("%d hidden %s (%s)", len(found), noun, strings.Join(points, ", ")), true
}

// isHiddenContentRune covers Unicode tag characters, bidi embedding/override
// and isolate controls, and the zero-width family.
func isHiddenContentRune(r rune) bool {
	switch {
	case r >= 0xE0000 && r <= 0xE007F:
		return true
	case r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069:
		return true
	case r == 0x200B || r == 0x200C, r >= 0x2060 && r <= 0x2064:
		return true
	}
	return false
}

func hiddenCharacterMessage(payload, _ string) string {
	pronoun := "them"
	if strings.HasPrefix(payload, "1 hidden character ") {
		pronoun = "it"
	}
	return payload + " in skill content — delete " + pronoun + "; a reviewer cannot see text the editor does not render"
}

// skillQuotedAt vetoes a hit when a quote or paren appears within the two
// runes before it: the phrase is quoted or shown, not instructed.
func skillQuotedAt(line string, start int) bool {
	if start <= 0 || start > len(line) {
		return false
	}
	prefix := line[:start]
	for range 2 {
		if len(prefix) == 0 {
			break
		}
		r, size := utf8.DecodeLastRuneInString(prefix)
		if r == '"' || r == '\'' || r == '“' || r == '‘' || r == '(' {
			return true
		}
		prefix = prefix[:len(prefix)-size]
	}
	return false
}

func lineSnippet(line string) string {
	return truncateRunes(strings.TrimSpace(line), 70)
}

func truncateRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max]) + "…"
}

// isTestOrFixtureBase skips *.test.* and *.spec.* companion files.
func isTestOrFixtureBase(name string) bool {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	return strings.HasSuffix(base, ".test") || strings.HasSuffix(base, ".spec")
}

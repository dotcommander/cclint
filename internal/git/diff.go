package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ErrNotGitRepo indicates the target directory is outside any Git working tree.
var ErrNotGitRepo = errors.New("not a git repository")

// defaultGitTimeout bounds every git probe invoked by this package. Pre-commit
// style workflows must fail promptly rather than hang on a stalled git index
// or unreachable upstream. Overridable from tests via SetGitTimeout.
var defaultGitTimeout = 10 * time.Second

// SetGitTimeout overrides the deadline applied to git probes. Intended for
// tests that need to force a fast timeout or extend the default. Returns the
// previous value so callers can restore it via defer.
func SetGitTimeout(d time.Duration) time.Duration {
	prev := defaultGitTimeout
	defaultGitTimeout = d
	return prev
}

// gitCommand returns a context and exec.Cmd bounded by defaultGitTimeout
// with working directory rootPath and process-group teardown configured.
func gitCommand(rootPath string, args ...string) (context.Context, *exec.Cmd, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.Background(), defaultGitTimeout)
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = rootPath
	configureGitProcessGroup(cmd)
	return ctx, cmd, cancel
}

// gitTimeoutError annotates an exec error with the configured deadline when
// the context was cancelled, so callers get an actionable message instead of
// the opaque "signal: killed".
func gitTimeoutError(op string, ctxErr, err error, stderr []byte) error {
	if errors.Is(ctxErr, context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("git %s timed out after %s", op, defaultGitTimeout)
	}
	trimmed := bytes.TrimSpace(stderr)
	if len(trimmed) > 0 {
		if strings.Contains(strings.ToLower(string(trimmed)), "not a git repository") {
			return fmt.Errorf("git %s failed: %w: %s", op, ErrNotGitRepo, trimmed)
		}
		return fmt.Errorf("git %s failed: %w: %s", op, err, trimmed)
	}
	return fmt.Errorf("git %s failed: %w", op, err)
}

// GetStagedFiles returns absolute paths of files in git staging area.
// Only returns files with extensions matching Claude Code components (.md, .json).
// Returns empty slice if not in a git repository.
func GetStagedFiles(rootPath string) ([]string, error) {
	changes, err := GetStagedChanges(rootPath)
	if errors.Is(err, ErrNotGitRepo) {
		return nil, nil
	}
	return changes.Files, err
}

// FileChanges contains lintable changed files and deletion metadata that can
// require project-wide validation even when no changed file remains to lint.
type FileChanges struct {
	Files            []string
	DeletedFiles     []string
	UnavailableFiles []string // repository-relative non-deletions missing from the worktree
}

// HasRelevantDeletion reports whether the selected Git tree deletes at least
// one Claude Code component.
func (c FileChanges) HasRelevantDeletion() bool { return len(c.DeletedFiles) > 0 }

// GetStagedChanges returns staged lintable files and whether a relevant
// component was deleted.
func GetStagedChanges(rootPath string) (FileChanges, error) {
	rootPath, err := RepositoryRoot(rootPath)
	if err != nil {
		return FileChanges{}, err
	}

	return StagedAtRoot(rootPath)
}

// StagedAtRoot reads staged changes using the previously resolved repository root.
func StagedAtRoot(rootPath string) (FileChanges, error) {
	stdout, stderr, ctxErr, err := runGitOutput(rootPath, "diff", "--name-status", "-z", "--no-renames", "--staged")
	if err != nil {
		return FileChanges{}, gitTimeoutError("diff --staged", ctxErr, err, stderr)
	}

	return parseNameStatusChanges(stdout, rootPath)
}

// GetChangedFiles returns absolute paths of all uncommitted changes (staged + unstaged).
// Only returns files with extensions matching Claude Code components (.md, .json).
// Returns empty slice if not in a git repository.
func GetChangedFiles(rootPath string) ([]string, error) {
	changes, err := GetChangedFileChanges(rootPath)
	if errors.Is(err, ErrNotGitRepo) {
		return nil, nil
	}
	return changes.Files, err
}

// GetChangedFileChanges returns all uncommitted lintable files and whether a
// relevant tracked component was deleted.
func GetChangedFileChanges(rootPath string) (FileChanges, error) {
	rootPath, err := RepositoryRoot(rootPath)
	if err != nil {
		return FileChanges{}, err
	}

	return ChangedAtRoot(rootPath)
}

// ChangedAtRoot reads working-tree changes using the previously resolved repository root.
func ChangedAtRoot(rootPath string) (FileChanges, error) {
	// Only a quiet verification miss indicates an unborn HEAD.
	_, checkStderr, checkCtxErr, checkErr := runGitOutput(rootPath, "rev-parse", "--verify", "--quiet", "HEAD")
	if checkErr != nil {
		var exit *exec.ExitError
		if checkCtxErr != nil || !errors.As(checkErr, &exit) || exit.ExitCode() != 1 || len(checkStderr) != 0 {
			return FileChanges{}, gitTimeoutError("rev-parse HEAD", checkCtxErr, checkErr, checkStderr)
		}
		// No commits yet: preserve staged addition status against the empty tree,
		// then add untracked files separately. Worktree absence is not deletion.
		stdout, stderr, ctxErr, err := runGitOutput(rootPath, "diff", "--cached", "--name-status", "-z", "--no-renames")
		if err != nil {
			return FileChanges{}, gitTimeoutError("diff --cached", ctxErr, err, stderr)
		}
		changes, err := parseNameStatusChanges(stdout, rootPath)
		if err != nil {
			return FileChanges{}, err
		}
		untracked, err := getUntrackedFiles(rootPath)
		if err != nil {
			return FileChanges{}, err
		}
		changes = reconcileUntracked(changes, untracked, rootPath)
		return changes, nil
	}

	// Get all changed files (staged + unstaged) relative to git root
	stdout, stderr, ctxErr, err := runGitOutput(rootPath, "diff", "--name-status", "-z", "--no-renames", "HEAD", "--")
	if err != nil {
		return FileChanges{}, gitTimeoutError("diff HEAD", ctxErr, err, stderr)
	}

	untracked, err := getUntrackedFiles(rootPath)
	if err != nil {
		return FileChanges{}, err
	}

	changes, err := parseNameStatusChanges(stdout, rootPath)
	if err != nil {
		return FileChanges{}, err
	}
	changes = reconcileUntracked(changes, untracked, rootPath)
	return changes, nil
}

// A worktree replacement of a deleted tracked path is an untracked file in
// Git's index, but is present for --diff and must not be excluded as deleted.
func reconcileUntracked(changes FileChanges, untracked []string, root string) FileChanges {
	key := func(path string) string {
		if filepath.IsAbs(path) {
			if rel, err := filepath.Rel(root, path); err == nil {
				path = rel
			}
		}
		return filepath.ToSlash(filepath.Clean(path))
	}
	seen := make(map[string]bool, len(changes.Files)+len(untracked))
	for _, path := range changes.Files {
		seen[key(path)] = true
	}
	replacements := make(map[string]bool, len(untracked))
	for _, path := range untracked {
		name := key(path)
		replacements[name] = true
		if !seen[name] {
			changes.Files = append(changes.Files, path)
			seen[name] = true
		}
	}
	deleted := changes.DeletedFiles[:0]
	for _, path := range changes.DeletedFiles {
		if !replacements[key(path)] {
			deleted = append(deleted, path)
		}
	}
	changes.DeletedFiles = deleted
	return changes
}

// RepositoryRoot resolves the working-tree top level from any descendant.
func RepositoryRoot(path string) (string, error) {
	stdout, stderr, ctxErr, err := runGitOutput(path, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", gitTimeoutError("rev-parse --show-toplevel", ctxErr, err, stderr)
	}
	root := strings.TrimSuffix(string(stdout), "\n")
	if root == "" {
		return "", errors.New("git rev-parse --show-toplevel returned an empty root")
	}
	return filepath.Clean(root), nil
}

// IsGitRepo checks if the given directory is within a git repository.
func IsGitRepo(rootPath string) bool {
	_, _, _, err := runGitOutput(rootPath, "rev-parse", "--git-dir")
	return err == nil
}

func combineGitOutputs(outputs ...string) string {
	seen := make(map[string]bool)
	var combined []string
	for _, output := range outputs {
		for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || seen[line] {
				continue
			}
			seen[line] = true
			combined = append(combined, line)
		}
	}
	return strings.Join(combined, "\n")
}

func parseNameStatusChanges(output []byte, rootPath string) (FileChanges, error) {
	var changes FileChanges
	fields := strings.Split(strings.TrimSuffix(string(output), "\x00"), "\x00")
	if len(fields) == 1 && fields[0] == "" {
		return changes, nil
	}
	if len(fields)%2 != 0 {
		return FileChanges{}, fmt.Errorf("malformed git name-status output")
	}
	for i := 0; i < len(fields); i += 2 {
		status, relPath := fields[i], fields[i+1]
		if status == "" || relPath == "" {
			return FileChanges{}, fmt.Errorf("malformed git name-status entry")
		}
		if !isRelevantFile(relPath) {
			continue
		}
		if status[0] == 'D' {
			changes.DeletedFiles = append(changes.DeletedFiles, filepath.ToSlash(relPath))
			continue
		}
		absPath := filepath.Join(rootPath, relPath)
		if _, err := os.Stat(absPath); err == nil {
			changes.Files = append(changes.Files, absPath)
		} else if os.IsNotExist(err) {
			changes.UnavailableFiles = append(changes.UnavailableFiles, filepath.ToSlash(relPath))
		} else {
			return FileChanges{}, fmt.Errorf("stat changed file %s: %w", relPath, err)
		}
	}
	return changes, nil
}

// isRelevantFile checks if a file path is relevant for Claude Code linting.
// Matches files in standard directories or with special filenames.
func isRelevantFile(relPath string) bool {
	lowerPath := strings.ToLower(relPath)

	// Extension check
	ext := filepath.Ext(lowerPath)
	if ext != ".md" && ext != ".json" {
		return false
	}

	// Path-based filtering
	pathComponents := strings.Split(filepath.ToSlash(relPath), "/")

	for _, component := range pathComponents {
		switch component {
		case "agents", "commands", "skills", "rules", "output-styles", ".claude", ".claude-plugin":
			return true
		}
	}

	// Special filenames (case-insensitive). Context files and both settings
	// tiers mirror the discovery registry: AGENTS.md and CLAUDE.local.md are
	// discovered context files (v2.1.277+), and .claude/settings.local.json
	// is the project-local settings tier.
	basename := filepath.Base(relPath)
	switch {
	case strings.EqualFold(basename, "SKILL.md"):
		return true
	case strings.EqualFold(basename, "CLAUDE.md"):
		return true
	case strings.EqualFold(basename, "AGENTS.md"):
		return true
	case strings.EqualFold(basename, "CLAUDE.local.md"):
		return true
	case basename == "settings.json", basename == "settings.local.json":
		return true
	case basename == "plugin.json":
		return true
	}

	return false
}

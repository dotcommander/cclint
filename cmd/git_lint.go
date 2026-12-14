package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/dotcommander/cclint/internal/crossfile"
	"github.com/dotcommander/cclint/internal/discovery"
	"github.com/dotcommander/cclint/internal/git"
	"github.com/dotcommander/cclint/internal/lint"
)

// runGitLint lints files based on git status (--diff or --staged)
func runGitLint(opts executionOptions, cmd *lintCommand) error {
	cfg, err := loadCLIConfig(opts)
	if err != nil {
		return err
	}

	// Determine git root (use current directory if rootPath not specified)
	gitRoot := cfg.Root
	if stringValue(opts.root) == "" && !cfg.RootExplicit {
		// Use current working directory for git operations
		gitRoot, err = os.Getwd()
		if err != nil {
			return fmt.Errorf("failed to get current directory: %w", err)
		}
	}

	repoRoot, rootErr := git.RepositoryRoot(gitRoot)
	if rootErr != nil {
		if errors.Is(rootErr, git.ErrNotGitRepo) {
			if !cfg.Quiet {
				fmt.Fprintf(os.Stderr, "Warning: Not in a git repository. Falling back to full lint.\n\n")
			}
			return runLint(opts)
		}
		return rootErr
	}
	if stringValue(opts.root) == "" && !cfg.RootExplicit {
		cfg.Root = repoRoot
	}

	// Get files from git
	var changes git.FileChanges
	if boolValue(cmd.Staged) {
		changes, err = git.StagedAtRoot(repoRoot)
	} else if boolValue(cmd.Diff) {
		changes, err = git.ChangedAtRoot(repoRoot)
	}
	if err != nil {
		return fmt.Errorf("error getting git files: %w", err)
	}

	// Git returns canonical repository paths; keep the explicit root's logical
	// spelling for discovery, diagnostics and exclusions.
	cfg.Root, err = filepath.Abs(cfg.Root)
	if err != nil {
		return fmt.Errorf("cannot resolve project root: %w", err)
	}
	canonicalRoot, err := filepath.EvalSymlinks(cfg.Root)
	if err != nil {
		return fmt.Errorf("cannot resolve project root: %w", err)
	}
	eligiblePath := func(path string) (string, error) {
		relative, err := filepath.Rel(canonicalRoot, path)
		if err != nil {
			return "", fmt.Errorf("cannot locate Git path %s relative to %s: %w", path, canonicalRoot, err)
		}
		if !filepath.IsLocal(relative) || discovery.IsExcluded(filepath.ToSlash(relative), cfg.Exclude) {
			return "", nil
		}
		if stringValue(cmd.Type) == "" && !crossfile.IsSkillReference(filepath.ToSlash(relative)) {
			if _, err := discovery.DetectFileType(filepath.Join(cfg.Root, relative), cfg.Root); err != nil {
				if !cfg.Quiet && cfg.Verbose {
					fmt.Fprintf(os.Stderr, "Skipping non-component file: %s\n", filepath.ToSlash(relative))
				}
				return "", nil
			}
		}
		return relative, nil
	}

	discoverer := discovery.NewFileDiscovery(cfg.Root, cfg.FollowSymlinks).WithExclude(cfg.Exclude)
	if boolValue(cmd.Staged) {
		var missing []string
		for _, path := range changes.UnavailableFiles {
			relative, err := eligiblePath(filepath.Join(repoRoot, path))
			if err != nil {
				return err
			}
			if relative == "" {
				continue
			}
			// The missing leaf is expected here. Honor any policy skip
			// encountered while inspecting the path leading to it.
			allowed, err := discoverer.CheckPath(relative)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("cannot inspect staged path %s: %w", relative, err)
			}
			if allowed || err != nil {
				missing = append(missing, filepath.ToSlash(relative))
			}
		}
		if len(missing) != 0 {
			return fmt.Errorf("staged files missing from working tree: %q; restore them or stage their deletion", missing)
		}
	}

	deletedReferences := make(map[string]bool)
	escape := strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`, "{", `\{`)
	var deleted []string
	for _, path := range changes.DeletedFiles {
		relative, err := eligiblePath(filepath.Join(repoRoot, path))
		if err != nil {
			return err
		}
		if relative != "" {
			if crossfile.IsSkillReference(filepath.ToSlash(relative)) {
				deletedReferences[filepath.ToSlash(relative)] = true
				continue
			}
			// Exclusions use doublestar syntax. A Git filename is literal.
			deleted = append(deleted, escape.Replace(filepath.ToSlash(relative)))
		}
	}
	cfg.Exclude = append(cfg.Exclude, deleted...)
	discoverer.WithExclude(cfg.Exclude).WithOmittedPaths(deletedReferences)
	referencesChanged := len(deletedReferences) > 0
	selected := changes.Files[:0]
	for _, file := range changes.Files {
		relative, err := eligiblePath(file)
		if err != nil {
			return err
		}
		if relative != "" {
			allowed, err := discoverer.CheckPath(relative)
			if err != nil {
				return fmt.Errorf("cannot inspect Git path %s: %w", relative, err)
			}
			if allowed {
				if stringValue(cmd.Type) == "" && crossfile.IsSkillReference(filepath.ToSlash(relative)) {
					referencesChanged = true
					continue
				}
				selected = append(selected, filepath.Join(cfg.Root, relative))
			}
		}
	}

	skillsOnly := referencesChanged && len(deleted) == 0
	widen := skillsOnly || len(deleted) > 0
	var summary *lint.LintSummary
	if len(selected) > 0 {
		selection := selectionOptions(cfg)
		selection.GitSelection = true
		selection.DeletedReferences = deletedReferences
		summary, err = lint.LintFilesWithOptions(selected, cfg.Root, stringValue(cmd.Type), selection)
		if err != nil {
			return err
		}
	} else if !widen {
		return runEmptyGit(cfg, opts)
	}

	if widen {
		stop := func() {}
		if summary == nil {
			stop = startSpinner(cfg)
		}
		result, err := newOrchestrator(cfg, opts).RunWithSelection(summary, deletedReferences, skillsOnly)
		stop()
		if err != nil {
			return err
		}
		err = reportLintOutcome(cfg, opts, result, func() error {
			return formatFullRunOutput(cfg, result)
		})
		if err != nil && summary == nil {
			return fmt.Errorf("error formatting output: %w", err)
		}
		return err
	}
	result, err := processSelected(cfg, opts, summary)
	if err != nil {
		return err
	}
	if err := reportLintOutcome(cfg, opts, result, func() error {
		return formatSummaryOutput(cfg, summary, result)
	}); err != nil {
		return fmt.Errorf("error formatting output: %w", err)
	}

	return nil
}

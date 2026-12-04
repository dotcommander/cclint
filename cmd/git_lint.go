package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/dotcommander/cclint/internal/discovery"
	"github.com/dotcommander/cclint/internal/git"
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
	if rootErr == nil && stringValue(opts.root) == "" && !cfg.RootExplicit {
		cfg.Root = repoRoot
		gitRoot = repoRoot
	}
	// Check if in git repository
	if !git.IsGitRepo(gitRoot) {
		if !cfg.Quiet {
			fmt.Fprintf(os.Stderr, "Warning: Not in a git repository. Falling back to full lint.\n\n")
		}
		return runLint(opts)
	}

	if rootErr != nil {
		return rootErr
	}

	// Get files from git
	var changes git.FileChanges
	if boolValue(cmd.Staged) {
		changes, err = git.GetStagedChanges(gitRoot)
	} else if boolValue(cmd.Diff) {
		changes, err = git.GetChangedFileChanges(gitRoot)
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
		if stringValue(cmd.Type) == "" {
			if _, err := discovery.DetectFileType(filepath.Join(cfg.Root, relative), cfg.Root); err != nil {
				if !cfg.Quiet && cfg.Verbose {
					fmt.Fprintf(os.Stderr, "Skipping non-component file: %s\n", filepath.ToSlash(relative))
				}
				return "", nil
			}
		}
		return relative, nil
	}

	escape := strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`, "{", `\{`)
	var deleted []string
	for _, path := range changes.DeletedFiles {
		relative, err := eligiblePath(filepath.Join(repoRoot, path))
		if err != nil {
			return err
		}
		if relative != "" {
			// Exclusions use doublestar syntax. A Git filename is literal.
			deleted = append(deleted, escape.Replace(filepath.ToSlash(relative)))
		}
	}
	if len(deleted) > 0 {
		cfg.Exclude = append(cfg.Exclude, deleted...)
		return runLintWithConfig(cfg, opts)
	}

	discoverer := discovery.NewFileDiscovery(cfg.Root, cfg.FollowSymlinks)
	selected := changes.Files[:0]
	for _, file := range changes.Files {
		relative, err := eligiblePath(file)
		if err != nil {
			return err
		}
		if relative != "" && discoverer.AllowsPath(relative) {
			selected = append(selected, filepath.Join(cfg.Root, relative))
		}
	}

	if len(selected) == 0 {
		if !cfg.Quiet {
			fmt.Println("No files to lint")
		}
		return nil
	}

	summary, err := lintSelectedFiles(cfg, selected, cfg.Root, stringValue(cmd.Type))
	if err != nil {
		return err
	}

	result, err := processSelected(cfg, opts, summary)
	if err != nil {
		return err
	}
	if err := reportLintOutcome(cfg, opts, fullLintOutcome(result), func() error {
		return formatSummaryOutput(cfg, summary)
	}); err != nil {
		return fmt.Errorf("error formatting output: %w", err)
	}

	return nil
}

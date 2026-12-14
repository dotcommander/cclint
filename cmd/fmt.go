package cmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/dotcommander/cclint/internal/discovery"
	"github.com/dotcommander/cclint/internal/format"
	"github.com/dotcommander/cclint/internal/output"
)

type fmtCommand struct {
	stdout io.Writer
	Check  bool     `help:"Exit 1 if files would change."`
	Write  bool     `short:"w" help:"Write changes in place."`
	Diff   bool     `help:"Show diff of what would change."`
	Files  []string `name:"file" help:"Explicit file path to format (relative to an explicit project root, otherwise cwd)."`
	Type   string   `short:"t" help:"Force component type."`
	Args   []string `arg:"" optional:"" name:"files"`
}

func (cmd *fmtCommand) Run(opts executionOptions) error { return runFmt(opts, cmd) }

func (cmd *fmtCommand) printf(pattern string, args ...any) error {
	w := cmd.stdout
	if w == nil {
		w = os.Stdout
	}
	out := output.NewCheckedWriter(w)
	fmt.Fprintf(out, pattern, args...)
	return out.Err()
}

func runFmt(opts executionOptions, cmd *fmtCommand) error {
	// Load configuration
	cfg, err := loadCLIConfig(opts)
	if err != nil {
		return fmt.Errorf("error loading configuration: %w", err)
	}

	// Discovery and type detection must use the same absolute root as selections.
	cfg.Root, err = filepath.Abs(cfg.Root)
	if err != nil {
		return fmt.Errorf("cannot resolve project root: %w", err)
	}

	opts.quiet = &cfg.Quiet
	verbose := cfg.Verbose && !cfg.Quiet
	opts.verbose = &verbose

	// Determine which files to format
	selectionRoot := ""
	if cfg.RootExplicit {
		selectionRoot = cfg.Root
	}
	filesToFormat, err := collectFilesToFormatWithPolicy(cmd, cfg.Root, selectionRoot, cfg.Exclude, cfg.FollowSymlinks)
	if err != nil {
		return err
	}

	if len(filesToFormat) == 0 {
		return fmt.Errorf("no files to format")
	}

	changedCount := 0
	for _, filePath := range filesToFormat {
		changed, fmtErr := formatOneFile(opts, cmd, filePath, cfg.Root)
		if fmtErr != nil {
			return fmtErr
		}
		if changed {
			changedCount++
		}
	}

	if err := printFmtSummary(opts, cmd, len(filesToFormat), changedCount); err != nil {
		return err
	}

	// Check mode: exit 1 if files need formatting
	if cmd.Check && changedCount > 0 {
		exitFunc(1)
	}

	return nil
}

// formatOneFile validates, reads, formats, and outputs a single file.
// Returns true if the file needed formatting, or an error for fatal failures.
func formatOneFile(opts executionOptions, cmd *fmtCommand, filePath, root string) (bool, error) {
	absPath, err := discovery.ValidateFilePath(filePath)
	if err != nil {
		return false, fmt.Errorf("cannot format %s: %w", filePath, err)
	}

	fileType, skip, err := resolveFileType(opts, cmd, absPath, filePath, root)
	if err != nil {
		return false, err
	}
	if skip {
		return false, nil
	}

	if !strings.HasSuffix(strings.ToLower(absPath), ".md") {
		if boolValue(opts.verbose) {
			fmt.Fprintf(os.Stderr, "Skipping %s: not a markdown file\n", filePath)
		}
		return false, nil
	}

	logicalPath, err := filepath.Abs(filePath)
	if err != nil {
		return false, fmt.Errorf("cannot resolve %s: %w", filePath, err)
	}

	original, err := readFormatSource(logicalPath)
	if err != nil {
		return false, fmt.Errorf("error reading %s: %w", filePath, err)
	}

	formatter := format.NewComponentFormatter(fileType.String())
	formatted, err := formatter.Format(original.text)
	if err != nil {
		return false, fmt.Errorf("error formatting %s: %w", filePath, err)
	}

	if original.text == formatted {
		if boolValue(opts.verbose) {
			return false, cmd.printf("%s already formatted\n", filePath)
		}
		return false, nil
	}

	return true, emitFormatted(opts, cmd, logicalPath, filePath, original, formatted)
}

// resolveFileType determines the component type for a file. If the type cannot
// be resolved (and is not a fatal error), skip is returned as true.
func resolveFileType(opts executionOptions, cmd *fmtCommand, absPath, displayPath, root string) (discovery.FileType, bool, error) {
	if cmd.Type != "" {
		ft, err := discovery.ParseFileType(cmd.Type)
		return ft, false, err
	}

	ft, err := discovery.DetectFileType(absPath, root)
	if err != nil {
		if !boolValue(opts.quiet) {
			fmt.Fprintf(os.Stderr, "Skipping %s: %v\n", displayPath, err)
		}
		return 0, true, nil
	}
	return ft, false, nil
}

// emitFormatted writes or displays the formatted output based on the active mode.
func emitFormatted(opts executionOptions, cmd *fmtCommand, logicalPath, displayPath string, original formatSource, formatted string) error {
	switch {
	case cmd.Check:
		if !boolValue(opts.quiet) {
			return cmd.printf("%s needs formatting\n", displayPath)
		}
	case cmd.Diff:
		return cmd.printf("%s", format.Diff(original.text, formatted, displayPath))
	case cmd.Write:
		recovery, err := replaceFormattedFile(logicalPath, original, formatted, exchangeFormatFiles)
		if err != nil {
			return fmt.Errorf("error writing %s: %w", displayPath, err)
		}
		if !boolValue(opts.quiet) {
			if err := cmd.printf("Formatted %s (recovery file retained at %s)\n", displayPath, recovery); err != nil {
				return fmt.Errorf("formatted %s, recovery file retained at %s, failed to print confirmation: %w", displayPath, recovery, err)
			}
		}
	default:
		return cmd.printf("%s", formatted)
	}
	return nil
}

type formatSource struct {
	info os.FileInfo
	text string
}

// Capture identity and bytes from the same open file.
func readFormatSource(path string) (formatSource, error) {
	data, info, err := discovery.ReadRegularFileBounded(path, discovery.MaxComponentFileBytes)
	if err != nil {
		return formatSource{}, err
	}
	return formatSource{info: info, text: string(data)}, nil
}

// replaceFormattedFile prepares the complete replacement beside the original.
// Resolve links first to preserve an explicitly selected link. Exchange keeps the
// displaced inode under its recovery name so an editor with an open descriptor
// can still save to it after the formatter returns.
func replaceFormattedFile(path string, original formatSource, content string, exchange func(string, string) error) (string, error) {
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(target)
	if err != nil {
		return "", err
	}
	if !os.SameFile(info, original.info) {
		return "", fmt.Errorf("%s changed during formatting", path)
	}
	temporary, err := os.CreateTemp(filepath.Dir(target), ".cclint-recovery-*")
	if err != nil {
		return "", err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(temporary.Name())
		}
	}()
	defer temporary.Close()
	if _, err := temporary.WriteString(content); err != nil {
		return "", err
	}
	if err := temporary.Chmod(info.Mode()); err != nil {
		return "", err
	}
	if err := temporary.Sync(); err != nil {
		return "", err
	}
	if err := temporary.Close(); err != nil {
		return "", err
	}
	current, err := readFormatSource(path)
	if err != nil {
		return "", err
	}
	if !os.SameFile(original.info, current.info) || current.text != original.text || current.info.Mode() != original.info.Mode() {
		return "", fmt.Errorf("%s changed during formatting", path)
	}
	if err := exchange(temporary.Name(), target); err != nil {
		return "", fmt.Errorf("cannot exchange formatted file %s: %w", path, err)
	}
	// After exchange this path holds user data, so never clean it up.
	cleanup = false
	displacedInfo, err := os.Lstat(temporary.Name())
	if err != nil || !os.SameFile(original.info, displacedInfo) {
		return temporary.Name(), fmt.Errorf("%s changed during formatting, displaced file retained at %s", path, temporary.Name())
	}
	displaced, err := readFormatSource(temporary.Name())
	if err != nil {
		return temporary.Name(), fmt.Errorf("cannot verify displaced file for %s, recovery file retained at %s: %w", path, temporary.Name(), err)
	}
	if !os.SameFile(original.info, displaced.info) || displaced.text != original.text || displaced.info.Mode() != original.info.Mode() {
		return temporary.Name(), fmt.Errorf("%s changed during formatting, displaced file retained at %s", path, temporary.Name())
	}
	return temporary.Name(), nil
}

// printFmtSummary prints the formatting summary when multiple files were processed.
func printFmtSummary(opts executionOptions, cmd *fmtCommand, totalFiles, changedCount int) error {
	if boolValue(opts.quiet) || totalFiles <= 1 {
		return nil
	}

	if changedCount == 0 {
		return cmd.printf("\nAll %d files already formatted\n", totalFiles)
	}

	if cmd.Write {
		return cmd.printf("\nFormatted %d of %d files\n", changedCount, totalFiles)
	}
	return cmd.printf("\n%d of %d files need formatting\n", changedCount, totalFiles)
}

package cmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/dotcommander/cclint/internal/discovery"
	"github.com/dotcommander/cclint/internal/format"
)

type fmtCommand struct {
	Check bool     `help:"Exit 1 if files would change."`
	Write bool     `short:"w" help:"Write changes in place."`
	Diff  bool     `help:"Show diff of what would change."`
	Files []string `name:"file" help:"Explicit file path to format (relative to an explicit project root, otherwise cwd)."`
	Type  string   `short:"t" help:"Force component type."`
	Args  []string `arg:"" optional:"" name:"files"`
}

func (cmd *fmtCommand) Run(opts executionOptions) error { return runFmt(opts, cmd) }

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
	filesToFormat, err := collectFilesToFormat(cmd, cfg.Root, selectionRoot, cfg.Exclude)
	if err != nil {
		return err
	}

	if len(filesToFormat) == 0 {
		return fmt.Errorf("no files to format")
	}

	// Format each file, collecting results
	var needsFormatting []string
	totalFiles := len(filesToFormat)

	for _, filePath := range filesToFormat {
		changed, fmtErr := formatOneFile(opts, cmd, filePath, cfg.Root)
		if fmtErr != nil {
			return fmtErr
		}
		if changed {
			needsFormatting = append(needsFormatting, filePath)
		}
	}

	printFmtSummary(opts, cmd, totalFiles, len(needsFormatting))

	// Check mode: exit 1 if files need formatting
	if cmd.Check && len(needsFormatting) > 0 {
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
			fmt.Printf("%s already formatted\n", filePath)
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
			fmt.Printf("%s needs formatting\n", displayPath)
		}
	case cmd.Diff:
		fmt.Print(format.Diff(original.text, formatted, displayPath))
	case cmd.Write:
		if err := replaceFormattedFile(logicalPath, original, formatted, os.Rename); err != nil {
			return fmt.Errorf("error writing %s: %w", displayPath, err)
		}
		if !boolValue(opts.quiet) {
			fmt.Printf("Formatted %s\n", displayPath)
		}
	default:
		fmt.Print(formatted)
	}
	return nil
}

type formatSource struct {
	info os.FileInfo
	text string
}

// Capture identity and bytes from the same open file.
func readFormatSource(path string) (formatSource, error) {
	f, err := os.Open(path)
	if err != nil {
		return formatSource{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return formatSource{}, err
	}
	if !info.Mode().IsRegular() {
		return formatSource{}, fmt.Errorf("cannot format non-regular file %s", path)
	}
	data, err := io.ReadAll(f)
	return formatSource{info: info, text: string(data)}, err
}

// replaceFormattedFile prepares the complete replacement beside the original.
// All fallible writes finish before rename, so a failed operation preserves the
// original bytes. Resolve links first to preserve an explicitly selected link.
func replaceFormattedFile(path string, original formatSource, content string, rename func(string, string) error) error {
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(target)
	if err != nil {
		return err
	}
	if !os.SameFile(info, original.info) {
		return fmt.Errorf("%s changed during formatting", path)
	}
	temporary, err := os.CreateTemp(filepath.Dir(target), ".cclint-fmt-*")
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name())
	defer temporary.Close()
	if _, err := temporary.WriteString(content); err != nil {
		return err
	}
	if err := temporary.Chmod(info.Mode()); err != nil {
		return err
	}
	if err := temporary.Sync(); err != nil {
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	current, err := readFormatSource(path)
	if err != nil {
		return err
	}
	if !os.SameFile(original.info, current.info) || current.text != original.text || current.info.Mode() != info.Mode() {
		return fmt.Errorf("%s changed during formatting", path)
	}
	return rename(temporary.Name(), target)
}

// printFmtSummary prints the formatting summary when multiple files were processed.
func printFmtSummary(opts executionOptions, cmd *fmtCommand, totalFiles, changedCount int) {
	if boolValue(opts.quiet) || totalFiles <= 1 {
		return
	}

	if changedCount == 0 {
		fmt.Printf("\nAll %d files already formatted\n", totalFiles)
		return
	}

	if cmd.Write {
		fmt.Printf("\nFormatted %d of %d files\n", changedCount, totalFiles)
	} else {
		fmt.Printf("\n%d of %d files need formatting\n", changedCount, totalFiles)
	}
}

package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
)

const (
	gitStdoutLimit = 16 << 20 // NUL-delimited change lists
	gitStderrLimit = 64 << 10 // diagnostics
)

var errGitOutputLimit = errors.New("git output exceeded byte limit")

type gitOutput struct {
	buf    bytes.Buffer
	limit  int
	cancel context.CancelFunc
	err    error
}

func (w *gitOutput) Write(p []byte) (int, error) {
	if len(p) > w.limit-w.buf.Len() {
		w.err = fmt.Errorf("%w (%d bytes)", errGitOutputLimit, w.limit)
		w.cancel()
		return 0, w.err
	}
	return w.buf.Write(p)
}

func runGitOutput(rootPath string, args ...string) (stdout, stderr []byte, ctxErr, err error) {
	ctx, cmd, cancel := gitCommand(rootPath, args...)
	defer cancel()

	outBuf := &gitOutput{limit: gitStdoutLimit, cancel: cancel}
	errBuf := &gitOutput{limit: gitStderrLimit, cancel: cancel}
	cmd.Stdout = outBuf
	cmd.Stderr = errBuf
	err = cmd.Run()
	// Run can report the killed process instead of the writer error. Never
	// parse partial paths or classify a truncated diagnostic as ErrNotGitRepo.
	if outBuf.err != nil {
		return nil, nil, ctx.Err(), fmt.Errorf("stdout: %w", outBuf.err)
	}
	if errBuf.err != nil {
		return nil, nil, ctx.Err(), fmt.Errorf("stderr: %w", errBuf.err)
	}
	return outBuf.buf.Bytes(), errBuf.buf.Bytes(), ctx.Err(), err
}

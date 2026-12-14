package output

import (
	"io"
	"os"

	"golang.org/x/term"
)

// CheckedWriter records the first failure across a sequence of output calls.
// After a failure no further writes reach the underlying writer.
type CheckedWriter struct {
	writer io.Writer
	err    error
}

// NewCheckedWriter defaults to the current stdout when w is nil.
func NewCheckedWriter(w io.Writer) *CheckedWriter {
	if w == nil {
		w = os.Stdout
	}
	return &CheckedWriter{writer: w}
}

func (w *CheckedWriter) Write(data []byte) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	n, err := w.writer.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	w.err = err
	return n, err
}

func (w *CheckedWriter) Err() error { return w.err }

func (w *CheckedWriter) isTTY() bool {
	file, ok := w.writer.(*os.File)
	return ok && term.IsTerminal(int(file.Fd()))
}

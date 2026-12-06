package discovery

import (
	"errors"
	"fmt"
	"io"
	"os"
)

// MaxComponentFileBytes caps individual component/config/reference reads so an
// oversized file cannot exhaust process memory.
const MaxComponentFileBytes int64 = 10 << 20 // 10 MiB

var (
	// ErrNonRegularFile indicates a path resolved to a directory, FIFO, socket, or device.
	ErrNonRegularFile = errors.New("not a regular component file")
	// ErrFileTooLarge indicates a file exceeded MaxComponentFileBytes.
	ErrFileTooLarge = errors.New("file exceeds maximum size limit")
)

// ReadRegularFileBounded stats path first so pre-existing FIFOs/devices never
// block on open, then verifies regularity on the open descriptor via f.Stat()
// and reads at most maxBytes bytes.
func ReadRegularFileBounded(path string, maxBytes int64) ([]byte, os.FileInfo, error) {
	preInfo, err := os.Stat(path)
	if err != nil {
		return nil, nil, err
	}
	if !preInfo.Mode().IsRegular() {
		return nil, preInfo, fmt.Errorf("%w: %s", ErrNonRegularFile, path)
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, info, fmt.Errorf("%w: %s", ErrNonRegularFile, path)
	}
	if maxBytes > 0 && info.Size() > maxBytes {
		return nil, info, fmt.Errorf("%w: %s (%d bytes > %d)", ErrFileTooLarge, path, info.Size(), maxBytes)
	}

	var reader io.Reader = f
	if maxBytes > 0 {
		reader = io.LimitReader(f, maxBytes+1)
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, info, err
	}
	if maxBytes > 0 && int64(len(data)) > maxBytes {
		return nil, info, fmt.Errorf("%w: %s (> %d bytes)", ErrFileTooLarge, path, maxBytes)
	}
	return data, info, nil
}

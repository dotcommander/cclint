package output

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func writeReport(path string, data []byte) error {
	return publishReport(path, bytes.NewReader(data))
}

func publishReport(path string, content io.Reader) error {
	// Stream to existing non-regular targets (e.g., /dev/stdout, /dev/null, FIFOs)
	// before Readlink, avoiding Linux procfs magic-symlink targets like pipe:[...].
	if info, err := os.Stat(path); err == nil && !info.Mode().IsRegular() {
		f, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		fInfo, statErr := f.Stat()
		if statErr != nil {
			_ = f.Close()
			return statErr
		}
		if !fInfo.Mode().IsRegular() {
			_, err = io.Copy(f, content)
			closeErr := f.Close()
			if err != nil {
				return err
			}
			return closeErr
		}
		_ = f.Close()
	}

	// Follow final symlinks even when the report target has yet to be created.
	for links := 0; ; links++ {
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			break
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink == 0 {
			break
		}
		if links >= 40 {
			return fmt.Errorf("too many symlinks resolving %s", path)
		}
		target, err := os.Readlink(path)
		if err != nil {
			return err
		}
		if !filepath.IsAbs(target) {
			dir, _ := filepath.Split(path)
			target = dir + target
		}
		path = target
	}

	mode := os.FileMode(0600)
	if _, err := os.Stat(path); err == nil {
		// Honor existing write permissions. Stat the open FD to avoid TOCTOU.
		f, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		fInfo, statErr := f.Stat()
		if statErr != nil {
			_ = f.Close()
			return statErr
		}
		if !fInfo.Mode().IsRegular() {
			_, err = io.Copy(f, content)
			closeErr := f.Close()
			if err != nil {
				return err
			}
			return closeErr
		}
		if err := f.Close(); err != nil {
			return err
		}
		mode = fInfo.Mode().Perm()
	} else if !os.IsNotExist(err) {
		return err
	}

	dir, _ := filepath.Split(path)
	if dir == "" {
		dir = "."
	}
	tmp, err := os.CreateTemp(dir, ".cclint-report-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = io.Copy(tmp, content)
	if err == nil {
		err = tmp.Chmod(mode)
	}
	if err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), path)
}

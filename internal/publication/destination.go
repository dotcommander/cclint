// Package publication binds output locations before checking for input aliases.
package publication

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/dotcommander/cclint/internal/discovery"
)

// Destination keeps the parent and any existing inode open until Close.
// A stream uses its verified descriptor directly, including procfs aliases.
type Destination struct {
	parent   *os.Root
	dirInfo  os.FileInfo
	name     string
	original *os.File
	info     os.FileInfo
	baseline bool
}

// Bind resolves report links once. Baselines never follow a final symlink.
func Bind(path string, baseline bool) (*Destination, error) {
	if !baseline {
		info, err := os.Stat(path)
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		if info != nil && !info.Mode().IsRegular() {
			f, err := os.OpenFile(path, os.O_WRONLY, 0)
			if err != nil {
				return nil, err
			}
			d := &Destination{original: f, info: info}
			if err := d.verifyOpen(); err != nil {
				_ = d.Close()
				return nil, err
			}
			return d, nil
		}
		path, err = discovery.ResolveDestination(path)
		if err != nil {
			return nil, err
		}
	}
	dir, name := split(path)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	d := &Destination{parent: root, name: name, baseline: baseline}
	if err := d.bindLeaf(); err != nil {
		_ = d.Close()
		return nil, fmt.Errorf("bind destination %s: %w", path, err)
	}
	return d, nil
}

func split(path string) (string, string) {
	dir, name := filepath.Split(path)
	if dir == "" {
		dir = "."
	}
	return dir, name
}

func (d *Destination) bindLeaf() error {
	var err error
	d.dirInfo, err = d.parent.Stat(".")
	if err != nil {
		return err
	}
	d.info, err = d.parent.Lstat(d.name)
	if os.IsNotExist(err) && d.name != "" {
		return nil
	}
	if err != nil {
		return err
	}
	if d.baseline && d.info.Mode()&os.ModeSymlink != 0 {
		return errors.New("refusing to write baseline through symlink")
	}
	if !d.info.Mode().IsRegular() {
		return errors.New("not a regular file")
	}
	// Check write permission without truncating. Baselines previously allowed
	// atomic replacement of read-only snapshots in writable directories.
	d.original, err = d.parent.OpenFile(d.name, os.O_WRONLY, 0)
	if err != nil && d.baseline && os.IsPermission(err) {
		d.original, err = d.parent.Open(d.name)
	}
	if err != nil {
		return err
	}
	return d.verifyOpen()
}

func (d *Destination) verifyOpen() error {
	actual, err := d.original.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(d.info, actual) || d.info.Mode() != actual.Mode() {
		return fmt.Errorf("destination changed during open: %s", d.original.Name())
	}
	return nil
}

func (d *Destination) Close() error {
	var err error
	if d.original != nil {
		err = d.original.Close()
	}
	if d.parent != nil {
		err = errors.Join(err, d.parent.Close())
	}
	return err
}

// SameFile compares an input observed while reading with the bound inode.
func (d *Destination) SameFile(info os.FileInfo) bool {
	return d.info != nil && info != nil && os.SameFile(d.info, info)
}

// Same also rejects case-only aliases of missing files under the same parent.
func (d *Destination) Same(other *Destination) bool {
	if d.info != nil && other.info != nil {
		return os.SameFile(d.info, other.info)
	}
	return d.parent != nil && other.parent != nil && strings.EqualFold(d.name, other.name) && os.SameFile(d.dirInfo, other.dirInfo)
}

// Matches compares a source path against the retained destination identity.
func (d *Destination) Matches(path string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	if d.info != nil && info != nil {
		return os.SameFile(d.info, info), nil
	}
	if d.parent == nil {
		return false, nil
	}
	resolved, err := discovery.ResolveDestination(path)
	if err != nil {
		return false, err
	}
	dir, name := split(resolved)
	if !strings.EqualFold(name, d.name) {
		return false, nil
	}
	parent, err := os.Stat(dir)
	if err != nil {
		return false, err
	}
	return os.SameFile(d.dirInfo, parent), nil
}

func (d *Destination) Publish(data []byte) error {
	return d.PublishFrom(bytes.NewReader(data))
}

// PublishFrom atomically replaces regular files relative to the retained
// directory. Revalidation detects changes up to the final rename, which is
// not a compare-and-swap against concurrent edits in a writable directory.
func (d *Destination) PublishFrom(content io.Reader) error {
	if d.parent == nil {
		_, err := io.Copy(d.original, content)
		return err
	}
	prefix := ".cclint-report-"
	if d.baseline {
		prefix = ".cclint-baseline-"
	}
	name := prefix + rand.Text()
	tmp, err := d.parent.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if err = d.replace(tmp, name, content); err != nil {
		_ = d.parent.Remove(name)
		return err
	}
	return nil
}

func (d *Destination) replace(tmp *os.File, name string, content io.Reader) error {
	mode := os.FileMode(0600)
	if d.info != nil {
		mode = d.info.Mode().Perm()
	}
	_, err := io.Copy(tmp, content)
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
	actual, err := d.parent.Lstat(d.name)
	switch {
	case err != nil && !os.IsNotExist(err):
		return err
	case d.info == nil && os.IsNotExist(err):
	case d.info != nil && actual != nil && os.SameFile(actual, d.info) && actual.Mode() == d.info.Mode():
	default:
		return fmt.Errorf("destination changed before publication: %s", d.name)
	}
	return d.parent.Rename(name, d.name)
}

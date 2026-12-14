package discovery

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ResolveDestination follows final links even when the target doesn't exist yet.
func ResolveDestination(path string) (string, error) {
	for links := 0; ; links++ {
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			return path, nil
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink == 0 {
			return path, nil
		}
		if links >= 40 {
			return "", fmt.Errorf("too many symlinks resolving %s", path)
		}
		target, err := os.Readlink(path)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(target) {
			dir, _ := filepath.Split(path)
			target = dir + target
		}
		path = target
	}
}

// SameDestination also handles a missing leaf reached via different parent aliases.
func SameDestination(a, b string) (bool, error) {
	left, err := ResolveDestination(a)
	if err != nil {
		return false, err
	}
	right, err := ResolveDestination(b)
	if err != nil {
		return false, err
	}
	li, le := os.Stat(left)
	ri, re := os.Stat(right)
	if le == nil && re == nil {
		return os.SameFile(li, ri), nil
	}
	if le != nil && !os.IsNotExist(le) {
		return false, le
	}
	if re != nil && !os.IsNotExist(re) {
		return false, re
	}
	// Reject case-only aliases conservatively for new files on case-folding volumes.
	ld, ln := filepath.Split(left)
	rd, rn := filepath.Split(right)
	if !strings.EqualFold(ln, rn) {
		return false, nil
	}
	if ld == "" {
		ld = "."
	}
	if rd == "" {
		rd = "."
	}
	lp, err := os.Stat(ld)
	if err != nil {
		return false, err
	}
	rp, err := os.Stat(rd)
	if err != nil {
		return false, err
	}
	return os.SameFile(lp, rp), nil
}

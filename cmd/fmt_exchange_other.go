//go:build !darwin && !linux

package cmd

import "errors"

func exchangeFormatFiles(_, _ string) error {
	return errors.New("atomic file exchange is unsupported on this platform")
}

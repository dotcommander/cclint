package baseline

import (
	"errors"

	"github.com/dotcommander/cclint/internal/publication"
)

func replaceBaseline(path string, data []byte) error {
	dest, err := publication.Bind(path, true)
	if err != nil {
		return err
	}
	return errors.Join(dest.Publish(data), dest.Close())
}

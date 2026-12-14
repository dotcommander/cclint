package output

import (
	"bytes"
	"errors"
	"io"

	"github.com/dotcommander/cclint/internal/publication"
)

func writeBoundReport(dest *publication.Destination, path string, data []byte) error {
	if dest != nil {
		return dest.Publish(data)
	}
	return writeReport(path, data)
}

func writeReport(path string, data []byte) error {
	return publishReport(path, bytes.NewReader(data))
}

func publishReport(path string, content io.Reader) error {
	dest, err := publication.Bind(path, false)
	if err != nil {
		return err
	}
	return errors.Join(dest.PublishFrom(content), dest.Close())
}

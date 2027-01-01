// Package disk writes files that are either whole or not there.
package disk

import (
	"errors"
	"os"
	"path/filepath"
)

// Replace writes a file in one step: after a power failure it holds the old
// text or the new one, never a part. Only the user of the Hub may read it.
func Replace(path string, text []byte) error {
	next, err := os.CreateTemp(filepath.Dir(path), ".new-*") // with the rights 600
	if err != nil {
		return err
	}
	_, err = next.Write(text)
	err = errors.Join(err, next.Sync(), next.Close())
	if err == nil {
		err = os.Rename(next.Name(), path)
	}
	if err != nil {
		_ = os.Remove(next.Name())
	}
	return err
}

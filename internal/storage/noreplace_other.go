//go:build !linux

package storage

import "errors"

func renameExclusive(string, string) error {
	return errors.ErrUnsupported
}

//go:build !unix

package storage

import (
	"context"
	"errors"
	"io"
)

// ZipDir needs openat with O_NOFOLLOW to keep symlinks out, so it only works
// on Unix.
func ZipDir(context.Context, io.Writer, string, string) error {
	return errors.ErrUnsupported
}

// CheckZipItems needs openat with O_NOFOLLOW too.
func CheckZipItems(string, []string) ([]string, error) {
	return nil, errors.ErrUnsupported
}

// ZipItems needs openat with O_NOFOLLOW too.
func ZipItems(context.Context, io.Writer, string, string, []string) error {
	return errors.ErrUnsupported
}

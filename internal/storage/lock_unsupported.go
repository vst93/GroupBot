//go:build !linux && !darwin && !freebsd

package storage

import (
	"errors"
	"os"
)

func acquireLock(string) (*os.File, error) {
	return nil, errors.New("data-directory locking is not supported on this platform")
}

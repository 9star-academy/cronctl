//go:build !unix

package store

import "errors"

var ErrJobLocked = errors.New("job is already running")

func (s *Store) TryLockJob(_ string) (func(), error) {
	return func() {}, nil
}

//go:build !linux && !darwin && !dragonfly && !freebsd && !netbsd && !openbsd

package per

import "fmt"

type processLock struct{}

func acquireProcessLock(path string) (*processLock, error) {
	return nil, fmt.Errorf("%w: kernel file locking is unsupported on this platform (%s)", ErrStorageLockUnsupported, path)
}
func (l *processLock) Close() error { return nil }

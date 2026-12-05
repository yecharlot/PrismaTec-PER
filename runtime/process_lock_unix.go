//go:build linux || darwin || dragonfly || freebsd || netbsd || openbsd

package per

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

type processLock struct { file *os.File }

// acquireProcessLock uses an advisory kernel lock. The kernel releases it when the
// process exits, including an unclean crash; the lock file itself is intentionally
// retained to avoid inode-replacement races between contenders.
func acquireProcessLock(path string) (*processLock, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil { return nil, fmt.Errorf("per: open process lock: %w", err) }
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, fmt.Errorf("%w: %s", ErrStorageLocked, path)
		}
		return nil, fmt.Errorf("per: acquire process lock: %w", err)
	}
	return &processLock{file:file}, nil
}

func (l *processLock) Close() error {
	if l == nil || l.file == nil { return nil }
	unlockErr := syscall.Flock(int(l.file.Fd()), syscall.LOCK_UN)
	closeErr := l.file.Close()
	l.file = nil
	return errors.Join(unlockErr, closeErr)
}

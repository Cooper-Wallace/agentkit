//go:build windows

package task

import (
	"errors"
	"os"
	"path/filepath"
	"time"
)

// ErrLockBusy is returned by TryLock when another process holds the lock.
var ErrLockBusy = errors.New("task lock is currently held by another process")

type fileLock struct {
	path string
	file *os.File
}

func acquireLock(lockPath string, nonBlocking bool) (*fileLock, error) {
	if err := os.MkdirAll(filepath.Dir(lockPath), 0755); err != nil {
		return nil, err
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0644)
		if err == nil {
			return &fileLock{path: lockPath, file: f}, nil
		}
		if !os.IsExist(err) {
			return nil, err
		}
		// Clean up stale lockfile older than 2 minutes.
		if info, statErr := os.Stat(lockPath); statErr == nil && time.Since(info.ModTime()) > 2*time.Minute {
			_ = os.Remove(lockPath)
			continue
		}
		if nonBlocking {
			return nil, ErrLockBusy
		}
		if time.Now().After(deadline) {
			return nil, ErrLockBusy
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func (l *fileLock) Release() {
	if l == nil {
		return
	}
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
	}
	if l.path != "" {
		_ = os.Remove(l.path)
		l.path = ""
	}
}

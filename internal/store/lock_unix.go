//go:build unix

package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"github.com/9star-academy/cronctl/internal/model"
)

var ErrJobLocked = errors.New("job is already running")

// TryLockJob acquires a non-blocking exclusive advisory lock for job name.
func (s *Store) TryLockJob(name string) (func(), error) {
	if err := model.ValidateName(name); err != nil {
		return nil, err
	}
	lockDir := filepath.Join(s.HistoryDir, ".locks")
	if err := os.MkdirAll(lockDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建锁目录失败: %w", err)
	}
	f, err := os.OpenFile(filepath.Join(lockDir, name+".lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, fmt.Errorf("任务 %q 正在运行中，已跳过并发执行: %w", name, ErrJobLocked)
		}
		return nil, err
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}

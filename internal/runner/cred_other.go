//go:build !linux

package runner

import (
	"fmt"
	"os/exec"
	"os/user"
)

func applyUserCredential(_ *exec.Cmd, username string) error {
	cur, err := user.Current()
	if err == nil && cur.Username == username {
		return nil
	}
	return fmt.Errorf("切换运行用户 %q 仅支持在 Linux 以 root 权限执行", username)
}

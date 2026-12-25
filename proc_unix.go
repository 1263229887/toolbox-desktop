//go:build !windows

package main

import (
	"os/exec"
	"syscall"
	"time"
)

// 新进程组：停止时才能把 pnpm 拉起的整棵进程树（vite / expect / ssh）一起收掉
func setNewProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func killTree(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	pgid := cmd.Process.Pid
	_ = syscall.Kill(-pgid, syscall.SIGTERM)
	// 不肯走的强杀
	time.AfterFunc(2*time.Second, func() { _ = syscall.Kill(-pgid, syscall.SIGKILL) })
}

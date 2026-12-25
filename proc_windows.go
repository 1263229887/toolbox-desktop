//go:build windows

package main

import (
	"os/exec"
	"strconv"
)

func setNewProcessGroup(cmd *exec.Cmd) {}

func killTree(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	// /T 连同子进程，/F 强制结束
	_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
}

package main

import (
	"errors"
	"fmt"
	"os/exec"
	"runtime"
)

// appVersion 需与 build/config.yml 里的 version 保持一致
const appVersion = "0.1.0"

var errUnknownChannel = func(channel string) error {
	return fmt.Errorf("未授权的通道：%s", channel)
}

func appInfo() map[string]any {
	return map[string]any{
		"name":      "工具箱",
		"version":   appVersion,
		"goVersion": runtime.Version(),
		"platform":  runtime.GOOS,
		"userData":  dataDir(),
	}
}

// pickFolder 对应 dialog:pickFolder：取消时返回 nil（前端按空值处理）。
func pickFolder(defaultPath string) (any, error) {
	dialog := appRef.Dialog.OpenFile().CanChooseDirectories(true).CanCreateDirectories(true)
	if defaultPath != "" {
		dialog = dialog.SetDirectory(defaultPath)
	}
	dir, err := dialog.PromptForSingleSelection()
	if err != nil || dir == "" {
		return nil, nil
	}
	return dir, nil
}

// openPath 用系统默认方式打开文件或目录（Electron shell.openPath 的等价物）。
// Windows 的 explorer 即使成功也可能回非零退出码，所以不按退出码判失败。
func openPath(target string) (any, error) {
	if target == "" {
		return nil, errors.New("缺少要打开的路径")
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", target)
	case "windows":
		cmd = exec.Command("explorer", target)
		_ = cmd.Run()
		return "", nil
	default:
		cmd = exec.Command("xdg-open", target)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		msg := string(out)
		if msg == "" {
			msg = err.Error()
		}
		return nil, errors.New(msg)
	}
	return "", nil
}

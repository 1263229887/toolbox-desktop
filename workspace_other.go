//go:build !darwin || !cgo

package main

import (
	"errors"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func workspaceApps() ([]map[string]string, error) {
	dialog := appRef.Dialog.OpenFile().CanChooseFiles(true)
	if runtime.GOOS == "windows" {
		dialog.AddFilter("应用程序", "*.exe")
	}
	paths, err := dialog.PromptForMultipleSelection()
	var apps []map[string]string
	for _, path := range paths {
		apps = append(apps, map[string]string{"name": filepath.Base(path), "path": path})
	}
	return apps, err
}

// runningApps 返回当前运行的应用快照，供 workspace:running 判定哪些启动项在跑：
//   - Windows：tasklist 只给进程名（不区分大小写，自带 .exe 后缀），Path 留空由 Name 兜底匹配；
//   - Linux：ps 取进程的可执行路径，与启动项的 target 路径比对。
//
// 拿不到结果时返回空列表（界面按「全部未运行」展示，不报错打扰用户）。
func runningApps() []runningApp {
	if runtime.GOOS == "windows" {
		out, err := exec.Command("tasklist", "/FO", "CSV", "/NH").Output()
		if err != nil {
			return nil
		}
		var list []runningApp
		seen := map[string]bool{}
		for _, line := range strings.Split(string(out), "\n") {
			// 输出形如 "chrome.exe","1234","Console","1","185,000 K"
			line = strings.TrimSpace(line)
			if line == "" || !strings.HasPrefix(line, `"`) {
				continue
			}
			name := strings.Trim(strings.SplitN(line[1:], `"`, 2)[0], " \r")
			if name == "" || seen[strings.ToLower(name)] {
				continue
			}
			seen[strings.ToLower(name)] = true
			list = append(list, runningApp{Name: name})
		}
		return list
	}
	out, err := exec.Command("ps", "-axo", "comm=").Output()
	if err != nil {
		return nil
	}
	var list []runningApp
	seen := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		p := strings.TrimSpace(line)
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		list = append(list, runningApp{Path: p, Name: filepath.Base(p)})
	}
	return list
}

// appBundleID 在非 macOS 平台没有 Bundle ID 概念，返回空串（匹配只走路径/进程名）。
func appBundleID(string) string { return "" }

func workspaceApp(path string, closing bool) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errors.New("请选择应用程序")
	}
	if !closing {
		_, err := openPath(path)
		return "已打开", err
	}
	if runtime.GOOS != "windows" || !strings.EqualFold(filepath.Ext(path), ".exe") {
		return "", errors.New("此平台暂不支持退出应用")
	}
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", `Get-Process | Where-Object { $_.Path -eq $env:TOOLBOX_APP_PATH } | ForEach-Object { if (!$_.CloseMainWindow()) {exit 1} }`)
	cmd.Env = append(cmd.Environ(), "TOOLBOX_APP_PATH="+path)
	return "已请求关闭窗口", cmd.Run()
}

func workspaceBookmark(_, address string, closing bool) (string, error) {
	if closing {
		return "", errors.New("关闭关联标签页需要 macOS 和 Chrome")
	}
	_, err := openPath(address)
	return "已打开", err
}

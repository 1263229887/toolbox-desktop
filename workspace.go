package main

import (
	"errors"
	"net/url"
	"path/filepath"
	"strings"
)

// runningApp 是一条「正在运行的应用」记录：macOS / Linux 给出 bundle 或可执行体的路径，
// Windows 的 tasklist 拿不到完整路径，只能把进程名放进 Name 兜底匹配。
type runningApp struct {
	Path     string `json:"path"`
	Name     string `json:"name"`
	BundleID string `json:"bundleId"`
}

func workspaceAction(args map[string]any) (string, error) {
	target := asString(args["target"])
	closing := args["close"] == true
	switch args["kind"] {
	case "app":
		return workspaceApp(target, closing)
	case "bookmark":
		u, err := url.Parse(target)
		key := asString(args["id"])
		if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || strings.TrimSpace(key) == "" {
			return "", errors.New("请输入有效的 HTTP 或 HTTPS 地址")
		}
		return workspaceBookmark(key, target, closing)
	}
	return "", errors.New("未知的启动项")
}

// workspaceRunning 从启动项里挑出正在运行的应用：前端带着当前应用 target 轮询，
// 只回传在跑的 target 原串（保持入参与去重），前端按它高亮条目。
func workspaceRunning(args map[string]any) ([]string, error) {
	targets := make([]string, 0, len(asSlice(args["targets"])))
	for _, raw := range asSlice(args["targets"]) {
		if target := strings.TrimSpace(asString(raw)); target != "" && !strings.ContainsRune(target, 0) {
			targets = append(targets, target)
		}
	}
	if len(targets) == 0 {
		return []string{}, nil
	}
	return matchRunningTargets(targets, runningApps(), appBundleID), nil
}

// matchRunningTargets 判定每个启动项是否在运行：
//   - 路径优先（忽略大小写与多余斜杠/尾部斜杠）：macOS / Linux 的应用路径、Windows 的 .exe 全路径；
//   - 进程名兜底（仅 Windows）：tasklist 只有进程名，按可执行文件名比较；
//   - Bundle ID 兜底（仅 macOS）：同一应用从别名或另一份副本启动时路径对不上，但 Bundle ID 相同。
func matchRunningTargets(targets []string, running []runningApp, bundleIDOf func(string) string) []string {
	byPath := make(map[string]bool, len(running))
	byBundle := make(map[string]bool, len(running))
	byName := make(map[string]bool, len(running))
	for _, app := range running {
		if p := strings.TrimSpace(app.Path); p != "" {
			byPath[normalizeAppPath(p)] = true
		}
		if app.BundleID != "" {
			byBundle[strings.ToLower(app.BundleID)] = true
		}
		if app.Name != "" {
			byName[strings.ToLower(app.Name)] = true
		}
	}
	out := make([]string, 0, len(targets))
	seen := make(map[string]bool, len(targets))
	for _, target := range targets {
		key := strings.TrimSpace(target)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		switch {
		case byPath[normalizeAppPath(key)]:
			out = append(out, key)
		case len(byName) > 0 && byName[strings.ToLower(appBaseName(key))]:
			out = append(out, key)
		case len(byBundle) > 0 && bundleIDOf != nil:
			if id := strings.ToLower(bundleIDOf(key)); id != "" && byBundle[id] {
				out = append(out, key)
			}
		}
	}
	return out
}

func normalizeAppPath(path string) string {
	return strings.ToLower(filepath.Clean(path))
}

// appBaseName 取可执行名或 bundle 名：filepath.Base 在类 Unix 上不认 Windows 的反斜杠，
// 前端可能传来 C:\...\foo.exe 这种 Windows 路径，先把反斜杠归一成斜杠再取基名。
func appBaseName(path string) string {
	return filepath.Base(strings.ReplaceAll(path, `\`, "/"))
}

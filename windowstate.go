package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// 主窗口位置/尺寸记忆：存 dataDir/window.json，下次启动恢复。
// 只在窗口移动/缩放时落盘（Wails 的 WindowDidMove/DidResize 已是去抖后的事件），
// 最小化/全屏不记，免得重启后被恢复成怪异状态。
type windowState struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

func windowStateFile() string { return filepath.Join(dataDir(), "window.json") }

func loadWindowState() *windowState {
	raw, err := os.ReadFile(windowStateFile())
	if err != nil {
		return nil
	}
	var s windowState
	if json.Unmarshal(raw, &s) != nil || s.Width <= 0 || s.Height <= 0 {
		return nil
	}
	return &s
}

func saveWindowState(s windowState) {
	if s.Width <= 0 || s.Height <= 0 {
		return
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return
	}
	_ = os.MkdirAll(dataDir(), 0o755)
	_ = os.WriteFile(windowStateFile(), raw, 0o644)
}

package main

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
)

const (
	releasePage = "https://github.com/1263229887/toolbox-desktop/releases"
	latestAPI   = "https://api.github.com/repos/1263229887/toolbox-desktop/releases/latest"
)

/**
 * 更新只做「查 + 打开发布页」两件事。应用内下载并替换二进制依赖 Wails 更新器专用的发布清单，
 * 而现有 GitHub Release 是 electron-builder 的产物，格式对不上；等用 Wails 重新发包后再接。
 * 查不到不抛错，状态走 update:status 事件回到左下角提示条（与 Electron 版一致）。
 */
func updateAction(channel string) (any, error) {
	switch channel {
	case "update:download", "update:install", "update:releasePage":
		if err := appRef.Browser.OpenURL(releasePage); err != nil {
			return nil, err
		}
		return true, nil
	}

	emit("update:status", map[string]any{"state": "checking"})
	res, err := request(context.Background(), latestAPI, reqOptions{
		headers: map[string]string{"Accept": "application/vnd.github+json"},
		timeout: 15 * time.Second,
	})
	if err == nil && !res.OK() {
		err = errors.New("HTTP " + strconv.Itoa(res.Status))
	}
	if err != nil {
		emit("update:status", map[string]any{"state": "error", "message": errText(err)})
		return map[string]any{"started": true}, nil
	}
	var release any
	_ = res.JSON(&release)
	version := strings.TrimPrefix(strAt(release, "tag_name"), "v")
	if version != "" && isNewer(version, appVersion) {
		emit("update:status", map[string]any{"state": "available", "version": version, "note": "", "message": "发现新版本 " + version})
	} else {
		emit("update:status", map[string]any{"state": "up-to-date", "version": version, "message": "已是最新版本"})
	}
	return map[string]any{"started": true}, nil
}

// isNewer 按点分数字段比较版本号（0.2.0 > 0.1.9；预发布后缀不参与比较）
func isNewer(a, b string) bool {
	as := strings.Split(strings.SplitN(a, "-", 2)[0], ".")
	bs := strings.Split(strings.SplitN(b, "-", 2)[0], ".")
	for i := 0; i < len(as) || i < len(bs); i++ {
		var x, y int
		if i < len(as) {
			x, _ = strconv.Atoi(as[i])
		}
		if i < len(bs) {
			y, _ = strconv.Atoi(bs[i])
		}
		if x != y {
			return x > y
		}
	}
	return false
}

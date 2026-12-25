package main

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"sync"
)

// 与 Electron 版的 DEFAULTS 逐字段对齐，迁移后已有配置无需重填。
// 护眼提醒四个数值的默认值定义在 eyecare.go，这里只引用。
var settingDefaults = map[string]any{
	"downloadDir": filepath.Join(homeDir(), "Downloads", "工具箱"),
	// seo 只覆盖图文；auto 会按 seo → demoApi → nologo 依次尝试
	"parseStrategy":   "auto",
	"demoApiHost":     demoHostDefault,
	"nologoEndpoint":  "https://nologo.code24.top/api/open/parse",
	"autoCheckUpdate": true,
	// 护眼提醒：远眺每 20 分钟休 20 秒、起身每 60 分钟休 5 分钟，默认开启；
	// eyeCareFocusApp 留空 = 休息结束后自动把焦点还给休息前的应用
	"eyeCareEnabled":  true,
	"eyeCareInterval": defaultEyeIntervalMin,
	"eyeCareRest":     defaultEyeRestSec,
	"standUpInterval": defaultStandIntervalMin,
	"standUpRest":     defaultStandRestMin,
	"eyeCareFocusApp": "",
	// AI 生图：地址默认工坊、模型默认 flare；密钥走 secrets.json（见下），不进普通设置文件
	"imagegenBaseUrl": imagegenDefaultBase,
	"imagegenModel":   "gpt-image-2.6-flare",
	// 外观偏好只走前端 localStorage（首帧脚本要在 React 挂载前读到），
	// 这里登记默认值仅为让 settings:get 的结构稳定，前端不读这两个键
	"theme":            "auto",
	"sidebarCollapsed": false,
}

// 按次计费的凭证不写进代码：仓库是公开的，源码和安装包里的任何常量都等于公开。
var secretDefaults = map[string]any{
	"nologoToken": "",
	// AI 生图密钥：与 nologoToken 同口径，只落本机 secrets.json（0600），不进仓库与安装包
	"imagegenApiKey": "",
	// 测试环境 deploy:test 里 su root 用的密码；不存的话每次发版要在启动器里手输
	"deployRootPass": "",
}

func homeDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return home
}

// dataDir 是本应用的数据目录。macOS 上与 Electron 开发态的目录同名同位置，
// 所以老数据不用搬就在原地；只有 Windows 打包版（目录名是「工具箱」）需要迁移。
func dataDir() string {
	base, err := os.UserConfigDir()
	if err != nil {
		base = homeDir()
	}
	return filepath.Join(base, "toolbox-desktop")
}

var (
	settingsMu    sync.Mutex
	settingsCache map[string]any
)

func settingsFile() string { return filepath.Join(dataDir(), "settings.json") }
func secretsFile() string  { return filepath.Join(dataDir(), "secrets.json") }
func defaultSettings() map[string]any {
	out := make(map[string]any, len(settingDefaults))
	for k, v := range settingDefaults {
		out[k] = v
	}
	return out
}

func readJSONMap(path string) (map[string]any, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]any{}, nil
		}
		return nil, err
	}
	out := map[string]any{}
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return map[string]any{}, nil
	}
	return out, nil
}

func writeJSONFile(path string, v any, mode os.FileMode) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, raw, mode); err != nil {
		return err
	}
	// Windows 不支持 POSIX 文件权限，失败可忽略
	_ = os.Chmod(path, mode)
	return nil
}

// readSettings 对应 settings.js 的 read：默认值 + 磁盘配置，首次读后缓存。
func readSettings() (map[string]any, error) {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	if settingsCache != nil {
		return settingsCache, nil
	}
	onDisk, err := readJSONMap(settingsFile())
	if err != nil {
		return nil, err
	}
	cfg := defaultSettings()
	for k, v := range onDisk {
		cfg[k] = v
	}
	// 本机凭证文件只在存在时生效，且优先级低于用户在设置页里显式填的值
	if !truthy(cfg["nologoToken"]) || !truthy(cfg["imagegenApiKey"]) {
		if secrets, _ := readJSONMap(secretsFile()); secrets != nil {
			if !truthy(cfg["nologoToken"]) && truthy(secrets["nologoToken"]) {
				cfg["nologoToken"] = secrets["nologoToken"]
			}
			if !truthy(cfg["imagegenApiKey"]) && truthy(secrets["imagegenApiKey"]) {
				cfg["imagegenApiKey"] = secrets["imagegenApiKey"]
			}
		}
	}
	settingsCache = cfg
	return cfg, nil
}

func settingStr(cfg map[string]any, key string) string {
	return asString(cfg[key])
}

// writeSettings 对应 settings.js 的 write：浅合并后落盘并更新缓存。
func writeSettings(patch map[string]any) (map[string]any, error) {
	cur, err := readSettings()
	if err != nil {
		return nil, err
	}
	settingsMu.Lock()
	defer settingsMu.Unlock()
	next := defaultSettings()
	for k, v := range cur {
		next[k] = v
	}
	for k, v := range patch {
		next[k] = v
	}
	if err := writeJSONFile(settingsFile(), next, 0o644); err != nil {
		return nil, err
	}
	settingsCache = next
	return next, nil
}

func resetSettings() (map[string]any, error) {
	settingsMu.Lock()
	settingsCache = nil
	settingsMu.Unlock()
	return writeSettings(defaultSettings())
}

// readSecrets / writeSecrets：与设置分开存放的本机凭证，权限 0600。
func readSecrets() (map[string]any, error) {
	secrets, err := readJSONMap(secretsFile())
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for k, v := range secretDefaults {
		out[k] = v
	}
	for k, v := range secrets {
		out[k] = v
	}
	return out, nil
}

func writeSecrets(patch map[string]any) (map[string]any, error) {
	cur, err := readSecrets()
	if err != nil {
		return nil, err
	}
	next := map[string]any{}
	for k, v := range cur {
		next[k] = v
	}
	for k, v := range patch {
		next[k] = v
	}
	if err := writeJSONFile(secretsFile(), next, 0o600); err != nil {
		return nil, err
	}
	return next, nil
}

// migrateLegacyData 把 Electron 打包版数据目录里的配置搬到当前数据目录。
// Electron 打包版按 productName 把数据放在「工具箱」目录；只搬 settings.json / secrets.json，
// 且目标已存在时不覆盖。搬完老目录里的浏览器缓存等不属于本应用，原样留着。
func migrateLegacyData() {
	legacy := filepath.Join(filepath.Dir(dataDir()), "工具箱")
	if legacy == dataDir() {
		return
	}
	for _, name := range []string{"settings.json", "secrets.json"} {
		src := filepath.Join(legacy, name)
		dst := filepath.Join(dataDir(), name)
		if _, err := os.Stat(src); err != nil {
			continue
		}
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		if err := os.MkdirAll(dataDir(), 0o755); err != nil {
			log.Printf("[migrate] 建目录失败: %v", err)
			return
		}
		if err := os.Rename(src, dst); err != nil {
			log.Printf("[migrate] 迁移 %s 失败: %v", name, err)
			continue
		}
		log.Printf("[migrate] 已迁移 %s（%s → %s）", name, legacy, dataDir())
	}
}

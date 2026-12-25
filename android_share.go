package main

import (
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/skip2/go-qrcode"
)

/**
 * 手机版（安卓 APK）分发：电脑和手机在同一局域网时，桌面端起一个临时 HTTP 服务，
 * 手机浏览器扫码打开落地页即可下载安装包；不依赖公网、不暴露本机目录。
 *
 * 安装包查找顺序：
 *   1. 数据目录 /android 下最新的 toolbox-android-*.apk（用户「导入安装包」或手动放进去的）
 *   2. 开发/本机仓库的 android/dist/toolbox-android-*.apk（构建产物默认落点）
 * 服务只在弹层打开期间存在；每次开启随机生成 URL 前缀，停止即关闭，旧链接立刻失效。
 */

type androidApk struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	Version string `json:"version"`
	Time    int64  `json:"time"`
	Source  string `json:"source"` // data | repo
	path    string
}

type androidShareSession struct {
	mu     sync.Mutex
	server *http.Server
	apk    androidApk
	prefix string
	ip     string
	link   string
	qr     string
}

var androidShare struct {
	sync.Mutex
	current *androidShareSession
}

// androidVersionOf 从 toolbox-android-0.2.1.apk 这类文件名里取版本号，取不到返回空串。
func androidVersionOf(name string) string {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	if !strings.HasPrefix(base, "toolbox-android-") {
		return ""
	}
	return strings.TrimPrefix(base, "toolbox-android-")
}

// androidApkDirs 返回按优先级排列的安装包目录：数据目录优先，其次仓库构建产物目录。
func androidApkDirs() []struct {
	dir    string
	source string
} {
	out := []struct {
		dir    string
		source string
	}{{filepath.Join(dataDir(), "android"), "data"}}
	if repo := repoAndroidDistDir(); repo != "" {
		out = append(out, struct {
			dir    string
			source string
		}{repo, "repo"})
	}
	return out
}

// repoAndroidDistDir 开发/本机运行时的仓库构建产物目录（源码目录存在时才算，打包后找不到）。
func repoAndroidDistDir() string {
	candidates := []string{}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(wd, "android", "dist"))
	}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "android", "dist"))
	}
	for _, dir := range candidates {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
	}
	return ""
}

// findLatestAndroidApk 找最新的 toolbox-android-*.apk（或目录下最新的 .apk）；没有返回 nil。
func findLatestAndroidApk() *androidApk {
	var best *androidApk
	for _, entry := range androidApkDirs() {
		entries, err := os.ReadDir(entry.dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".apk") {
				continue
			}
			info, err := e.Info()
			if err != nil || info.Size() <= 0 {
				continue
			}
			cand := &androidApk{
				Name:    e.Name(),
				Size:    info.Size(),
				Version: androidVersionOf(e.Name()),
				Time:    info.ModTime().UnixMilli(),
				Source:  entry.source,
				path:    filepath.Join(entry.dir, e.Name()),
			}
			if best == nil || cand.Time > best.Time || (cand.Time == best.Time && cand.Source == "data") {
				best = cand
			}
		}
	}
	return best
}

// importAndroidApk 把用户选的 APK 复制进数据目录 /android（保留原文件名），返回新记录。
func importAndroidApk(src string) (*androidApk, error) {
	info, err := os.Stat(src)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || !strings.HasSuffix(strings.ToLower(src), ".apk") {
		return nil, errors.New("请选择 .apk 安装包")
	}
	name := filepath.Base(src)
	if !strings.HasPrefix(strings.ToLower(name), "toolbox-android-") {
		// 统一命名，落地页与版本号解析都依赖这个前缀；没有版本号就用当前时间补一个
		ver := strings.TrimSuffix(name, filepath.Ext(name))
		ver = strings.NewReplacer(" ", "-", "_", "-").Replace(ver)
		name = "toolbox-android-" + ver + ".apk"
	}
	dir := filepath.Join(dataDir(), "android")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	dst := filepath.Join(dir, name)
	if sameFile(src, dst) {
		return &androidApk{Name: name, Size: info.Size(), Version: androidVersionOf(name), Time: info.ModTime().UnixMilli(), Source: "data", path: dst}, nil
	}
	in, err := os.Open(src)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		os.Remove(tmp)
		return nil, errors.New("复制安装包失败")
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return nil, err
	}
	now := time.Now()
	return &androidApk{Name: name, Size: info.Size(), Version: androidVersionOf(name), Time: now.UnixMilli(), Source: "data", path: dst}, nil
}

func sameFile(a, b string) bool {
	sa, err1 := os.Stat(a)
	sb, err2 := os.Stat(b)
	if err1 != nil || err2 != nil {
		return false
	}
	return os.SameFile(sa, sb)
}

// androidLandingHTML 是手机扫码后看到的下载页：单文件内联样式，不依赖外网资源。
const androidLandingHTML = `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover">
<title>工具箱 Android 安装包</title>
<style>
*{box-sizing:border-box}body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;padding:24px 16px;background:#f2f2f7;color:#172033;font:16px/1.6 system-ui,-apple-system,"PingFang SC","Microsoft YaHei",sans-serif}
.card{width:100%;max-width:420px;background:#fff;border-radius:18px;padding:24px 20px;box-shadow:0 8px 30px rgba(23,32,51,.08)}
h1{margin:0 0 6px;font-size:20px;line-height:1.3}.ver{margin:0 0 18px;color:#606f87;font-size:13px}
.btn{display:block;width:100%;padding:14px 16px;border-radius:12px;background:#3c5ee8;color:#fff;text-align:center;font-size:17px;font-weight:600;text-decoration:none}
.btn:active{background:#304dca}.meta{margin:14px 0 0;color:#606f87;font-size:12px;text-align:center}
.tip{margin:16px 0 0;padding:12px;border-radius:12px;background:#f2f2f7;color:#526078;font-size:13px;line-height:1.65}
.tip b{color:#172033}
</style></head><body><main class="card">
<h1>工具箱 Android</h1>
<p class="ver">{{VERSION_LINE}}</p>
<a class="btn" href="{{APK_HREF}}" download>下载安装包</a>
<p class="meta">{{SIZE}} · 下载后点开安装</p>
<div class="tip"><b>安装提示</b><br>首次安装需在系统设置里允许浏览器「安装未知应用」；如果之前装过旧版，直接覆盖安装即可。</div>
</main></body></html>`

func androidLandingPage(apk androidApk, apkHref string) string {
	ver := "版本未知"
	if apk.Version != "" {
		ver = "版本 " + apk.Version
	}
	page := strings.ReplaceAll(androidLandingHTML, "{{VERSION_LINE}}", ver+" · "+apk.Name)
	page = strings.ReplaceAll(page, "{{APK_HREF}}", apkHref)
	page = strings.ReplaceAll(page, "{{SIZE}}", androidHumanSize(apk.Size))
	return page
}

func androidHumanSize(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/1048576)
}

func (s *androidShareSession) routes() http.Handler {
	prefix := s.prefix
	mux := http.NewServeMux()
	serveLanding := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'")
		w.Write([]byte(androidLandingPage(s.apk, prefix+"apk")))
	}
	mux.HandleFunc("GET "+prefix+"{$}", serveLanding)
	mux.HandleFunc("GET "+prefix+"index.html", serveLanding)
	mux.HandleFunc("GET "+prefix+"apk", func(w http.ResponseWriter, r *http.Request) {
		f, err := os.Open(s.apk.path)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		stat, err := f.Stat()
		if err != nil || !stat.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.android.package-archive")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": s.apk.Name}))
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, s.apk.Name, stat.ModTime(), f)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, prefix) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Referrer-Policy", "no-referrer")
		mux.ServeHTTP(w, r)
	})
}

// stopAndroidShare 关掉当前的手机版分享服务（窗口关闭/换 IP/换安装包时调用）。
func stopAndroidShare() {
	androidShare.Lock()
	defer androidShare.Unlock()
	if androidShare.current != nil {
		androidShare.current.server.Close()
		androidShare.current = nil
	}
}

// androidShareAction 对应 android:open / android:pick / android:stop。
func androidShareAction(action string, args map[string]any) (any, error) {
	switch action {
	case "stop":
		stopAndroidShare()
		return map[string]any{"stopped": true}, nil
	case "pick":
		if appRef == nil {
			return nil, errors.New("当前环境不支持选择文件")
		}
		paths, err := appRef.Dialog.OpenFile().CanChooseFiles(true).AddFilter("Android 安装包", "*.apk").PromptForMultipleSelection()
		if err != nil {
			return nil, err
		}
		if len(paths) == 0 {
			return map[string]any{"picked": false}, nil
		}
		apk, err := importAndroidApk(paths[0])
		if err != nil {
			return nil, err
		}
		// 导入后若分享服务正开着，换成新包并重启（保持用户选的 IP）
		androidShare.Lock()
		var prevIP string
		if androidShare.current != nil {
			prevIP = androidShare.current.ip
			androidShare.current.server.Close()
			androidShare.current = nil
		}
		androidShare.Unlock()
		if prevIP != "" {
			if _, err := startAndroidShare(prevIP); err == nil {
				return androidShareSnapshot(), nil
			}
		}
		return map[string]any{"picked": true, "apk": apk}, nil
	case "open":
		return startAndroidShare(asString(args["ip"]))
	}
	return nil, errUnknownChannel("android:" + action)
}

func androidShareSnapshot() map[string]any {
	androidShare.Lock()
	defer androidShare.Unlock()
	s := androidShare.current
	if s == nil {
		return map[string]any{"active": false}
	}
	return map[string]any{
		"active": true,
		"link":   s.link,
		"qr":     s.qr,
		"ip":     s.ip,
		"apk":    s.apk,
	}
}

// startAndroidShare 在指定局域网 IP 上起临时服务并返回二维码；已有会话先关掉。
func startAndroidShare(ip string) (any, error) {
	valid := false
	for _, addr := range lanAddresses() {
		if addr == ip {
			valid = true
		}
	}
	if !valid {
		return nil, errors.New("未找到局域网地址，请连接 Wi-Fi 或有线网络后刷新")
	}
	apk := findLatestAndroidApk()
	if apk == nil {
		return nil, errors.New("还没找到安卓安装包：点「导入安装包」选一个 .apk，或把安装包放到数据目录的 android/ 下")
	}
	listener, err := net.Listen("tcp4", ip+":0")
	if err != nil {
		return nil, err
	}
	prefix := "/" + rand.Text() + "/"
	host := listener.Addr().String()
	link := "http://" + host + prefix
	png, err := qrcode.Encode(link, qrcode.Medium, 300)
	if err != nil {
		listener.Close()
		return nil, err
	}
	s := &androidShareSession{
		apk:    *apk,
		prefix: prefix,
		ip:     ip,
		link:   link,
		qr:     "data:image/png;base64," + base64.StdEncoding.EncodeToString(png),
	}
	s.server = &http.Server{Handler: s.routes(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second}
	androidShare.Lock()
	if androidShare.current != nil {
		androidShare.current.server.Close()
	}
	androidShare.current = s
	androidShare.Unlock()
	go s.server.Serve(listener)
	return androidShareSnapshot(), nil
}

// androidShareState 给前端初始化用：当前是否有服务在跑、有哪些局域网 IP、找到哪个安装包。
func androidShareState() map[string]any {
	snap := androidShareSnapshot()
	out := map[string]any{
		"addresses": lanAddresses(),
		"apk":       findLatestAndroidApk(),
	}
	for k, v := range snap {
		out[k] = v
	}
	return out
}

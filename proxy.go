package main

import (
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// 抖音 CDN 认 Referer：页面直连 CDN 会带上自己的来源而被判 403；Electron 里靠
// session.webRequest.onBeforeSendHeaders 全局改写，系统 WebView 没有这个钩子。
// 解法：Go 侧把解析结果里的直链改写成 /proxy?u=…，由内置代理补上 Referer 再取回。
const douyinReferer = "https://www.douyin.com/"

// mediaHostSuffixes 与 Electron 版 MEDIA_HOSTS 的五个域一一对应，另外加上小红书与 X 的 CDN。
var mediaHostSuffixes = []string{"douyinpic.com", "zjcdn.com", "douyinvod.com", "byteimg.com", "ixigua.com", "xhscdn.com", "twimg.com"}

func isMediaHost(host string) bool {
	host = strings.ToLower(host)
	for _, suffix := range mediaHostSuffixes {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			return true
		}
	}
	return false
}

func proxifyURL(u string) string {
	parsed, err := url.Parse(u)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || !isMediaHost(parsed.Hostname()) {
		return u
	}
	return "/proxy?u=" + url.QueryEscape(u)
}

// realURL 是 proxifyURL 的逆操作：前端把改写过的地址传回来下载时还原成真实直链
func realURL(u string) string {
	if strings.HasPrefix(u, "/proxy?u=") {
		if raw, err := url.QueryUnescape(strings.TrimPrefix(u, "/proxy?u=")); err == nil {
			return raw
		}
	}
	return u
}

// proxifyMedia 递归改写结果树里名为 url / cover 的字符串字段；其余字段（如作品页 webUrl）不动
func proxifyMedia(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			if k == "url" || k == "cover" {
				if s, ok := val.(string); ok {
					x[k] = proxifyURL(s)
					continue
				}
			}
			x[k] = proxifyMedia(val)
		}
		return x
	case []any:
		for i, val := range x {
			x[i] = proxifyMedia(val)
		}
		return x
	}
	return v
}

// newProxyHandler 包住静态资源服务：/proxy 走代理，/imggen 发本地落盘图，
// /transfer 发快传会话里的文件（文字/图片/视频预览与下载），其余交给嵌入的前端资源
func newProxyHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/imggen" {
			serveImagegenFile(w, r)
			return
		}
		if r.URL.Path == "/transfer" {
			serveTransferFile(w, r)
			return
		}
		if r.URL.Path != "/proxy" {
			next.ServeHTTP(w, r)
			return
		}
		target, err := url.Parse(realURL(r.URL.Query().Get("u")))
		if err != nil || (target.Scheme != "http" && target.Scheme != "https") || !isMediaHost(target.Hostname()) {
			// 只代理白名单里的媒体域，否则就是一个任人使用的开放代理
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target.String(), nil)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		for k, v := range headersForMedia(target.String()) {
			req.Header.Set(k, v)
		}
		// 走内置代理的视频靠 Range 拖动进度条。macOS 上的 X 预览由原生播放器直连 CDN。
		if rg := r.Header.Get("Range"); rg != "" {
			req.Header.Set("Range", rg)
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			log.Printf("[proxy] 上游失败 %s: %v", target.Host, err)
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		for k, vs := range resp.Header {
			switch strings.ToLower(k) {
			// Cookie 与逐跳头不属于代理后的响应；长度/区间头要原样给，视频拖动进度条靠它们
			case "Set-Cookie", "Connection", "Keep-Alive", "Transfer-Encoding", "Upgrade", "Te", "Trailer", "Proxy-Connection":
				continue
			}
			for _, v := range vs {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	})
}

// serveImagegenFile 发数据目录 / imagegen 下的落盘图（含 thumbs 子目录）。
// 路径只取 basename 拼接，杜绝 .. 越界；仅限图片扩展名。
func serveImagegenFile(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("f")
	if name == "" {
		http.Error(w, "缺少文件名", http.StatusBadRequest)
		return
	}
	clean := filepath.Clean("/" + name)
	rel := strings.TrimPrefix(clean, "/")
	ext := strings.ToLower(filepath.Ext(rel))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".svg":
	default:
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	full := filepath.Join(imagegenDir(), rel)
	raw, err := os.ReadFile(full)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	ct := mime.TypeByExtension(ext)
	if ct == "" {
		ct = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(raw)
}

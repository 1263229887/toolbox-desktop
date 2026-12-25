package main

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

/**
 * 抖音解析。三条链路按顺序尝试，每条都可能是唯一能用的那条，所以失败信息要原样带出去：
 *
 *  1. seo     —— Googlebot UA 直连 www.douyin.com。抖音为 SEO 做服务端渲染，图文的 CDN 原图
 *                本身就不带水印（水印是 App 保存时才叠加的），所以拿到直链就等于拿到干净图。
 *                只覆盖图文；不需要 cookie、不需要 a_bogus / X-Bogus。
 *  2. demoApi —— 自建/公共的 Douyin_TikTok_Download_API 实例。视频必须走这类接口，
 *                因为视频页的 SEO 渲染里没有 mp4 直链（实测 0 命中）。
 *  3. nologo  —— 付费兜底，按次计费，只在用户自己填了 token 时启用。
 */

const (
	demoHostDefault = "https://demo.douyin.wtf"
	albumMark       = "tplv-dy-aweme-images"
)

var (
	imgHostRe = regexp.MustCompile(`https://[a-zA-Z0-9.-]*douyinpic\.com/[^"\\<\s]+`)
	idRe      = regexp.MustCompile(`douyin\.com/(?:note|video)/(\d{6,})`)
	shareRe   = regexp.MustCompile(`https?://[^\s，,。、）)】]+`)
	shortRe   = regexp.MustCompile(`(?i)^https?://v\.douyin\.com/`)
	tosKeyRe  = regexp.MustCompile(`/(tos-cn-i-[a-z0-9]+(?:c\d+)?/[^~/]+)`)
	extRe     = regexp.MustCompile(`\.(jpe?g|png|webp|mp4|mov|m3u8)|douyinpic|byteimg|/image|/video`)
	videoExt  = regexp.MustCompile(`(?i)\.(mp4|mov|m4v|webm)(\?|#|$)`)
	videoPath = regexp.MustCompile(`(?i)mime_type=video|video_mp4|/video/tos/`)
	secBareRe = regexp.MustCompile(`^MS4wLjAB`)
	secCutRe  = regexp.MustCompile(`[?&#/]`)
	secPathRe = regexp.MustCompile(`/user/(MS4wLjAB[^/?&#]+)`)
)

var noise = []string{"100x100", "avatar", "favicon", "/obj/"}

func extractShareUrl(text string) (string, error) {
	m := shareRe.FindString(text)
	if m == "" {
		return "", errors.New("粘贴的内容里没有链接")
	}
	return strings.TrimRight(m, "/"), nil
}

// 短链先用 HEAD 跟随一次重定向，只读取最终地址，不下载作品页正文。
// 识别到视频后可以直接走视频解析接口，避免先等 SEO 页面完整返回再失败。
func resolveShortLink(ctx context.Context, link string) (string, string) {
	if !shortRe.MatchString(link) {
		return link, ""
	}
	res, err := request(ctx, link, reqOptions{method: "HEAD", headers: map[string]string{"User-Agent": uaDesktop}, timeout: 5000 * time.Millisecond})
	if err != nil {
		// 某些网络环境会拦 HEAD；识别失败就沿用原来的完整回退链路。
		return link, ""
	}
	final := res.URL
	if final == "" {
		final = link
	}
	if strings.Contains(final, "/video/") {
		return final, "video"
	}
	if strings.Contains(final, "/note/") {
		return final, "image_album"
	}
	return final, ""
}

func dedupeByOrigin(urls []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, u := range urls {
		skip := false
		for _, k := range noise {
			if strings.Contains(u, k) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		// 同一张原图在页面里会出现多个尺寸变体，用 tos 路径去重才能保住顺序
		key := strings.Split(u, "?")[0]
		if m := tosKeyRe.FindStringSubmatch(u); m != nil {
			key = m[1]
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, u)
	}
	return out
}

func metaContent(html, name string) string {
	for _, attr := range []string{"name", "property"} {
		re := regexp.MustCompile(`<meta[^>]+` + attr + `="` + regexp.QuoteMeta(name) + `"[^>]+content="([^"]*)"`)
		if m := re.FindStringSubmatch(html); m != nil {
			return m[1]
		}
	}
	return ""
}

func pickExt(url string) string {
	for _, e := range []string{".webp", ".jpeg", ".jpg", ".png", ".heic"} {
		if strings.Contains(url, e) {
			return e
		}
	}
	return ".jpg"
}

func parseViaSeo(ctx context.Context, link string) (map[string]any, error) {
	// 带 bot UA 跟随重定向时，短链会直接落到 note 页的 SSR 正文，省掉先取 id 的那一步
	res, err := request(ctx, link, reqOptions{headers: map[string]string{"User-Agent": uaBot}, timeout: 20000 * time.Millisecond})
	if err != nil {
		return nil, err
	}
	html := res.Text()
	id := ""
	if m := idRe.FindStringSubmatch(res.URL); m != nil {
		id = m[1]
	}
	isVideo := strings.Contains(res.URL, "/video/")

	if len(html) < 6000 || !strings.Contains(html, "douyinpic") {
		return nil, fmt.Errorf("风控或页面结构变更：%s 返回 %d 字节", cutRunes(res.URL, 60), len(html))
	}
	album := []string{}
	for _, u := range imgHostRe.FindAllString(html, -1) {
		if strings.Contains(u, albumMark) {
			album = append(album, u)
		}
	}
	urls := dedupeByOrigin(album)
	if len(urls) == 0 {
		if isVideo {
			return nil, errors.New("视频作品没有图片直链，需要走解析接口")
		}
		return nil, errors.New("页面里没有图文直链（抖音可能已改 SEO 渲染）")
	}

	items := make([]map[string]any, 0, len(urls))
	for _, u := range urls {
		items = append(items, map[string]any{"type": "image", "url": u, "ext": pickExt(u)})
	}
	return map[string]any{
		"id":         id,
		"kind":       "image_album",
		"webUrl":     res.URL,
		"title":      cutRunes(metaContent(html, "description"), 120),
		"author":     nil,
		"durationMs": 0,
		"stats":      nil,
		"cover":      urls[0],
		"items":      items,
	}, nil
}

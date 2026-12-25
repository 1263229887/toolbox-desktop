package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

/**
 * 小红书解析。实测（2026-12-10）：桌面 UA 请求笔记页只回无数据的空壳，Googlebot UA 直接 302 到登录页，
 * 只有 iOS/Android 移动端 UA 会把笔记数据 SSR 进 window.__INITIAL_STATE__，且无需 cookie。
 * 视频/图片直链在 sns-*.xhscdn.com，裸 GET 可下，但带抖音 Referer 会 403，所以要按域名切请求头。
 */
const (
	xhsReferer  = "https://www.xiaohongshu.com/"
	uaMobileXHS = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Mobile/15E148 Safari/604.1"
)

var (
	xhsNoteRe  = regexp.MustCompile(`(?i)xiaohongshu\.com/(?:discovery/item|explore)/([0-9a-f]{16,32})`)
	xhsShortRe = regexp.MustCompile(`(?i)^https?://(?:www\.)?xhslink\.com/`)
)

func isXhsLink(link string) bool {
	return xhsNoteRe.MatchString(link) || xhsShortRe.MatchString(link)
}

func isXhsHost(host string) bool {
	host = strings.ToLower(host)
	return host == "xhscdn.com" || strings.HasSuffix(host, ".xhscdn.com")
}

// headersForMedia 给下载和内置代理共用：抖音 CDN 要 Googlebot UA + 抖音 Referer，
// 小红书 CDN 反过来只认自己家的 Referer（实测带抖音 Referer 直接 403），
// X 的 twimg 是桌面 UA + 绝不带 Referer（带抖音头实测 video.twimg.com 直接 403）。
func headersForMedia(rawURL string) map[string]string {
	u, err := url.Parse(rawURL)
	if err == nil && isXhsHost(u.Hostname()) {
		return map[string]string{"User-Agent": uaMobileXHS, "Referer": xhsReferer}
	}
	if err == nil && isTwimgHost(u.Hostname()) {
		return map[string]string{"User-Agent": uaDesktopX, "Referer": xReferer}
	}
	return mediaHeaders
}

// 短链跟随重定向后才能拿到带 xsec_token 的笔记地址；移动端 UA 下会直接落到 discovery/item。
func resolveXhsShort(ctx context.Context, link string) (string, error) {
	res, err := request(ctx, link, reqOptions{headers: map[string]string{"User-Agent": uaMobileXHS}, timeout: 15000 * time.Millisecond})
	if err != nil {
		return "", err
	}
	if !xhsNoteRe.MatchString(res.URL) {
		return "", fmt.Errorf("短链没有跳到笔记页（最终地址 %s）", cutRunes(res.URL, 80))
	}
	return res.URL, nil
}

func xhsStateFromHTML(html string) (map[string]any, error) {
	pos := strings.Index(html, "window.__INITIAL_STATE__")
	if pos < 0 {
		return nil, errors.New("页面里没有 __INITIAL_STATE__（小红书可能改了页面结构）")
	}
	eq := strings.IndexByte(html[pos:], '=')
	start := strings.IndexByte(html[pos+eq:], '{')
	if eq < 0 || start < 0 {
		return nil, errors.New("页面数据不是 JSON")
	}
	var state any
	// JS 状态树里会出现裸 undefined，encoding/json 不认；只替换字符串外的 token，别动正文里的文字。
	if err := json.NewDecoder(strings.NewReader(jsUndefinedToNull(html[pos+eq+start:]))).Decode(&state); err != nil {
		return nil, fmt.Errorf("解析页面数据失败：%s", cutRunes(err.Error(), 120))
	}
	return asMap(state), nil
}

func identByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '$'
}

func jsUndefinedToNull(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	inString, escaped := false, false
	for i := 0; i < len(raw); {
		c := raw[i]
		if inString {
			b.WriteByte(c)
			i++
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		if strings.HasPrefix(raw[i:], "undefined") && (i == 0 || !identByte(raw[i-1])) &&
			(i+9 >= len(raw) || !identByte(raw[i+9])) {
			b.WriteString("null")
			i += 9
			continue
		}
		if c == '"' {
			inString = true
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}

// 视频有多路编码；h264 在 WKWebView 里最稳，其余只作为兜底。
func xhsPickStream(streams map[string]any) map[string]any {
	for _, codec := range []string{"h264", "h265", "av1", "h266"} {
		for _, raw := range asSlice(streams[codec]) {
			s := asMap(raw)
			if s != nil && strAt(s, "masterUrl") != "" {
				return s
			}
		}
	}
	return nil
}

func xhsResultFromState(state map[string]any, webURL string) (map[string]any, error) {
	nd := asMap(at(state, "noteData", "data", "noteData"))
	if nd == nil {
		return nil, errors.New("页面没有笔记数据：链接可能已过期或缺少有效的 xsec_token")
	}
	id := asString(nd["noteId"])
	if id == "" {
		if m := xhsNoteRe.FindStringSubmatch(webURL); m != nil {
			id = m[1]
		}
	}
	isVideo := asString(nd["type"]) == "video"
	items := []any{}
	cover := ""

	if isVideo {
		stream := xhsPickStream(asMap(at(nd, "video", "media", "stream")))
		if stream == nil {
			return nil, errors.New("笔记里没有可用的视频直链")
		}
		items = append(items, map[string]any{
			"type": "video", "url": strAt(stream, "masterUrl"), "ext": ".mp4",
			"width": orVal(stream["width"], 0), "height": orVal(stream["height"], 0),
			"sizeBytes": orVal(stream["size"], 0), "durationMs": orVal(stream["duration"], 0),
			"watermarked": false,
		})
		cover = strAt(nd, "imageList", 0, "url")
	} else {
		for _, raw := range asSlice(nd["imageList"]) {
			u := strAt(raw, "url")
			if u == "" {
				for _, info := range asSlice(at(raw, "infoList")) {
					if u = strAt(info, "url"); u != "" {
						break
					}
				}
			}
			if u != "" {
				items = append(items, map[string]any{"type": "image", "url": u, "ext": pickExt(u)})
			}
		}
		if len(items) > 0 {
			cover = strAt(items[0], "url")
		}
	}
	if len(items) == 0 {
		return nil, errors.New("解析结果里没有可下载的媒体")
	}

	return map[string]any{
		"id":       id,
		"kind":     map[bool]string{true: "video", false: "image_album"}[isVideo],
		"platform": "xiaohongshu",
		"webUrl":   webURL,
		"title":    cutRunes(asString(orVal(nd["title"], nd["desc"])), 120),
		"author": map[string]any{
			"nickname": strAt(nd, "user", "nickName"),
			"userId":   strAt(nd, "user", "userId"),
			"avatar":   strAt(nd, "user", "avatar"),
		},
		"durationMs": num(at(asMap(items[0]), "durationMs")),
		"stats": map[string]any{
			"likedCount":     strAt(nd, "interactInfo", "likedCount"),
			"collectedCount": strAt(nd, "interactInfo", "collectedCount"),
			"commentCount":   strAt(nd, "interactInfo", "commentCount"),
			"shareCount":     strAt(nd, "interactInfo", "shareCount"),
		},
		"cover": cover,
		"items": items,
	}, nil
}

func parseXiaohongshu(ctx context.Context, text string) (map[string]any, error) {
	source, err := extractShareUrl(text)
	if err != nil {
		return nil, err
	}
	link := source
	if xhsShortRe.MatchString(link) {
		link, err = resolveXhsShort(ctx, link)
		if err != nil {
			return nil, err
		}
	}
	// SSR 会间歇性返回无数据的空壳（同一链接连续请求时约半数命中），重试几次即可稳定拿到。
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt*400) * time.Millisecond)
		}
		res, err := request(ctx, link, reqOptions{headers: map[string]string{"User-Agent": uaMobileXHS}, timeout: 20000 * time.Millisecond})
		if err != nil {
			lastErr = err
			continue
		}
		state, err := xhsStateFromHTML(res.Text())
		if err != nil {
			lastErr = err
			continue
		}
		if asMap(at(state, "noteData", "data", "noteData")) == nil {
			lastErr = errors.New("页面没有笔记数据：链接可能已过期或缺少有效的 xsec_token")
			continue
		}
		return xhsResultFromState(state, link)
	}
	return nil, lastErr
}

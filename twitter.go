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
 * X（Twitter）解析。两条免登录源按顺序尝试：
 *
 *  1. syndication（2026-12-14 实测可用）—— 官方 tweet-result 接口，不需要 bearer / guest token，
 *     带 token=a 返回 mediaDetails[]，视频在 video_info.variants 里（一条 m3u8 + 多档 mp4）。
 *     **2026-12-23 起该入口对所有匿名请求回 403 {"error":"Forbidden."}**（换 token、Referer、
 *     出口 IP 都一样），所以它现在只当首选、失败就退到下一条，不能再当成唯一来源。
 *  2. fxtwitter（2026-12-23 实测可用）—— 第三方公开接口 api.fxtwitter.com/status/{id}，
 *     响应里 tweet.media.all[] 直接给出最高档 mp4 直链、thumbnail_url、时长（秒）、宽高、
 *     作者与互动数；照片在 url 上自带 ?name=orig。纯文字帖 media 为 null。
 *
 * 照片的 media_url_https 默认就是原图尺寸，不用补 ?name=orig（补上同样能下，但原样已够）。
 *
 * 下载头实测：twimg 的 CDN 对请求头很挑——video.twimg.com 带抖音那套
 * Googlebot UA + 抖音 Referer 直接 403，pbs.twimg.com 反而能下（200）。
 * 所以 X 的两个域都要走桌面 UA 且带 X 的 Referer（见 headersForMedia）；
 * 代理白名单与下载头见 proxy.go / headersForMedia——只放行 X 相关域，
 * 不然 /proxy 会变成一个任人使用的开放代理。
 */
const (
	uaDesktopX = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	xReferer   = "https://x.com/"
	fxHost     = "api.fxtwitter.com"
)

var (
	// x.com / twitter.com / mobile.x.com 的 @{user}/status/{id}，以及纯数字 id 链接。
	// 用户名段可省：分享链接有时只剩 /status/{id}，id 本身就是定位帖子的全部。
	xStatusRe = regexp.MustCompile(`(?i)(?:x\.com|twitter\.com)/(?:[A-Za-z0-9_]+/)?status/(\d{5,})`)
	xShortRe  = regexp.MustCompile(`(?i)^https?://(?:www\.)?t\.co/`)
)

func isXLink(link string) bool {
	return xStatusRe.MatchString(link) || xShortRe.MatchString(link)
}

func isTwimgHost(host string) bool {
	host = strings.ToLower(host)
	return host == "twimg.com" || strings.HasSuffix(host, ".twimg.com")
}

func xIDFromLink(link string) string {
	if m := xStatusRe.FindStringSubmatch(link); m != nil {
		return m[1]
	}
	return ""
}

// resolveXShort：t.co 短链跟随重定向后拿 status id，跟小红书短链同一套。
func resolveXShort(ctx context.Context, link string) (string, error) {
	res, err := request(ctx, link, reqOptions{headers: map[string]string{"User-Agent": uaDesktopX}, timeout: 15000 * time.Millisecond})
	if err != nil {
		return "", err
	}
	if id := xIDFromLink(res.URL); id != "" {
		return id, nil
	}
	return "", fmt.Errorf("短链没有跳到帖子页（最终地址 %s）", cutRunes(res.URL, 80))
}

func syndicationURL(id string) string {
	return "https://cdn.syndication.twimg.com/tweet-result?id=" + id + "&lang=en&token=a"
}

func fxTwitterURL(id string) string {
	return "https://" + fxHost + "/status/" + id
}

// xPickVariant 从 variants 里取码率最高的一档 mp4；只有 m3u8 时返回 nil，由上层报清楚。
func xPickVariant(variants []any) map[string]any {
	var best map[string]any
	bestBitrate := -1.0
	for _, raw := range variants {
		v := asMap(raw)
		if v == nil || asString(v["url"]) == "" {
			continue
		}
		if asString(v["content_type"]) != "video/mp4" {
			continue
		}
		if br := num(v["bitrate"]); br > bestBitrate {
			bestBitrate = br
			best = v
		}
	}
	return best
}

// xSizeFromVariantURL 从 …/vid/avc1/720x1280/… 段拆宽高；拆不到回落 original_info。
func xSizeFromVariantURL(rawURL string) (int, int) {
	return parseSizeSegment(rawURL)
}

var xSizeRe = regexp.MustCompile(`/(\d{2,5})x(\d{2,5})/`)

func parseSizeSegment(rawURL string) (int, int) {
	m := xSizeRe.FindStringSubmatch(rawURL)
	if m == nil {
		return 0, 0
	}
	return atoiSafe(m[1]), atoiSafe(m[2])
}

func atoiSafe(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// xResultFromSyndication 把 tweet-result 的 JSON 收成与抖音/小红书同一形状的结果。
// text 里带 t.co 媒体短链（"我愿意…😘 https://t.co/…"）要按 display_text_range 截掉，
// 不然标题里会挂着链接尾巴；截范围之外的正文原样保留。
func xResultFromSyndication(d map[string]any, webURL string) (map[string]any, error) {
	id := asString(d["id_str"])
	if id == "" {
		return nil, errors.New("X 接口没有返回帖子 id：链接可能已失效")
	}
	media := asSlice(d["mediaDetails"])
	if len(media) == 0 {
		return nil, errors.New("这条 X 帖子没有图片或视频（纯文字帖没有可下载的媒体）")
	}
	items := []any{}
	cover := ""
	isVideo := false
	for _, raw := range media {
		m := asMap(raw)
		if m == nil {
			continue
		}
		switch asString(m["type"]) {
		case "video", "animated_gif":
			variant := xPickVariant(asSlice(at(m, "video_info", "variants")))
			if variant == nil {
				return nil, errors.New("X 视频只有 m3u8 流，没有可直接下载的 mp4")
			}
			w, h := xSizeFromVariantURL(asString(variant["url"]))
			if w == 0 {
				w = int(num(at(m, "original_info", "width")))
				h = int(num(at(m, "original_info", "height")))
			}
			isVideo = true
			items = append(items, map[string]any{
				"type": "video", "url": asString(variant["url"]), "ext": ".mp4",
				"width": w, "height": h,
				"sizeBytes": 0, "durationMs": int(num(at(m, "video_info", "duration_millis"))),
				"watermarked": false,
			})
			if cover == "" {
				cover = asString(m["media_url_https"])
			}
		case "photo":
			u := asString(m["media_url_https"])
			if u == "" {
				continue
			}
			items = append(items, map[string]any{"type": "image", "url": u, "ext": pickExt(u)})
			if cover == "" {
				cover = u
			}
		}
	}
	if len(items) == 0 {
		return nil, errors.New("解析结果里没有可下载的媒体")
	}
	// 一条帖子通常只带一种媒体；视频与图片混排时视频优先展示，items 顺序不变
	kind := "image_album"
	if isVideo {
		kind = "video"
	}
	title := xCleanTitle(d)
	var author any = nil
	if strAt(d, "user", "screen_name") != "" {
		author = map[string]any{
			"nickname": strAt(d, "user", "name"),
			"userId":   strAt(d, "user", "screen_name"),
			"avatar":   strAt(d, "user", "profile_image_url_https"),
			"webUrl":   "https://x.com/" + strAt(d, "user", "screen_name"),
		}
	}
	return map[string]any{
		"id":         id,
		"kind":       kind,
		"platform":   "twitter",
		"webUrl":     webURL,
		"title":      title,
		"author":     author,
		"durationMs": num(at(asMap(items[0]), "durationMs")),
		"stats": map[string]any{
			"likedCount":   int(num(d["favorite_count"])),
			"retweetCount": int(num(d["retweet_count"])),
			"replyCount":   int(num(d["reply_count"])),
		},
		"cover": cover,
		"items": items,
	}, nil
}

func xCleanTitle(d map[string]any) string {
	text := asString(d["text"])
	if rng := asSlice(d["display_text_range"]); len(rng) == 2 {
		start, end := int(num(rng[0])), int(num(rng[1]))
		rs := []rune(text)
		if start >= 0 && end <= len(rs) && start < end {
			text = string(rs[start:end])
		}
	}
	// t.co 在部分响应里不在 range 内（range 已含），这里再兜一刀截掉尾随短链
	if idx := strings.Index(text, "https://t.co/"); idx >= 0 {
		text = strings.TrimSpace(text[:idx])
	}
	if idx := strings.Index(text, "http://t.co/"); idx >= 0 {
		text = strings.TrimSpace(text[:idx])
	}
	return cutRunes(strings.TrimSpace(text), 120)
}

// xDecodeSyndication 解析 tweet-result 的响应体。403 时的 {"error":"Forbidden."} 也是 JSON，
// 必须先按 error 字段拦下，否则会穿透到 xResultFromSyndication 报成「链接可能已失效」。
func xDecodeSyndication(status int, body, webURL string) (map[string]any, map[string]any, error) {
	body = strings.TrimSpace(body)
	ok := status >= 200 && status < 300
	// 403 时回的也是 JSON：{"error":"Forbidden."}，要先把接口原话读出来，别笼统说成「链接失效」
	if strings.HasPrefix(body, "{") {
		var d map[string]any
		if err := json.Unmarshal([]byte(body), &d); err != nil {
			return nil, nil, fmt.Errorf("返回的不是 JSON：%s", cutRunes(body, 120))
		}
		if msg := asString(d["error"]); msg != "" {
			return nil, nil, fmt.Errorf("HTTP %d：%s", status, msg)
		}
		if !ok {
			return nil, nil, fmt.Errorf("HTTP %d：接口返回错误", status)
		}
		result, err := xResultFromSyndication(d, webURL)
		if err != nil {
			return nil, d, err
		}
		return result, d, nil
	}
	// id 不存在时官方回的是一整页错误 HTML（"X / ?"），不是 JSON——别让它穿透成难懂的报错
	return nil, nil, fmt.Errorf("HTTP %d：链接可能已删除、私密或 id 不对", status)
}

// xFetchSyndication 走官方 tweet-result 入口，返回映射后的结果与原始 JSON（遇到 403/非 JSON 时 raw 为 nil）。
func xFetchSyndication(ctx context.Context, id, webURL string) (map[string]any, map[string]any, error) {
	res, err := request(ctx, syndicationURL(id), reqOptions{
		headers: map[string]string{"User-Agent": uaDesktopX, "Accept": "application/json"},
		timeout: 12000 * time.Millisecond,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("请求未完成：%v", err)
	}
	return xDecodeSyndication(res.Status, res.Text(), webURL)
}

// xFetchFx 走 fxtwitter 备用源：tweet.media.all[] 已把视频最高档 mp4 与照片原图拆好。
func xFetchFx(ctx context.Context, id, webURL string) (map[string]any, error) {
	res, err := request(ctx, fxTwitterURL(id), reqOptions{
		headers: map[string]string{"User-Agent": uaDesktopX, "Accept": "application/json"},
		timeout: 15000 * time.Millisecond,
	})
	if err != nil {
		return nil, fmt.Errorf("请求未完成：%v", err)
	}
	body := strings.TrimSpace(res.Text())
	if !strings.HasPrefix(body, "{") {
		return nil, fmt.Errorf("HTTP %d：返回的不是 JSON", res.Status)
	}
	var d map[string]any
	if err := json.Unmarshal([]byte(body), &d); err != nil {
		return nil, fmt.Errorf("返回的不是 JSON：%s", cutRunes(body, 120))
	}
	if !res.OK() {
		msg := asString(d["message"])
		if msg == "" {
			msg = "请求被拒绝"
		}
		return nil, fmt.Errorf("HTTP %d：%s", res.Status, msg)
	}
	if code := int(num(d["code"])); code != 0 && code != 200 {
		return nil, fmt.Errorf("code %d：%s", code, asString(d["message"]))
	}
	return xResultFromFxTwitter(d, webURL)
}

// xPickFxFormat 从 formats 里取码率最高的 mp4；只有 m3u8 时返回 nil，由上层报清楚。
// fxtwitter 的视频对象本身带 url（已是最高档）与 formats（含 m3u8 与多档 mp4），优先信 formats。
func xPickFxFormat(formats []any) map[string]any {
	var best map[string]any
	bestBitrate := -1.0
	for _, raw := range formats {
		f := asMap(raw)
		u := asString(f["url"])
		if f == nil || u == "" {
			continue
		}
		container := strings.ToLower(asString(f["container"]))
		if container != "mp4" && !strings.Contains(u, ".mp4") {
			continue
		}
		if br := num(f["bitrate"]); br > bestBitrate {
			bestBitrate = br
			best = f
		}
	}
	return best
}

// xResultFromFxTwitter 把 api.fxtwitter.com 的响应收成与抖音/小红书/ syndication 同一形状的结果。
func xResultFromFxTwitter(d map[string]any, webURL string) (map[string]any, error) {
	tweet := asMap(d["tweet"])
	if tweet == nil {
		return nil, errors.New("备用接口没有返回帖子内容")
	}
	id := asString(tweet["id"])
	if id == "" {
		id = asString(tweet["id_str"])
	}
	if id == "" {
		return nil, errors.New("备用接口没有返回帖子 id：链接可能已失效")
	}
	media := asSlice(at(tweet, "media", "all"))
	if len(media) == 0 {
		return nil, errors.New("这条 X 帖子没有图片或视频（纯文字帖没有可下载的媒体）")
	}
	items := []any{}
	cover := ""
	isVideo := false
	for _, raw := range media {
		m := asMap(raw)
		if m == nil {
			continue
		}
		typ := asString(m["type"])
		switch typ {
		case "video", "gif", "animated_gif":
			u := asString(m["url"])
			w, h := int(num(m["width"])), int(num(m["height"]))
			if f := xPickFxFormat(asSlice(m["formats"])); f != nil {
				u = asString(f["url"])
			}
			// 没有 mp4 时退回 formats 里的 m3u8 判错，提示和 syndication 口径一致
			if u == "" || strings.Contains(u, ".m3u8") {
				return nil, errors.New("X 视频只有 m3u8 流，没有可直接下载的 mp4")
			}
			if w == 0 {
				if fw, fh := xSizeFromVariantURL(u); fw != 0 {
					w, h = fw, fh
				}
			}
			isVideo = true
			items = append(items, map[string]any{
				"type": "video", "url": u, "ext": ".mp4",
				"width": w, "height": h,
				"sizeBytes": 0, "durationMs": int(num(m["duration"]) * 1000),
				"watermarked": false,
			})
			if cover == "" {
				cover = asString(m["thumbnail_url"])
			}
		case "photo":
			u := asString(m["url"])
			if u == "" {
				continue
			}
			items = append(items, map[string]any{"type": "image", "url": u, "ext": pickExt(u)})
			if cover == "" {
				cover = u
			}
		}
	}
	if len(items) == 0 {
		return nil, errors.New("解析结果里没有可下载的媒体")
	}
	kind := "image_album"
	if isVideo {
		kind = "video"
	}
	var author any = nil
	if screen := strAt(tweet, "author", "screen_name"); screen != "" {
		author = map[string]any{
			"nickname": strAt(tweet, "author", "name"),
			"userId":   screen,
			"avatar":   strAt(tweet, "author", "avatar_url"),
			"webUrl":   "https://x.com/" + screen,
		}
	}
	return map[string]any{
		"id":         id,
		"kind":       kind,
		"platform":   "twitter",
		"webUrl":     webURL,
		"title":      xCleanTitle(tweet),
		"author":     author,
		"durationMs": num(at(asMap(items[0]), "durationMs")),
		"stats": map[string]any{
			"likedCount":   int(num(tweet["likes"])),
			"retweetCount": int(num(tweet["retweets"])),
			"replyCount":   int(num(tweet["replies"])),
		},
		"cover": cover,
		"items": items,
	}, nil
}

func parseTwitter(ctx context.Context, text string) (map[string]any, error) {
	result, _, err := parseTwitterWithAttempts(ctx, text)
	return result, err
}

// parseTwitterWithAttempts 返回结果与每条链路的尝试记录，供桥接层填 via / attempts。
func parseTwitterWithAttempts(ctx context.Context, text string) (map[string]any, []map[string]any, error) {
	source, err := extractShareUrl(text)
	if err != nil {
		return nil, nil, err
	}
	id := xIDFromLink(source)
	if id == "" && xShortRe.MatchString(source) {
		id, err = resolveXShort(ctx, source)
		if err != nil {
			return nil, nil, err
		}
	}
	if id == "" {
		return nil, nil, fmt.Errorf("没认出 X 帖子 id：%s", cutRunes(source, 80))
	}
	webURL := "https://x.com/i/status/" + id
	// 用户名段在原始链接里有时带得出来，syn 还原的标准地址只用来展示；有原始用户名的优先用原始链接
	if raw := xStatusRe.FindString(source); raw != "" {
		if u, uerr := url.Parse(raw); uerr == nil && u.Path != "" {
			// FindString 给的是 host 起头（无 scheme），补上 scheme 当 webUrl 展示
			if !strings.HasPrefix(raw, "http") {
				webURL = "https://" + raw
			} else {
				webURL = raw
			}
			// 链接里带的 ?s=20&a=… 分享参数留着没用，展示地址只要帖子本身
			if q := strings.Index(webURL, "?"); q >= 0 {
				webURL = webURL[:q]
			}
		}
	}

	attempts := []map[string]any{}
	// 1) 官方 syndication：2026-12-23 起匿名请求普遍 403，但对部分帖子/出口仍可能可用，保留首选
	result, d, errSyn := xFetchSyndication(ctx, id, webURL)
	if errSyn == nil && result != nil {
		attempts = append(attempts, map[string]any{"method": "x:syndication", "ok": true, "message": ""})
		return result, attempts, nil
	}
	synMsg := errText(errSyn)
	// 帖子本身没有媒体/纯文字帖：换源也不会变，直接报业务错，不再走备用源
	if d != nil && errSyn != nil && strings.Contains(synMsg, "没有图片或视频") {
		attempts = append(attempts, map[string]any{"method": "x:syndication", "ok": false, "message": synMsg})
		return nil, attempts, errSyn
	}
	attempts = append(attempts, map[string]any{"method": "x:syndication", "ok": false, "message": synMsg})

	// 2) 备用源 fxtwitter
	result, errFx := xFetchFx(ctx, id, webURL)
	if errFx == nil {
		attempts = append(attempts, map[string]any{"method": "x:fxtwitter", "ok": true, "message": ""})
		return result, attempts, nil
	}
	attempts = append(attempts, map[string]any{"method": "x:fxtwitter", "ok": false, "message": errText(errFx)})

	var detail []string
	for _, a := range attempts {
		detail = append(detail, fmt.Sprintf("%s: %s", a["method"], a["message"]))
	}
	return nil, attempts, fmt.Errorf("X 解析失败（%s）", strings.Join(detail, " / "))
}

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

// demo 实例的会话 cookie 有效期 7 天，每次解析都重新登录既慢又容易被限流
var demoSession struct {
	host      string
	cookie    string
	expiresAt time.Time
}

func demoCookie(ctx context.Context, host string) (string, error) {
	if demoSession.host == host && demoSession.cookie != "" && time.Now().Before(demoSession.expiresAt) {
		return demoSession.cookie, nil
	}
	credsAny, err := getJson(ctx, host+"/api/v1/auth/demo", nil)
	if err != nil {
		return "", err
	}
	username := strAt(credsAny, "data", "username")
	if username == "" {
		return "", errors.New("demo 实例未开放公共账号")
	}
	body, _ := json.Marshal(map[string]string{"username": username, "password": strAt(credsAny, "data", "password")})
	login, err := request(ctx, host+"/api/v1/auth/login", reqOptions{
		method:  "POST",
		headers: map[string]string{"Accept": "application/json", "Content-Type": "application/json"},
		body:    body,
	})
	if err != nil {
		return "", err
	}
	cookie := strings.Join(login.SetCookies, "; ")
	if cookie == "" {
		return "", fmt.Errorf("demo 登录失败 HTTP %d", login.Status)
	}
	var loginJSON any
	_ = login.JSON(&loginJSON)
	ttl := 604800.0
	if v := at(loginJSON, "data", "expires_in"); truthy(v) {
		if f, ok := v.(float64); ok {
			ttl = f
		}
	}
	demoSession.host = host
	demoSession.cookie = cookie
	// 提前 10 分钟过期，避免正好卡在边界上失败
	demoSession.expiresAt = time.Now().Add(time.Duration((ttl-600)*float64(time.Second)))
	return cookie, nil
}

// candidatesOf 收集 media.video 与 media.streams 里带 url 的流
func candidatesOf(media map[string]any) []map[string]any {
	candidates := []map[string]any{}
	if v := asMap(media["video"]); v != nil {
		candidates = append(candidates, v)
	}
	for _, s := range asSlice(media["streams"]) {
		if m := asMap(s); m != nil {
			candidates = append(candidates, m)
		}
	}
	return candidates
}

/**
 * 视频有多路流，其中一部分是带平台水印的转码流。
 * 只取 watermark=false 的那几路，按像素数排序取最高的。
 */
func pickCleanStream(media map[string]any) map[string]any {
	candidates := candidatesOf(media)
	withURL := candidates[:0:0]
	clean := []map[string]any{}
	for _, v := range candidates {
		if asString(v["url"]) == "" {
			continue
		}
		withURL = append(withURL, v)
		if v["watermark"] == true {
			continue
		}
		clean = append(clean, v)
	}
	list := clean
	if len(list) == 0 {
		list = withURL
	}
	if len(list) == 0 {
		return nil
	}
	pixels := func(v map[string]any) float64 { return num(v["width"]) * num(v["height"]) }
	sort.SliceStable(list, func(i, j int) bool { return pixels(list[j]) < pixels(list[i]) })
	return list[0]
}

func num(v any) float64 {
	f, _ := v.(float64)
	return f
}

var errDemoAuthExpired = errors.New("demo 会话已过期")

func authExpired(res *httpResult) bool {
	if res.Status == 401 {
		return true
	}
	var v any
	if res.JSON(&v) != nil {
		return false
	}
	return strAt(v, "error", "code") == "UNAUTHENTICATED"
}

// UpstreamRisk：上游风控。实测连拉两次 user/posts 就会命中：
// {code:'UPSTREAM_RISK_CONTROL', retryable:true, retry_after:60} —— 身份进冷却 60 秒。
type UpstreamRisk struct {
	msg        string
	code       string
	retryAfter int
}

func (e *UpstreamRisk) Error() string {
	if e.retryAfter > 0 {
		return fmt.Sprintf("%s（请 %d 秒后重试）", e.msg, e.retryAfter)
	}
	return e.msg
}

/**
 * demo 实例的通用任务调用：/api/v1/parse、/user/posts 都是「提交 → 202 + task_id → 轮询」这一套契约，
 * 只有少数情况会同步返回，所以两条路都在这儿收掉。
 */
func demoTask(ctx context.Context, path, host, method string, body []byte, label string) (map[string]any, error) {
	cookie, err := demoCookie(ctx, host)
	if err != nil {
		return nil, err
	}
	submit, err := request(ctx, host+path, reqOptions{
		method:  method,
		headers: map[string]string{"Accept": "application/json", "Content-Type": "application/json", "Cookie": cookie},
		body:    body,
	})
	if err != nil {
		return nil, err
	}
	if authExpired(submit) {
		return nil, errDemoAuthExpired
	}
	if !submit.OK() {
		return nil, fmt.Errorf("提交失败 HTTP %d", submit.Status)
	}
	var submitJSON any
	_ = submit.JSON(&submitJSON)
	taskID := asString(at(submitJSON, "data", "task_id"))
	if taskID == "" {
		if d := asMap(at(submitJSON, "data", "data")); d != nil {
			return d, nil
		}
		if d := asMap(at(submitJSON, "data")); d != nil {
			return d, nil
		}
		return map[string]any{}, nil
	}

	pollDelays := []int{350, 450, 650, 850, 1100}
	for i := 0; i < 15; i++ {
		pollDelays = append(pollDelays, 1200)
	}
	for _, delay := range pollDelays {
		time.Sleep(time.Duration(delay) * time.Millisecond)
		poll, err := request(ctx, host+"/api/v1/tasks/"+taskID, reqOptions{headers: map[string]string{"Cookie": cookie, "Accept": "application/json"}})
		if err != nil {
			return nil, err
		}
		if authExpired(poll) {
			return nil, errDemoAuthExpired
		}
		var pollJSON any
		_ = poll.JSON(&pollJSON)
		data := asMap(at(pollJSON, "data"))
		if data == nil {
			continue
		}
		switch asString(data["state"]) {
		case "done":
			if d := asMap(data["data"]); d != nil {
				return d, nil
			}
			return map[string]any{}, nil
		case "failed", "error":
			e := asMap(data["error"])
			if e == nil {
				e = map[string]any{}
			}
			if asString(e["code"]) == "UPSTREAM_RISK_CONTROL" {
				msg := asString(e["message"])
				if msg == "" {
					msg = "上游判定为自动化流量"
				}
				return nil, &UpstreamRisk{msg: msg, retryAfter: int(num(e["retry_after"])), code: "UPSTREAM_RISK_CONTROL"}
			}
			raw, _ := json.Marshal(e)
			if !truthy(e) {
				raw, _ = json.Marshal(data)
			}
			return nil, fmt.Errorf("%s失败：%s", label, cutRunes(string(raw), 160))
		}
	}
	return nil, errors.New("解析超时（30s），稍后重试")
}

// withDemoRetry：会话过期就清掉缓存重新登录再跑一次，用户不需要知道中间掉过线
func withDemoRetry(ctx context.Context, host string, fn func() (map[string]any, error)) (map[string]any, error) {
	var last error
	for attempt := 0; attempt < 2; attempt++ {
		result, err := fn()
		if err == nil {
			return result, nil
		}
		last = err
		if !errors.Is(err, errDemoAuthExpired) || attempt == 1 {
			return nil, err
		}
		demoSession.cookie = ""
		demoSession.expiresAt = time.Time{}
	}
	return nil, last
}

func demoParseOnce(ctx context.Context, link, host string) (map[string]any, error) {
	body, _ := json.Marshal(map[string]string{"url": link})
	d, err := withDemoRetry(ctx, host, func() (map[string]any, error) {
		return demoTask(ctx, "/api/v1/parse", host, "POST", body, "解析")
	})
	if err != nil {
		return nil, err
	}
	media := asMap(d["media"])
	items := []map[string]any{}
	for _, img := range asSlice(media["images"]) {
		u := asString(img)
		if u == "" {
			u = strAt(img, "url")
		}
		if u != "" {
			items = append(items, map[string]any{"type": "image", "url": u, "ext": pickExt(u)})
		}
	}
	stream := pickCleanStream(media)
	isVideo := asString(d["kind"]) == "video"
	if isVideo || (stream != nil && len(items) == 0) {
		if stream == nil {
			return nil, errors.New("接口没有返回无水印视频流")
		}
		items = append(items, map[string]any{
			"type":       "video",
			"url":        asString(stream["url"]),
			"ext":        ".mp4",
			"width":      orVal(stream["width"], 0),
			"height":     orVal(stream["height"], 0),
			"sizeBytes":  orVal(stream["size_bytes"], 0),
			"watermarked": stream["watermark"] == true,
		})
	}
	if len(items) == 0 {
		return nil, errors.New("解析结果里没有可下载的媒体")
	}

	var author any = nil
	if strAt(d, "author", "nickname") != "" || strAt(d, "author", "sec_uid") != "" {
		// sec_uid 一定要留：接口本来就把整个 author 对象回过来了，
		// 想「看看 TA 的其他作品」就得靠它，不用再发一次请求。
		author = map[string]any{
			"nickname": orVal(at(d, "author", "nickname"), ""),
			"secUid":   orVal(at(d, "author", "sec_uid"), ""),
			"webUrl":   orVal(at(d, "author", "web_url"), ""),
			"uniqueId": orVal(at(d, "author", "unique_id"), ""),
		}
	}
	return map[string]any{
		"id":         orVal(d["content_id"], ""),
		"kind":       map[bool]string{true: "video", false: "image_album"}[isVideo],
		"webUrl":     orVal(d["web_url"], ""),
		"title":      orVal(orVal(d["title"], d["description"]), ""),
		"author":     author,
		"durationMs": orVal(d["duration_ms"], 0),
		"stats":      orVal(d["stats"], nil),
		"cover":      orVal(at(media, "covers", 0, "url"), ""),
		"items":      items,
	}, nil
}

/** 主页链接 / 裸 sec_uid 都收；其余（含作品链接）交给接口自己去认 */
func secUidFrom(input string) string {
	s := strings.TrimSpace(input)
	if secBareRe.MatchString(s) {
		return secCutRe.Split(s, 2)[0]
	}
	if m := secPathRe.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return ""
}

func normalizePost(p map[string]any) map[string]any {
	if p == nil || !truthy(p["content_id"]) {
		return nil
	}
	isVideo := asString(p["kind"]) == "video"
	media := asMap(p["media"])
	items := []map[string]any{}
	if isVideo {
		if stream := pickCleanStream(media); stream != nil {
			items = append(items, map[string]any{
				"type": "video", "url": asString(stream["url"]), "ext": ".mp4",
				"width": orVal(stream["width"], 0), "height": orVal(stream["height"], 0), "sizeBytes": orVal(stream["size_bytes"], 0),
			})
		}
	} else {
		for _, img := range asSlice(media["images"]) {
			u := asString(img)
			if u == "" {
				u = strAt(img, "url")
			}
			if u != "" {
				items = append(items, map[string]any{"type": "image", "url": u, "ext": pickExt(u)})
			}
		}
	}
	sizeBytes := 0.0
	for _, it := range items {
		sizeBytes += num(it["sizeBytes"])
	}
	return map[string]any{
		"id":         fmt.Sprint(p["content_id"]),
		"kind":       map[bool]string{true: "video", false: "image_album"}[isVideo],
		"title":      cutRunes(asString(orVal(orVal(p["title"], p["description"]), "")), 90),
		"webUrl":     orVal(p["web_url"], ""),
		"createdAt":  orVal(p["created_at"], 0),
		"durationMs": orVal(p["duration_ms"], 0),
		"sizeBytes":  sizeBytes,
		"cover": orVal(orVal(orVal(at(media, "covers", 0, "url"), at(media, "images", 0, "url")), at(media, "video", "cover", "url")), ""),
		"stats": orVal(p["stats"], nil),
		"items": items,
		// 列表里少数条目（尤其图文）可能不带可用直链；这种退回单条解析，别在列表阶段就报错
		"needsParse": len(items) == 0,
	}
}

/**
 * 作者维度的作品列表。一次调用就把每条的无水印直链一起带回来，
 * 所以批量下载不需要对每条再 parse 一次 —— 这是「先列表、再勾选、只下选中的」能成立的前提。
 */
func authorPosts(ctx context.Context, input string, cfg map[string]any) (map[string]any, error) {
	host := asString(orVal(cfg["demoApiHost"], demoHostDefault))
	q := url.Values{}
	if sec := secUidFrom(input); sec != "" {
		q.Set("sec_user_id", sec)
	} else {
		q.Set("url", strings.TrimSpace(input))
	}
	q.Set("count", fmt.Sprint(orVal(cfg["count"], 20)))
	if truthy(cfg["cursor"]) {
		q.Set("cursor", fmt.Sprint(cfg["cursor"]))
	}
	data, err := withDemoRetry(ctx, host, func() (map[string]any, error) {
		return demoTask(ctx, "/api/v1/douyin/user/posts?"+q.Encode(), host, "GET", nil, "拉取作品列表")
	})
	if err != nil {
		return nil, err
	}
	items := []map[string]any{}
	for _, raw := range asSlice(data["items"]) {
		if p := normalizePost(asMap(raw)); p != nil {
			items = append(items, p)
		}
	}
	return map[string]any{
		"items":    items,
		"cursor":   orVal(data["cursor"], ""),
		"hasMore":  data["has_more"] != false,
		"nickname": strAt(data, "items", 0, "author", "nickname"),
	}, nil
}

/**
 * 各家接口给的直链形态不一样：抖音自己的 CDN 路径里没有 .mp4，
 * 视频靠查询参数（mime_type=video_mp4）或 /video/tos/ 段区分。
 * 只看后缀会把视频误判成图片，存下来就是个坏文件。
 */
func isVideoUrl(rawURL string) bool {
	u := strings.ToLower(rawURL)
	return videoExt.MatchString(u) || videoPath.MatchString(u)
}

// mediaURLRe 判定 nologo 响应里的字符串是否是媒体直链（与 collectUrls 的字符串分支同一条件）
var schemeRe = regexp.MustCompile(`^https?://`)

func parseViaNologo(ctx context.Context, link, endpoint, token string) (map[string]any, error) {
	res, err := request(ctx, endpoint+"?url="+encodeURI(link), reqOptions{headers: map[string]string{"Authorization": token, "Accept": "application/json"}})
	if err != nil {
		return nil, err
	}
	body := res.Text()
	var data any
	if err := json.Unmarshal([]byte(body), &data); err != nil {
		return nil, fmt.Errorf("备用接口返回的不是 JSON：%s", cutRunes(body, 120))
	}
	// 递归遍历会打乱对象键的文档顺序（Go 的 map 是无序的），改用解码器的 token 流
	// 按出现顺序取字符串值，与 JS 版「按文档顺序先序遍历」等价。
	urls := collectOrderedURLs(res.body)
	if len(urls) == 0 {
		raw, _ := json.Marshal(data)
		return nil, fmt.Errorf("备用接口没有返回媒体地址：%s", cutRunes(string(raw), 150))
	}
	items := make([]map[string]any, 0, len(urls))
	kind := "image_album"
	for _, u := range urls {
		if isVideoUrl(u) {
			kind = "video"
			items = append(items, map[string]any{"type": "video", "url": u, "ext": ".mp4"})
		} else {
			items = append(items, map[string]any{"type": "image", "url": u, "ext": pickExt(u)})
		}
	}
	return map[string]any{
		"id": "", "kind": kind, "webUrl": "", "title": "", "author": nil,
		"durationMs": 0, "stats": nil, "cover": "", "items": items,
	}, nil
}

// collectOrderedURLs 用 json.Decoder 的 token 流按文档顺序抽取「值字符串」（跳过对象键）。
// 递归遍历 map 会打乱键的顺序（Go 的 map 无序），所以不遍历已解析的树，直接读原始响应。
func collectOrderedURLs(raw []byte) []string {
	var out []string
	dec := json.NewDecoder(bytes.NewReader(raw))
	var stack []bool // 每层是否是对象
	keyNext := false // 当前层的下一个 string 是否是对象键
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case json.Delim:
			switch t {
			case '{':
				stack = append(stack, true)
				keyNext = true
			case '[':
				stack = append(stack, false)
				keyNext = false
			case '}', ']':
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
				keyNext = false
			case ',':
				keyNext = len(stack) > 0 && stack[len(stack)-1]
			}
		case string:
			if keyNext {
				keyNext = false
				continue
			}
			keyNext = false
			if schemeRe.MatchString(t) && extRe.MatchString(strings.ToLower(t)) && !containsStr(out, t) {
				out = append(out, t)
			}
		default:
			keyNext = false
		}
	}
	return out
}

func containsStr(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

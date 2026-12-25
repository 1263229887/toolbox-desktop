package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

const xhsVideoFixture = `<html><script>window.__INITIAL_STATE__ = {"noteData":{"data":{"noteData":` +
	`{"noteId":"6b178bbb000000001003daf8","type":"video","title":"上海F1有人吗","desc":"赛车",` +
	`"user":{"nickName":"去码头整点薯条","userId":"u1"},` +
	`"imageList":[{"url":"http://sns-webpic-qc.xhscdn.com/cover!h5_1080jpg"}],` +
	`"video":{"media":{"stream":{"h265":[{"masterUrl":"http://sns-video-v3.xhscdn.com/hevc.mp4","width":720,"height":1280}],` +
	`"h264":[{"masterUrl":"http://sns-video-v3.xhscdn.com/h264.mp4","width":720,"height":1280,"size":2174304,"duration":14606}]}}},` +
	`"interactInfo":{"likedCount":"146","commentCount":"27"},"extra":undefined}}},"flags":"x","serverFlags":undefined}</script></html>`

const xhsAlbumFixture = `<html><script>window.__INITIAL_STATE__ = {"noteData":{"data":{"noteData":` +
	`{"noteId":"abcdef1234567890","type":"normal","desc":"周末去海边",` +
	`"user":{"nickName":"摄影师"},"imageList":[` +
	`{"url":"http://sns-webpic-qc.xhscdn.com/1!h5_1080jpg"},` +
	`{"infoList":[{"imageScene":"H5_PRV","url":"http://sns-webpic-qc.xhscdn.com/2!style_abc"}]}]}}}}</script></html>`

func TestIsXhsLink(t *testing.T) {
	for _, link := range []string{
		"https://www.xiaohongshu.com/discovery/item/6b178bbb000000001003daf8?xsec_token=abc",
		"https://www.xiaohongshu.com/explore/6b178bbb000000001003daf8",
		"http://xhslink.com/AbCdEf",
	} {
		if !isXhsLink(link) {
			t.Fatalf("应识别为小红书链接: %s", link)
		}
	}
	if isXhsLink("https://v.douyin.com/abc") {
		t.Fatal("抖音链接不应走小红书链路")
	}
}

func TestJsUndefinedToNull(t *testing.T) {
	raw := `{"a":undefined,"b":[undefined,1],"c":"undefined","d":"say \\\"undefined\\\""}`
	got := jsUndefinedToNull(raw)
	if strings.Contains(got, ":undefined") || strings.Contains(got, "[undefined") {
		t.Fatalf("裸 undefined 应被替换: %s", got)
	}
	if !strings.Contains(got, `"c":"undefined"`) || !strings.Contains(got, `say \\\"undefined\\\"`) {
		t.Fatalf("字符串里的 undefined 不能被改动: %s", got)
	}
	var v any
	if err := json.Unmarshal([]byte(got), &v); err != nil {
		t.Fatalf("替换后应是合法 JSON: %v", err)
	}
}

func TestXhsStateVideo(t *testing.T) {
	state, err := xhsStateFromHTML(xhsVideoFixture)
	if err != nil {
		t.Fatalf("SSR 解析: %v", err)
	}
	result, err := xhsResultFromState(state, "https://www.xiaohongshu.com/discovery/item/6b178bbb000000001003daf8")
	if err != nil {
		t.Fatalf("视频结果: %v", err)
	}
	if result["platform"] != "xiaohongshu" || result["kind"] != "video" {
		t.Fatalf("平台/类型错误: %v %v", result["platform"], result["kind"])
	}
	clip := asMap(at(result, "items", 0))
	if got := asString(clip["url"]); got != "http://sns-video-v3.xhscdn.com/h264.mp4" {
		t.Fatalf("应优先挑 h264 而非 h265: %s", got)
	}
	if num(clip["sizeBytes"]) != 2174304 || num(clip["durationMs"]) != 14606 {
		t.Fatalf("大小/时长应来自流: %v", clip)
	}
	if strAt(result, "author", "nickname") != "去码头整点薯条" || strAt(result, "stats", "likedCount") != "146" {
		t.Fatalf("作者/互动信息错误: %v", result)
	}
}

func TestXhsStateAlbum(t *testing.T) {
	state, err := xhsStateFromHTML(xhsAlbumFixture)
	if err != nil {
		t.Fatal(err)
	}
	result, err := xhsResultFromState(state, "https://www.xiaohongshu.com/explore/abcdef1234567890")
	if err != nil {
		t.Fatal(err)
	}
	items := asSlice(result["items"])
	if result["kind"] != "image_album" || len(items) != 2 {
		t.Fatalf("图文应有 2 张: %v %d", result["kind"], len(items))
	}
	if got := asString(at(items, 1, "url")); !strings.Contains(got, "/2!style_abc") {
		t.Fatalf("第二张应从 infoList 回退: %s", got)
	}
	if asString(result["title"]) != "周末去海边" || asString(result["cover"]) == "" {
		t.Fatalf("标题/封面应来自 desc 和首图: %v", result)
	}
}

func TestXhsMediaHeadersAndProxy(t *testing.T) {
	xhs := "http://sns-video-v3.xhscdn.com/stream/a.mp4?sign=1"
	dy := "https://p3.douyinpic.com/a.jpg"
	if got := headersForMedia(xhs)["Referer"]; got != xhsReferer {
		t.Fatalf("小红书 CDN 应用自己的 Referer: %s", got)
	}
	if got := headersForMedia(dy)["Referer"]; got != douyinReferer {
		t.Fatalf("抖音链路不能受影响: %s", got)
	}
	p := proxifyURL(xhs)
	if p == xhs || realURL(p) != xhs {
		t.Fatalf("小红书直链应走内置代理且能还原: %s", p)
	}
}

// 真实链路：TB_LIVE_XHS=1 TB_LIVE_XHS='分享链接' go test -run TestLiveXhs -v
func TestLiveXhs(t *testing.T) {
	link := os.Getenv("TB_LIVE_XHS")
	if os.Getenv("TB_LIVE") == "" || link == "" {
		t.Skip("设 TB_LIVE=1 且 TB_LIVE_XHS 为小红书分享链接才跑")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	result, err := parseDouyin(ctx, link, map[string]any{})
	if err != nil {
		t.Fatalf("解析: %v", err)
	}
	clip := asMap(at(result, "items", 0))
	if result["platform"] != "xiaohongshu" || result["via"] != "xhs:ssr" || clip == nil {
		t.Fatalf("结果形态错误: %v", result)
	}
	t.Logf("via=%s kind=%s title=%s url=%s", result["via"], result["kind"], result["title"], clip["url"])
	// 产品实际走的是 bridge 通道，直链要被改写成内置代理地址，否则 WebView 预览会带错来源
	final, err := handleChannel(ctx, "douyin:parse", map[string]any{"text": link})
	if err != nil {
		t.Fatalf("bridge 通道: %v", err)
	}
	if got := strAt(final, "items", 0, "url"); !strings.HasPrefix(got, "/proxy?u=") {
		t.Fatalf("bridge 返回的直链应走内置代理: %s", got)
	}
	raw := asString(clip["url"])
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	for k, v := range headersForMedia(raw) {
		req.Header.Set(k, v)
	}
	req.Header.Set("Range", "bytes=0-1")
	res, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("取流: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusPartialContent && res.StatusCode != http.StatusOK {
		t.Fatalf("按生产用的请求头可取流: HTTP %d", res.StatusCode)
	}
}

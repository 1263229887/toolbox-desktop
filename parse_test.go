package main

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// 对应 tools/check-parse.mjs 里的离线断言：移植后的 Go 实现必须给出同样的判定。

func TestExtractShareUrl(t *testing.T) {
	messy := "6.94 复制打开抖音，看看【某人的作品】标题 https://v.douyin.com/abc123/ :6pm w@F.BT 11/17 SYm:/"
	got, err := extractShareUrl(messy)
	if err != nil || got != "https://v.douyin.com/abc123" {
		t.Fatalf("从整段口令里取链接: got %q err %v", got, err)
	}
	if _, err := extractShareUrl("没有链接的一段话"); err == nil {
		t.Fatal("无链接应报错")
	}
}

func TestIsVideoUrl(t *testing.T) {
	video := "https://v5-hl-mly-ov.zjcdn.com/d8b059/video/tos/cn/tos-cn-ve-15/oM1514/?a=6383&mime_type=video_mp4&qs=0"
	image := "https://p3-pc-sign.douyinpic.com/tos-cn-i-0813c001/okU6AA5h~tplv-dy-aweme-images:q75.webp?biz_tag=aweme_images"
	if !isVideoUrl(video) {
		t.Fatal("无后缀的 zjcdn 视频链应判为视频")
	}
	if isVideoUrl(image) {
		t.Fatal("douyinpic 原图应判为图片")
	}
	if !isVideoUrl("https://x.com/a.mp4?t=1") || isVideoUrl("https://x.com/a.jpg") {
		t.Fatal("后缀判定错误")
	}
}

func TestSecUidFrom(t *testing.T) {
	if secUidFrom("https://www.douyin.com/user/MS4wLjABAAAAtest123?x=1") != "MS4wLjABAAAAtest123" {
		t.Fatal("从主页链接取 sec_uid")
	}
	if secUidFrom("MS4wLjABAAAAtest123") != "MS4wLjABAAAAtest123" {
		t.Fatal("裸 sec_uid 原样通过")
	}
	if secUidFrom("https://www.douyin.com/video/123") != "" {
		t.Fatal("作品链接不应被误判成主页")
	}
}

func TestDedupeByOrigin(t *testing.T) {
	raw := []string{
		"https://p3.douyinpic.com/obj/100x100/avatar",
		"https://p3-pc-sign.douyinpic.com/tos-cn-i-0813c001/abc~tplv.webp?x=1",
		"https://p9-pc-sign.douyinpic.com/tos-cn-i-0813c001/abc~tplv.webp?x=2",
		"https://p3-pc-sign.douyinpic.com/tos-cn-i-0813c002/def.jpeg",
	}
	got := dedupeByOrigin(raw)
	if len(got) != 2 || !strings.Contains(got[0], "0813c001") || !strings.Contains(got[1], "0813c002") {
		t.Fatalf("按 tos 路径去重并保序: %v", got)
	}
}

func TestPickCleanStream(t *testing.T) {
	media := map[string]any{"streams": []any{
		map[string]any{"url": "https://a/720.watermark", "width": 1280.0, "height": 720.0, "watermark": true},
		map[string]any{"url": "https://a/1080.clean", "width": 1920.0, "height": 1080.0},
		map[string]any{"url": "https://a/540.clean", "width": 540.0, "height": 960.0},
	}}
	if got := asString(pickCleanStream(media)["url"]); got != "https://a/1080.clean" {
		t.Fatalf("应取无水印里分辨率最高的: %s", got)
	}
	onlyMarked := map[string]any{"video": map[string]any{"url": "https://a/marked", "width": 1.0, "height": 1.0, "watermark": true}}
	if got := asString(pickCleanStream(onlyMarked)["url"]); got != "https://a/marked" {
		t.Fatalf("没有干净流时回落到带水印的: %s", got)
	}
	if pickCleanStream(map[string]any{}) != nil {
		t.Fatal("无流应返回 nil")
	}
}

func TestProxifyRoundTrip(t *testing.T) {
	u := "https://p3-pc-sign.douyinpic.com/tos-cn-i-x/a.jpeg?x=1&y=2"
	p := proxifyURL(u)
	if !strings.HasPrefix(p, "/proxy?u=") {
		t.Fatalf("CDN 直链应被改写: %s", p)
	}
	if realURL(p) != u {
		t.Fatalf("改写后应能还原: %s", realURL(p))
	}
	other := "https://example.com/a.jpg"
	if proxifyURL(other) != other || realURL(other) != other {
		t.Fatal("非媒体域不应改写")
	}
	result := map[string]any{
		"webUrl": "https://www.douyin.com/note/1",
		"cover":  u,
		"items":  []any{map[string]any{"url": u, "type": "image"}},
	}
	out := (proxifyMedia(result)).(map[string]any)
	if out["webUrl"] != "https://www.douyin.com/note/1" {
		t.Fatal("webUrl 不应改写")
	}
	if out["cover"] == u {
		t.Fatal("cover 应被改写")
	}
	if got := at(out, "items", 0, "url"); got == u {
		t.Fatal("items.url 应被改写")
	}
}

func TestSafeNameAndStamp(t *testing.T) {
	if safeName(` a/b\c:d*e?f"g<h>i|j `, "x") != "a_b_c_d_e_f_g_h_i_j" {
		t.Fatalf("非法字符替换: %q", safeName(` a/b\c:d*e?f"g<h>i|j `, "x"))
	}
	if safeName("   ", "untitled") != "untitled" || safeName("", "fallback") != "fallback" {
		t.Fatal("空名应回落")
	}
	if stamp() == "" {
		t.Fatal("stamp 不应为空")
	}
}

func TestCollectOrderedURLs(t *testing.T) {
	raw := []byte(`{"a":{"url":"https://x.com/1.jpg"},"list":["https://x.com/2.jpg",{"k":"https://x.com/3.mp4"}],"n":"https://x.com/not-media","dup":"https://x.com/1.jpg"}`)
	got := collectOrderedURLs(raw)
	want := []string{"https://x.com/1.jpg", "https://x.com/2.jpg", "https://x.com/3.mp4"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("按文档顺序收集且去重:\n got %v\nwant %v", got, want)
	}
}

func TestIsNewer(t *testing.T) {
	for _, c := range [][3]string{{"0.2.0", "0.1.9", "true"}, {"0.1.9", "0.2.0", "false"}, {"v0.1.0", "0.1.0", "false"}, {"1.0.0", "0.9.9", "true"}, {"0.1.10", "0.1.9", "true"}} {
		a, b, want := strings.TrimPrefix(c[0], "v"), strings.TrimPrefix(c[1], "v"), c[2] == "true"
		if isNewer(a, b) != want {
			t.Fatalf("isNewer(%s,%s) != %v", a, b, want)
		}
	}
}

// TestLiveParse 走真实网络，默认跳过：TB_LIVE=1 TB_LIVE_NOTE=… TB_LIVE_VIDEO=… go test -run TestLiveParse
func TestLiveParse(t *testing.T) {
	// 需要当天的有效分享链接：旧链接会因上游风控/下架而失败，不能当固定夹具
	if os.Getenv("TB_LIVE") == "" || os.Getenv("TB_LIVE_NOTE") == "" || os.Getenv("TB_LIVE_VIDEO") == "" {
		t.Skip("设 TB_LIVE=1 且 TB_LIVE_NOTE / TB_LIVE_VIDEO 为新的图文与视频分享链接才跑")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cfg := map[string]any{"strategy": "auto"}

	note, err := parseDouyin(ctx, os.Getenv("TB_LIVE_NOTE"), cfg)
	if err != nil {
		t.Fatalf("图文解析: %v", err)
	}
	t.Logf("图文 via=%s 张数=%d kind=%s", note["via"], len(asSlice(note["items"])), note["kind"])

	video, err := parseDouyin(ctx, os.Getenv("TB_LIVE_VIDEO"), cfg)
	if err != nil {
		t.Fatalf("视频解析: %v", err)
	}
	clip := asMap(at(video, "items", 0))
	t.Logf("视频 via=%s %vx%v watermarked=%v", video["via"], clip["width"], clip["height"], clip["watermarked"])

	// 断言产品真正走的那条路径：下载用 Googlebot UA + 抖音 Referer
	raw := asString(clip["url"])
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	req.Header.Set("User-Agent", uaBot)
	req.Header.Set("Referer", douyinReferer)
	req.Header.Set("Range", "bytes=0-1")
	res, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("取流: %v", err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusPartialContent && res.StatusCode != http.StatusOK {
		t.Fatalf("按生产用的 UA+Referer 可取流: HTTP %d", res.StatusCode)
	}

	sec := strAt(video, "author", "secUid")
	if !strings.HasPrefix(sec, "MS4wLjAB") {
		t.Fatalf("单条解析应带作者 sec_uid: %q", sec)
	}
	page, err := authorPosts(ctx, sec, map[string]any{})
	if err != nil {
		t.Fatalf("作品列表: %v", err)
	}
	items := asSlice(page["items"])
	t.Logf("作品列表 %d 条 hasMore=%v", len(items), page["hasMore"])
	if len(items) == 0 {
		t.Fatal("作品列表非空")
	}
}

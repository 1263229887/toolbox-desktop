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

// 与 xiaohongshu_test.go 同一套路：真实 syndication 响应裁剪成夹具，离线断言结构契约。
// 2026-12-14 实测样本（Babylang719 视频帖 + elonmusk 图片帖）。

const xVideoFixture = `{"__typename":"Tweet","id_str":"2131722270351774049","text":"我愿意为你做任何事情😘 https://t.co/pWMs7VQFHD","display_text_range":[0,11],"favorite_count":30243,"retweet_count":1028,"reply_count":69,"user":{"id_str":"2127906514036039680","name":"Babylang","screen_name":"Babylang719","profile_image_url_https":"https://pbs.twimg.com/profile_images/2127907308202258432/OqJ2mxS6_normal.jpg"},"mediaDetails":[{"type":"video","media_url_https":"https://pbs.twimg.com/amplify_video_thumb/2131722177980637184/img/VNJBG-3wXuqoVXWw.jpg","original_info":{"width":2160,"height":3840},"video_info":{"duration_millis":14233,"aspect_ratio":[9,16],"variants":[{"content_type":"application/x-mpegURL","url":"https://video.twimg.com/amplify_video/2131722177980637184/pl/7ozja1C9kTLp6Mvb.m3u8?tag=29"},{"bitrate":632000,"content_type":"video/mp4","url":"https://video.twimg.com/amplify_video/2131722177980637184/vid/avc1/320x568/ntgatdkpNTuzbyNV.mp4?tag=29"},{"bitrate":25128000,"content_type":"video/mp4","url":"https://video.twimg.com/amplify_video/2131722177980637184/vid/avc1/2160x3840/pLZNfNMecuq8jogJ.mp4?tag=29"}]}}]}`

const xPhotoFixture = `{"__typename":"Tweet","id_str":"1349129669258448897","text":"Hey you … Yeah you Queen … https://t.co/LrqdIrbIyd","display_text_range":[0,24],"favorite_count":503553,"user":{"id_str":"44196397","name":"Elon Musk","screen_name":"elonmusk","profile_image_url_https":"https://pbs.twimg.com/profile_images/2122506092437504001/NSS4RHyZ_normal.jpg"},"mediaDetails":[{"type":"photo","media_url_https":"https://pbs.twimg.com/media/ErkSSFgW4AMKude.jpg","original_info":{"width":960,"height":900}}]}`

const xTextOnlyFixture = `{"__typename":"Tweet","id_str":"20","text":"just setting up my twttr","user":{"id_str":"12","name":"jack","screen_name":"jack","profile_image_url_https":"https://pbs.twimg.com/profile_images/12/x.jpg"}}`

func decodeFixture(t *testing.T, raw string) map[string]any {
	t.Helper()
	var d map[string]any
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		t.Fatalf("夹具不是 JSON: %v", err)
	}
	return d
}

func TestIsXLink(t *testing.T) {
	for _, link := range []string{
		"https://x.com/Babylang719/status/2131722270351774049?a=A_ZDhpAL1Tps57J6v_I&s=20",
		"https://twitter.com/elonmusk/status/1349129669258448897",
		"https://x.com/i/status/2131722270351774049",
		"http://t.co/pWMs7VQFHD",
	} {
		if !isXLink(link) {
			t.Fatalf("应识别为 X 链接: %s", link)
		}
	}
	for _, link := range []string{
		"https://v.douyin.com/abc123",
		"https://www.xiaohongshu.com/discovery/item/6b178bbb000000001003daf8",
	} {
		if isXLink(link) {
			t.Fatalf("不应误判为 X 链接: %s", link)
		}
	}
	if got := xIDFromLink("https://x.com/Babylang719/status/2131722270351774049?a=A&s=20"); got != "2131722270351774049" {
		t.Fatalf("取 id: %q", got)
	}
	if got := xIDFromLink("https://x.com/Babylang719/status/2131722270351774049/video/1"); got != "2131722270351774049" {
		t.Fatalf("带 /video/1 的媒体链接也应取到 id: %q", got)
	}
}

// 2026-12-23 实测：目标视频帖（babsugam80759，720x1280，16.864s）；裁剪掉 raw_text.facets 等与契约无关的字段。
const xFxVideoFixture = `{"code":200,"message":"OK","tweet":{"id":"2135195433903542771","text":"A cute woman cleaning on a peaceful afternoon looks so sexy.","likes":41825,"retweets":1451,"replies":135,"author":{"name":"cute girl story","screen_name":"babsugam80759","avatar_url":"https://pbs.twimg.com/profile_images/2128311237775929344/-Xug1qeV_200x200.jpg","id":"2019089047088660480"},"media":{"all":[{"id":"2135195379184611328","url":"https://video.twimg.com/amplify_video/2135195379184611328/vid/avc1/720x1280/6Ke3ZQMQJzFma0XC.mp4?tag=29","thumbnail_url":"https://pbs.twimg.com/media/HaG87X3bAAEIrt7.jpg","duration":16.864,"width":720,"height":1280,"format":"video/mp4","type":"video","formats":[{"url":"https://video.twimg.com/amplify_video/2135195379184611328/pl/rWSksoTtcFsoYkLw.m3u8?tag=29","container":"m3u8"},{"url":"https://video.twimg.com/amplify_video/2135195379184611328/vid/avc1/320x568/9pAbhP57rDXOSzlj.mp4?tag=29","bitrate":632000,"container":"mp4","codec":"h264"},{"url":"https://video.twimg.com/amplify_video/2135195379184611328/vid/avc1/480x852/xeToLvhhMBa4uQBa.mp4?tag=29","bitrate":950000,"container":"mp4","codec":"h264"},{"url":"https://video.twimg.com/amplify_video/2135195379184611328/vid/avc1/720x1280/6Ke3ZQMQJzFma0XC.mp4?tag=29","bitrate":2176000,"container":"mp4","codec":"h264"}]}],"videos":[{"id":"2135195379184611328"}]}}}`

// 2026-10-10 历史样本：elonmusk 图片帖在 fxtwitter 的响应形态（照片 url 自带 ?name=orig）。
const xFxPhotoFixture = `{"code":200,"message":"OK","tweet":{"id":"1349129669258448897","text":"Hey you …\nYeah you Queen …\nYou’re gonna make it! 💕💕","likes":503328,"retweets":93308,"replies":12502,"author":{"name":"Elon Musk","screen_name":"elonmusk","avatar_url":"https://pbs.twimg.com/profile_images/2122506092437504001/NSS4RHyZ_200x200.jpg","id":"44196397"},"media":{"all":[{"type":"photo","id":"1349129665299013635","url":"https://pbs.twimg.com/media/ErkSSFgW4AMKude.jpg?name=orig","width":960,"height":900}],"photos":[{"type":"photo","id":"1349129665299013635","url":"https://pbs.twimg.com/media/ErkSSFgW4AMKude.jpg?name=orig","width":960,"height":900}]},"raw_text":{"text":"Hey you …\nYeah you Queen …\nYou’re gonna make it! 💕💕 https://t.co/LrqdIrbIyd","display_text_range":[0,51]}}}`

// 纯文字帖（jack 的 20 号帖）media 为 null。
const xFxTextOnlyFixture = `{"code":200,"message":"OK","tweet":{"id":"20","text":"just setting up my twttr","likes":324932,"retweets":125143,"replies":19261,"author":{"name":"jack","screen_name":"jack","avatar_url":"https://pbs.twimg.com/profile_images/1661201415899951105/azNjKOSH_200x200.jpg","id":"12"},"media":null,"raw_text":{"text":"just setting up my twttr","display_text_range":[0,24]}}}`

func TestXResultVideo(t *testing.T) {
	result, err := xResultFromSyndication(decodeFixture(t, xVideoFixture), "https://x.com/Babylang719/status/2131722270351774049")
	if err != nil {
		t.Fatalf("视频结果: %v", err)
	}
	if result["platform"] != "twitter" || result["kind"] != "video" || result["id"] != "2131722270351774049" {
		t.Fatalf("平台/类型/id 错误: %v %v %v", result["platform"], result["kind"], result["id"])
	}
	clip := asMap(at(result, "items", 0))
	u := asString(clip["url"])
	if !strings.Contains(u, "2160x3840") || strings.HasSuffix(strings.Split(u, "?")[0], ".m3u8") {
		t.Fatalf("应取码率最高的 mp4 而非 m3u8: %s", u)
	}
	if clip["durationMs"] != 14233 || clip["width"] != 2160 || clip["height"] != 3840 {
		t.Fatalf("时长/尺寸错误: %v", clip)
	}
	if asString(result["title"]) != "我愿意为你做任何事情😘" {
		t.Fatalf("标题应截掉 t.co 尾巴: %q", result["title"])
	}
	if strAt(result, "author", "userId") != "Babylang719" || strAt(result, "author", "nickname") != "Babylang" {
		t.Fatalf("作者错误: %v", result["author"])
	}
	if asString(result["cover"]) == "" {
		t.Fatal("封面不应为空")
	}
}

func TestXResultPhotoAndTextOnly(t *testing.T) {
	result, err := xResultFromSyndication(decodeFixture(t, xPhotoFixture), "https://x.com/elonmusk/status/1349129669258448897")
	if err != nil {
		t.Fatalf("图片结果: %v", err)
	}
	items := asSlice(result["items"])
	if result["kind"] != "image_album" || len(items) != 1 {
		t.Fatalf("图文形态错误: %v %d", result["kind"], len(items))
	}
	if got := asString(at(items, 0, "url")); got != "https://pbs.twimg.com/media/ErkSSFgW4AMKude.jpg" {
		t.Fatalf("图片直链错误: %s", got)
	}
	if _, err := xResultFromSyndication(decodeFixture(t, xTextOnlyFixture), "https://x.com/jack/status/20"); err == nil || !strings.Contains(err.Error(), "没有图片或视频") {
		t.Fatalf("纯文字帖应明确报错而不是空结果: %v", err)
	}
}

func TestXDecodeSyndicationForbidden(t *testing.T) {
	// 2026-12-23 实测：匿名请求一律 403 {"error":"Forbidden."}，以前会被当成帖子 JSON 解出「链接可能已失效」
	_, _, err := xDecodeSyndication(403, `{"error":"Forbidden."}`, "https://x.com/i/status/1")
	if err == nil {
		t.Fatal("403 应报错")
	}
	msg := err.Error()
	if !strings.Contains(msg, "403") || !strings.Contains(msg, "Forbidden") {
		t.Fatalf("应保留 HTTP 状态与接口原话: %q", msg)
	}
	if strings.Contains(msg, "链接可能已失效") {
		t.Fatalf("不能把接口拒绝说成链接失效: %q", msg)
	}
	// 真·帖子不存在时返回的是错误页 HTML
	if _, _, err := xDecodeSyndication(200, "<html>X</html>", "https://x.com/i/status/1"); err == nil {
		t.Fatal("非 JSON 应报错")
	}
}

func TestXResultFxVideo(t *testing.T) {
	result, err := xResultFromFxTwitter(decodeFixture(t, xFxVideoFixture), "https://x.com/babsugam80759/status/2135195433903542771")
	if err != nil {
		t.Fatalf("fxtwitter 视频结果: %v", err)
	}
	if result["platform"] != "twitter" || result["kind"] != "video" || result["id"] != "2135195433903542771" {
		t.Fatalf("平台/类型/id 错误: %v %v %v", result["platform"], result["kind"], result["id"])
	}
	clip := asMap(at(result, "items", 0))
	u := asString(clip["url"])
	if !strings.Contains(u, "720x1280") || strings.Contains(u, ".m3u8") || !strings.HasSuffix(strings.Split(u, "?")[0], ".mp4") {
		t.Fatalf("应取码率最高的 mp4 而非 m3u8: %s", u)
	}
	if clip["durationMs"] != 16864 || clip["width"] != 720 || clip["height"] != 1280 {
		t.Fatalf("时长/尺寸错误: %v", clip)
	}
	if asString(result["title"]) != "A cute woman cleaning on a peaceful afternoon looks so sexy." {
		t.Fatalf("标题错误: %q", result["title"])
	}
	if strAt(result, "author", "userId") != "babsugam80759" || strAt(result, "author", "nickname") != "cute girl story" {
		t.Fatalf("作者错误: %v", result["author"])
	}
	if asString(result["cover"]) != "https://pbs.twimg.com/media/HaG87X3bAAEIrt7.jpg" {
		t.Fatalf("封面错误: %v", result["cover"])
	}
	if result["stats"].(map[string]any)["likedCount"] != 41825 {
		t.Fatalf("互动数错误: %v", result["stats"])
	}
}

func TestXResultFxPhotoAndTextOnly(t *testing.T) {
	result, err := xResultFromFxTwitter(decodeFixture(t, xFxPhotoFixture), "https://x.com/elonmusk/status/1349129669258448897")
	if err != nil {
		t.Fatalf("fxtwitter 图片结果: %v", err)
	}
	items := asSlice(result["items"])
	if result["kind"] != "image_album" || len(items) != 1 {
		t.Fatalf("图文形态错误: %v %d", result["kind"], len(items))
	}
	if got := asString(at(items, 0, "url")); got != "https://pbs.twimg.com/media/ErkSSFgW4AMKude.jpg?name=orig" {
		t.Fatalf("图片直链错误: %s", got)
	}
	if _, err := xResultFromFxTwitter(decodeFixture(t, xFxTextOnlyFixture), "https://x.com/jack/status/20"); err == nil || !strings.Contains(err.Error(), "没有图片或视频") {
		t.Fatalf("纯文字帖应明确报错而不是空结果: %v", err)
	}
}

func TestXResultFxNoMp4(t *testing.T) {
	d := decodeFixture(t, `{"code":200,"message":"OK","tweet":{"id":"1","text":"x","media":{"all":[{"type":"video","url":"https://video.twimg.com/a/pl/x.m3u8?tag=29","duration":1.5,"width":10,"height":10,"formats":[{"url":"https://video.twimg.com/a/pl/x.m3u8?tag=29","container":"m3u8"}]}]}}}`)
	if _, err := xResultFromFxTwitter(d, "https://x.com/i/status/1"); err == nil || !strings.Contains(err.Error(), "m3u8") {
		t.Fatalf("只有 m3u8 时应明确报错: %v", err)
	}
}

func TestXTwimgHeadersAndProxy(t *testing.T) {
	video := "https://video.twimg.com/amplify_video/1/vid/avc1/720x1280/a.mp4?tag=29"
	photo := "https://pbs.twimg.com/media/ErkSSFgW4AMKude.jpg"
	for _, u := range []string{video, photo} {
		h := headersForMedia(u)
		if h["User-Agent"] != uaDesktopX || h["Referer"] != xReferer {
			t.Fatalf("twimg 应走桌面 UA + X Referer（带抖音头视频域直接 403）: %v", h)
		}
		p := proxifyURL(u)
		if p == u || realURL(p) != u {
			t.Fatalf("twimg 直链应走内置代理且能还原: %s", p)
		}
	}
	dy := "https://p3.douyinpic.com/a.jpg"
	if got := headersForMedia(dy)["Referer"]; got != douyinReferer {
		t.Fatalf("抖音链路不能受影响: %s", got)
	}
}

// 真实链路：TB_LIVE=1 TB_LIVE_X='https://x.com/…/status/…' go test -run TestLiveX -v
func TestLiveX(t *testing.T) {
	link := os.Getenv("TB_LIVE_X")
	if os.Getenv("TB_LIVE") == "" || link == "" {
		t.Skip("设 TB_LIVE=1 且 TB_LIVE_X 为 X 帖子链接才跑")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	result, err := parseDouyin(ctx, link, map[string]any{})
	if err != nil {
		t.Fatalf("解析: %v", err)
	}
	clip := asMap(at(result, "items", 0))
	via := asString(result["via"])
	if result["platform"] != "twitter" || (via != "x:syndication" && via != "x:fxtwitter") || clip == nil {
		t.Fatalf("结果形态错误: %v", result)
	}
	t.Logf("via=%s kind=%s title=%s url=%s", result["via"], result["kind"], result["title"], clip["url"])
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

func TestXProxyScope(t *testing.T) {
	for host, useProxy := range map[string]bool{
		"cdn.syndication.twimg.com": true, "video.twimg.com": true, "pbs.twimg.com": true,
		"api.fxtwitter.com": true,
		"t.co":              true, "x.com": true, "mobile.twitter.com": true,
		"www.douyin.com": false, "www.xiaohongshu.com": false, "localhost": false,
		"notx.com": false, "twimg.com.example.org": false, "fxtwitter.com": false, "api.fxtwitter.com.evil.org": false,
	} {
		if isXHost(host) != useProxy {
			t.Errorf("%s 代理选择错误", host)
		}
	}
}

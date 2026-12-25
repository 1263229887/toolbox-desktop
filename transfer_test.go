package main

import (
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTransferSession(t *testing.T) {
	s := &transferSession{dir: t.TempDir()}
	srv := httptest.NewUnstartedServer(nil)
	srv.Config.Handler = s.routes(srv.Listener.Addr().String(), "/secret/")
	srv.Start()
	defer srv.Close()
	request := func(method, path, body string, status int) string {
		t.Helper()
		req, err := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if method == "POST" {
			req.Header.Set("X-Toolbox", "file")
		}
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != status {
			t.Fatalf("%s: %d %v", path, res.StatusCode, err)
		}
		return string(data)
	}
	request("GET", "/files", "", 404)
	request("GET", "/secret/", "", 200)
	for _, bad := range []string{"../escape", ".hidden", "a/b", "C:\\file", ""} {
		request("POST", "/secret/upload?name="+url.QueryEscape(bad), "x", 400)
	}
	for _, body := range []string{"original", "duplicate"} {
		request("POST", "/secret/upload?name="+url.QueryEscape("测试.txt"), body, 201)
	}
	for name, want := range map[string]string{"测试.txt": "original", "测试 (1).txt": "duplicate"} {
		data, err := os.ReadFile(filepath.Join(s.dir, name))
		if err != nil || string(data) != want {
			t.Fatal(name, err)
		}
	}
	if strings.TrimSpace(request("GET", "/secret/files", "", 200)) != "[]" {
		t.Fatal("收到的文件不应自动共享")
	}
	if err := s.share(filepath.Join(s.dir, "测试.txt")); err != nil {
		t.Fatal(err)
	}
	list := request("GET", "/secret/files", "", 200)
	if !strings.Contains(list, "测试.txt") || strings.Contains(list, s.dir) {
		t.Fatal(list)
	}
	if request("GET", "/secret/file/"+s.shared[0].ID, "", 200) != "original" {
		t.Fatal("下载内容不一致")
	}
	request("GET", "/secret/file/other", "", 404)
}

func TestTransferTextMessages(t *testing.T) {
	s := &transferSession{dir: t.TempDir()}
	srv := httptest.NewUnstartedServer(nil)
	srv.Config.Handler = s.routes(srv.Listener.Addr().String(), "/secret/")
	srv.Start()
	defer srv.Close()
	post := func(path, marker, body string) *http.Response {
		t.Helper()
		req, err := http.NewRequest("POST", srv.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if marker != "" {
			req.Header.Set("X-Toolbox", marker)
		}
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res
	}
	if res := post("/secret/message", "", "hi"); res.StatusCode != 400 {
		t.Fatalf("缺少请求标识应拒绝，got %d", res.StatusCode)
	}
	if res := post("/secret/message", "text", "   "); res.StatusCode != 400 {
		t.Fatalf("空白文字应拒绝，got %d", res.StatusCode)
	}
	oversize := strings.Repeat("字", maxTransferText+1)
	if res := post("/secret/message", "text", oversize); res.StatusCode != 400 {
		t.Fatalf("超长文字应拒绝，got %d", res.StatusCode)
	}
	if res := post("/secret/message", "text", "手机发来的文字"); res.StatusCode != 201 {
		t.Fatalf("手机文字应成功，got %d", res.StatusCode)
	}
	// 文件与文字共用时间线：上面已通过 HTTP 发出手机文字（seq 1），随后共享文件（seq 2）、
	// 电脑文字（seq 3）、手机文字（seq 4）；messages 应按发送先后给出。
	if err := os.WriteFile(filepath.Join(s.dir, "a.txt"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.share(filepath.Join(s.dir, "a.txt")); err != nil {
		t.Fatal(err)
	}
	if err := s.addText("pc", "第一条文字"); err != nil {
		t.Fatal(err)
	}
	if err := s.addText("phone", "第二条文字"); err != nil {
		t.Fatal(err)
	}
	msgs := s.snapshot()["messages"].([]transferMessage)
	if len(msgs) != 4 {
		t.Fatalf("消息条数不符：%+v", msgs)
	}
	if msgs[0].Kind != "text" || msgs[0].From != "phone" || msgs[1].Kind != "file" || msgs[1].From != "pc" || msgs[2].Kind != "text" || msgs[2].From != "pc" || msgs[3].Kind != "text" || msgs[3].From != "phone" {
		t.Fatalf("消息顺序不符：%+v", msgs)
	}
	if msgs[2].Text != "第一条文字" || msgs[3].Text != "第二条文字" {
		t.Fatalf("文字内容不符：%+v", msgs)
	}
	// HTTP 读取 messages 时，时间线上应同时含文字与已共享文件
	req, _ := http.NewRequest("GET", srv.URL+"/secret/messages", nil)
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var got []transferMessage
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 || got[0].Text != "手机发来的文字" || got[1].Name != "a.txt" || got[2].Text != "第一条文字" || got[3].Text != "第二条文字" {
		t.Fatalf("HTTP messages 不符：%+v", got)
	}
}

func TestTransferPreviewKinds(t *testing.T) {
	s := &transferSession{dir: t.TempDir()}
	srv := httptest.NewUnstartedServer(nil)
	srv.Config.Handler = s.routes(srv.Listener.Addr().String(), "/secret/")
	srv.Start()
	defer srv.Close()
	// 上传一张图、一个视频与一个普通文件：只有前两者带 preview 标记，普通文件不带
	for _, name := range []string{"photo.PNG", "clip.mp4", "doc.pdf"} {
		req, _ := http.NewRequest("POST", srv.URL+"/secret/upload?name="+url.QueryEscape(name), strings.NewReader("x"))
		req.Header.Set("X-Toolbox", "file")
		res, err := srv.Client().Do(req)
		if err != nil || res.StatusCode != 201 {
			t.Fatalf("上传 %s 失败：%v %v", name, err, res)
		}
		res.Body.Close()
	}
	req, _ := http.NewRequest("GET", srv.URL+"/secret/messages", nil)
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var got []transferMessage
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"photo.PNG": "image", "clip.mp4": "video", "doc.pdf": ""}
	for _, m := range got {
		if m.Kind != "file" {
			t.Fatalf("意外条目：%+v", m)
		}
		if m.Preview != want[m.Name] {
			t.Fatalf("%s 的 preview=%q，期望 %q", m.Name, m.Preview, want[m.Name])
		}
		if m.Mime == "" {
			t.Fatalf("%s 缺 mime", m.Name)
		}
	}
	// 手机端 inline 读取自己刚上传的图，应为 inline 而不是 attachment
	id := got[0].ID
	req2, _ := http.NewRequest("GET", srv.URL+"/secret/file/"+id+"?inline=1", nil)
	res2, err := srv.Client().Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	defer res2.Body.Close()
	if res2.StatusCode != 200 || !strings.HasPrefix(res2.Header.Get("Content-Type"), "image/") || !strings.HasPrefix(res2.Header.Get("Content-Disposition"), "inline") {
		t.Fatalf("inline 响应头不符：%d %q %q", res2.StatusCode, res2.Header.Get("Content-Type"), res2.Header.Get("Content-Disposition"))
	}
	// 默认（不带 inline）仍按下载处理
	req3, _ := http.NewRequest("GET", srv.URL+"/secret/file/"+id, nil)
	res3, err := srv.Client().Do(req3)
	if err != nil {
		t.Fatal(err)
	}
	defer res3.Body.Close()
	if !strings.HasPrefix(res3.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("默认应为 attachment：%q", res3.Header.Get("Content-Disposition"))
	}
}

func TestTransferFileOriginGuard(t *testing.T) {
	for origin, want := range map[string]bool{
		"":                      true,
		"wails://localhost":     true,
		"http://localhost:9245": true,
		"http://127.0.0.1:9245": true,
		"https://evil.example":  false,
		"http://localhost.evil": false,
		"file://":               false,
	} {
		if got := isLocalAppOrigin(origin); got != want {
			t.Fatalf("isLocalAppOrigin(%q)=%v，期望 %v", origin, got, want)
		}
	}
}

func TestWorkspaceRejectsInvalidTargets(t *testing.T) {
	for _, target := range []string{"file:///etc/hosts", "javascript:alert(1)", "https://", "-x"} {
		if _, err := workspaceAction(map[string]any{"kind": "bookmark", "id": "abc", "target": target}); err == nil {
			t.Fatal(target)
		}
	}
}

// TestTransferPhonePickers 锁定手机页的双文件入口：相册入口必须带 accept 才会在 Android
// 微信弹出图片/视频选择器；两个入口都不得带 multiple，否则部分安卓微信从相册选图后不触发
// change。改成单入口或把 hidden 重新挂回 input 都会让相册上传在真机上失效。
func TestTransferPhonePickers(t *testing.T) {
	page := string(phonePage)
	if !strings.Contains(page, `<input type="file" accept="image/*,video/*" class="pick-file" id="pickMedia"`) {
		t.Fatal("缺少带 accept 的相册入口 pickMedia")
	}
	if !strings.Contains(page, `<input type="file" class="pick-file" id="pickFile"`) {
		t.Fatal("缺少不带 accept 的文件入口 pickFile")
	}
	if strings.Contains(page, "<input type=\"file\" hidden") || strings.Contains(page, "multiple id=\"pick") {
		t.Fatal("文件选择器不能回到 hidden/multiple 写法")
	}
	if !strings.Contains(page, "attachBtn.onclick = () => pickMedia.click()") || !strings.Contains(page, "attachFileBtn.onclick = () => pickFile.click()") {
		t.Fatal("两个入口按钮必须各自触发对应的 input")
	}
}

// TestTransferUploadMultipart 锁定原生 App 端的 uni.uploadFile 只能发 multipart/form-data：
// 服务端用同一个 upload 端点接住，按 query 的 name 或 part 的 filename 基名落盘，
// 路径分量（如 Windows 反斜杠路径）要被剥掉，不能被当成目录穿越。
func TestTransferUploadMultipart(t *testing.T) {
	s := &transferSession{dir: t.TempDir()}
	srv := httptest.NewUnstartedServer(nil)
	srv.Config.Handler = s.routes(srv.Listener.Addr().String(), "/secret/")
	srv.Start()
	defer srv.Close()

	postMultipart := func(queryName, filename, partName, content string) *http.Response {
		t.Helper()
		var buf strings.Builder
		mw := multipart.NewWriter(&buf)
		if filename != "" {
			h := make(map[string][]string)
			h["Content-Disposition"] = []string{fmt.Sprintf(`form-data; name=%q; filename="%s"`, partName, filename)}
			h["Content-Type"] = []string{"application/octet-stream"}
			pw, err := mw.CreatePart(h)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := pw.Write([]byte(content)); err != nil {
				t.Fatal(err)
			}
		} else {
			if err := mw.WriteField(partName, content); err != nil {
				t.Fatal(err)
			}
		}
		if err := mw.Close(); err != nil {
			t.Fatal(err)
		}
		u := srv.URL + "/secret/upload"
		if queryName != "" {
			u += "?name=" + url.QueryEscape(queryName)
		}
		req, err := http.NewRequest("POST", u, strings.NewReader(buf.String()))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("X-Toolbox", "file")
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res
	}

	if res := postMultipart("", "", "", ""); res.StatusCode != 400 {
		t.Fatalf("没有文件 part 应返回 400，got %d", res.StatusCode)
	}
	if res := postMultipart("../evil.png", "", "file", "x"); res.StatusCode != 400 {
		t.Fatalf("非法 query 文件名应返回 400，got %d", res.StatusCode)
	}
	// part 的 filename 只取基名：带 ../ 也只落到会话目录里的 evil.png，不会越界
	if res := postMultipart("", "../evil.png", "file", "x"); res.StatusCode != 201 {
		t.Fatalf("带路径的 filename 应剥成基名后落盘，got %d", res.StatusCode)
	}
	if _, err := os.Stat(filepath.Join(s.dir, "evil.png")); err != nil {
		t.Fatalf("evil.png 应落在会话目录内：%v", err)
	}
	// 正常 multipart：query 给名，body 是文件流
	if res := postMultipart("photo.png", "photo.png", "file", "PNGDATA"); res.StatusCode != 201 {
		t.Fatalf("multipart 上传应 201，got %d", res.StatusCode)
	}
	if data, err := os.ReadFile(filepath.Join(s.dir, "photo.png")); err != nil || string(data) != "PNGDATA" {
		t.Fatalf("multipart 落盘内容不符：%v %q", err, string(data))
	}
	// 只给 part filename（Mock 客户端带路径）时应剥掉目录只留基名
	if res := postMultipart("", `C:\Users\me\clip.mp4`, "file", "MP4DATA"); res.StatusCode != 201 {
		t.Fatalf("filename 上传应 201，got %d", res.StatusCode)
	}
	if data, err := os.ReadFile(filepath.Join(s.dir, "clip.mp4")); err != nil || string(data) != "MP4DATA" {
		t.Fatalf("filename 剥路径后落盘不符：%v %q", err, string(data))
	}
	// 记录一条 received 并带预览类型
	s.mu.Lock()
	n := len(s.received)
	var last transferMessage
	if n > 0 {
		f := s.received[n-1]
		last = transferMessage{Name: f.Name, Preview: f.Preview}
	}
	s.mu.Unlock()
	if n < 2 || last.Name != "clip.mp4" || last.Preview != "video" {
		t.Fatalf("received 记录不符：n=%d %+v", n, last)
	}
}

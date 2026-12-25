package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type recorder struct {
	mu     sync.Mutex
	events []struct {
		channel string
		data    map[string]any
	}
}

// withSink 把应用内事件接到录制器上，测试据此断言界面会收到什么
func withSink(t *testing.T) *recorder {
	t.Helper()
	r := &recorder{}
	emitSink = func(channel string, v any) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.events = append(r.events, struct {
			channel string
			data    map[string]any
		}{channel, asMap(v)})
	}
	t.Cleanup(func() { emitSink = nil })
	return r
}

func (r *recorder) waitFor(t *testing.T, done func(channel string, data map[string]any) bool) map[string]any {
	t.Helper()
	deadline := time.Now().Add(150 * time.Second)
	for {
		r.mu.Lock()
		for _, e := range r.events {
			if done(e.channel, e.data) {
				r.mu.Unlock()
				return e.data
			}
		}
		r.mu.Unlock()
		if time.Now().After(deadline) {
			t.Fatal("等待事件超时")
		}
		time.Sleep(30 * time.Millisecond)
	}
}

// waitFinal 等一次运行结束（非 running 状态）
func (r *recorder) waitFinal(t *testing.T) map[string]any {
	return r.waitFor(t, func(channel string, data map[string]any) bool {
		return channel == "run:status" && asString(data["state"]) != "running"
	})
}

func (r *recorder) lines() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []string{}
	for _, e := range r.events {
		if e.channel == "run:line" {
			out = append(out, asString(e.data["text"]))
		}
	}
	return strings.Join(out, "\n")
}

// shellStep 造一个执行任意 shell 的步骤
func shellStep(script string) runStep {
	return runStep{title: "shell", run: func(ctx context.Context) error {
		runner.Lock()
		run := runner.active
		runner.Unlock()
		return runExec(ctx, run, exec.Command("bash", "-c", script), "测试命令")
	}}
}

func TestStartRunSuccessAndOutput(t *testing.T) {
	r := withSink(t)
	if err := startRun("web", "成功路径", []runStep{
		shellStep("echo 标准输出一行; echo 标准错误一行 1>&2"),
		shellStep("printf '无换行的尾巴'"),
	}); err != nil {
		t.Fatal(err)
	}
	final := r.waitFinal(t)
	if final["state"] != "done" {
		t.Fatalf("应成功结束: %v", final)
	}
	got := r.lines()
	for _, want := range []string{"── shell ──", "标准输出一行", "标准错误一行", "无换行的尾巴"} {
		if !strings.Contains(got, want) {
			t.Fatalf("输出里缺少 %q:\n%s", want, got)
		}
	}
	if hasActiveRun() {
		t.Fatal("结束后不应还有活动任务")
	}
}

func TestStartRunFailureStopsChain(t *testing.T) {
	r := withSink(t)
	reached := false
	if err := startRun("web", "失败路径", []runStep{
		shellStep("echo 开始; exit 3"),
		{title: "不该执行", run: func(ctx context.Context) error { reached = true; return nil }},
	}); err != nil {
		t.Fatal(err)
	}
	final := r.waitFinal(t)
	if final["state"] != "failed" || !strings.Contains(asString(final["error"]), "退出码 3") {
		t.Fatalf("应带着退出码失败: %v", final)
	}
	if reached {
		t.Fatal("失败后不应继续执行后续步骤")
	}
	if !strings.Contains(r.lines(), "✗") {
		t.Fatal("失败原因应写进输出")
	}
}

func TestStopRunKillsProcess(t *testing.T) {
	r := withSink(t)
	marker := filepath.Join(t.TempDir(), "still-here")
	if err := startRun("web", "可停止", []runStep{
		shellStep(fmt.Sprintf("sleep 30; touch %q", marker)),
	}); err != nil {
		t.Fatal(err)
	}
	r.waitFor(t, func(channel string, data map[string]any) bool { return channel == "run:status" })
	time.Sleep(300 * time.Millisecond)
	stopRun()
	final := r.waitFinal(t)
	if final["state"] != "stopped" {
		t.Fatalf("停止后状态应为 stopped: %v", final)
	}
	if hasActiveRun() {
		t.Fatal("停止后不应还有活动任务")
	}
	time.Sleep(500 * time.Millisecond)
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("进程应已被结束")
	}
}

func TestStartRunRejectsConcurrent(t *testing.T) {
	_ = withSink(t)
	if err := startRun("web", "占用", []runStep{shellStep("sleep 5")}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if err := startRun("admin", "第二个", []runStep{shellStep("echo hi")}); err == nil {
		t.Fatal("同一时刻只允许一个任务")
	}
	stopRun()
}

// fakeSite 是按记忆里的契约写的假交付站：POST /upload（multipart 字段 file）、GET / 列表、GET /download
type fakeSite struct {
	mu      sync.Mutex
	files   map[string][]byte
	oldHTML bool // 只留 href 解析（模板改过一次之后的形态）
}

func (s *fakeSite) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/upload":
			file, header, err := r.FormFile("file")
			if err != nil {
				http.Error(w, "缺少 file 字段", http.StatusBadRequest)
				return
			}
			body, _ := io.ReadAll(file)
			s.mu.Lock()
			s.files[header.Filename] = body
			s.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"success":true,"msg":"上传成功: %s (%d)"}`, header.Filename, len(body))
		case r.URL.Path == "/":
			s.mu.Lock()
			names := []string{}
			for name := range s.files {
				names = append(names, name)
			}
			s.mu.Unlock()
			var b strings.Builder
			b.WriteString("<html><body>")
			for _, name := range names {
				if !s.oldHTML {
					fmt.Fprintf(&b, `<span class="file-name">%s</span>`, name)
				}
				fmt.Fprintf(&b, `<a href="/download/%s" download>下载</a>`, name)
			}
			b.WriteString("</body></html>")
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, b.String())
		case strings.HasPrefix(r.URL.Path, "/download/"):
			name := strings.TrimPrefix(r.URL.Path, "/download/")
			s.mu.Lock()
			body, ok := s.files[name]
			s.mu.Unlock()
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.Write(body)
		case r.Method == http.MethodHead:
			// 真实交付站上 HEAD 会超时；这里显式失败，确保实现没有偷偷用 HEAD
			http.Error(w, "HEAD not supported", http.StatusMethodNotAllowed)
		default:
			http.NotFound(w, r)
		}
	})
}

func writeTempZip(t *testing.T, dir, name string, size int) []byte {
	t.Helper()
	buf := make([]byte, size)
	if _, err := rand.Read(buf); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), buf, 0o644); err != nil {
		t.Fatal(err)
	}
	return buf
}

func TestUploadProdBothListTemplates(t *testing.T) {
	for _, oldHTML := range []bool{false, true} {
		t.Run(fmt.Sprintf("旧模板=%v", oldHTML), func(t *testing.T) {
			r := withSink(t)
			site := &fakeSite{files: map[string][]byte{"pru-selftest.txt": []byte("x")}, oldHTML: oldHTML}
			srv := httptest.NewServer(site.handler())
			defer srv.Close()
			dir := t.TempDir()
			content := writeTempZip(t, dir, "dist-web-pro.zip", 300000)
			if err := uploadProdTo(context.Background(), srv.URL+"/", dir, projectSpec{ID: "web", ZipPrefix: "dist-web"}); err != nil {
				t.Fatalf("上传: %v", err)
			}
			site.mu.Lock()
			got := site.files["dist-web-pro.zip"]
			site.mu.Unlock()
			if !bytes.Equal(got, content) {
				t.Fatal("交付站收到的内容应与本地一致")
			}
			if len(site.files) != 2 {
				t.Fatalf("上传字段名或文件名不对，落盘成了: %v", site.files)
			}
			if !strings.Contains(r.lines(), "回传校验一致") {
				t.Fatalf("应有校验成功的输出:\n%s", r.lines())
			}
		})
	}
}

func TestUploadProdDetectsCorruption(t *testing.T) {
	_ = withSink(t)
	// 上传与列表正常，唯独回传下载给了损坏内容
	shared := &fakeSite{files: map[string][]byte{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/download/") {
			w.Write([]byte("corrupted"))
			return
		}
		shared.handler().ServeHTTP(w, r)
	}))
	defer srv.Close()
	dir := t.TempDir()
	writeTempZip(t, dir, "dist-admin-pro.zip", 2000)
	err := uploadProdTo(context.Background(), srv.URL, dir, projectSpec{ID: "admin", ZipPrefix: "dist-admin"})
	if err == nil || !strings.Contains(err.Error(), "MD5 不一致") {
		t.Fatalf("回传损坏应报错: %v", err)
	}
}

func TestUploadProdMissingZip(t *testing.T) {
	_ = withSink(t)
	err := uploadProdTo(context.Background(), "http://127.0.0.1:1", t.TempDir(), projectSpec{ID: "web", ZipPrefix: "dist-web"})
	if err == nil || !strings.Contains(err.Error(), "请先打包") {
		t.Fatalf("缺包应提示先打包: %v", err)
	}
}

func TestLauncherStatusAndValidation(t *testing.T) {
	svc := &LauncherService{}
	st, err := svc.Status()
	if err != nil {
		t.Fatal(err)
	}
	if len(st["projects"].([]map[string]any)) != len(projects) || asMap(st["active"]) != nil {
		t.Fatalf("应列出两个项目且无活动任务: %v", st)
	}
	if err := svc.Run("nobody", "test-build"); err == nil {
		t.Fatal("未知项目应报错")
	}
	if err := svc.SetProdBase("ftp://x"); err == nil {
		t.Fatal("非 http 地址应拒绝")
	}
}

// TestLiveLauncherBuild 真跑一次「只打包测试包」（不发布）。默认跳过：TB_LIVE=1
func TestLiveLauncherBuild(t *testing.T) {
	if os.Getenv("TB_LIVE") == "" {
		t.Skip("设 TB_LIVE=1 才跑真实打包")
	}
	r := withSink(t)
	svc := &LauncherService{}
	if err := svc.Run("admin", "test-build"); err != nil {
		t.Fatal(err)
	}
	final := r.waitFinal(t)
	if final["state"] != "done" {
		t.Fatalf("打包应成功: %v\n%s", final, r.lines())
	}
	lines := r.lines()
	for _, want := range []string{"打包完成", "dist-admin-test.zip"} {
		if !strings.Contains(lines, want) {
			t.Fatalf("输出里缺少 %q:\n%s", want, lines)
		}
	}
}

func TestStripControl(t *testing.T) {
	cases := map[string]string{
		"transforming...\x1b[2K\x1b[1G✓ 2204 modules":  "transforming...✓ 2204 modules",
		"\x1b[32m✓ built\x1b[0m in 452ms":               "✓ built in 452ms",
		"\x1b]0;vite title\x07[build:test] 开始构建": "[build:test] 开始构建",
		"带制表符\t和 emoji 🚀 保留":                    "带制表符\t和 emoji 🚀 保留",
		"按键回询\x1b[?25l后无残留\x01":                  "按键回询后无残留",
	}
	for in, want := range cases {
		if got := stripControl(in); got != want {
			t.Errorf("stripControl(%q) = %q, want %q", in, got, want)
		}
	}
}

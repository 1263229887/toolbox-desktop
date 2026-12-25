package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAndroidVersionOf(t *testing.T) {
	cases := map[string]string{
		"toolbox-android-0.2.1.apk": "0.2.1",
		"toolbox-android-1.0.0.apk": "1.0.0",
		"random.apk":                "",
		"toolbox-android-.apk":      "",
	}
	for name, want := range cases {
		if got := androidVersionOf(name); got != want {
			t.Fatalf("androidVersionOf(%q)=%q，期望 %q", name, got, want)
		}
	}
}

func TestAndroidImportAndServe(t *testing.T) {
	tmp := t.TempDir()
	// 用临时目录冒充数据目录，避免污染真实 dataDir
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("HOME", tmp)

	src := filepath.Join(tmp, "下载.apk")
	if err := os.WriteFile(src, []byte("APKDATA-123"), 0o644); err != nil {
		t.Fatal(err)
	}
	apk, err := importAndroidApk(src)
	if err != nil {
		t.Fatal(err)
	}
	if apk.Version == "" || apk.Source != "data" {
		t.Fatalf("导入结果不符：%+v", apk)
	}
	if !strings.HasPrefix(apk.Name, "toolbox-android-") {
		t.Fatalf("导入后应统一命名：%s", apk.Name)
	}
	if data, err := os.ReadFile(apk.path); err != nil || string(data) != "APKDATA-123" {
		t.Fatalf("落盘内容不符：%v %q", err, string(data))
	}

	s := &androidShareSession{apk: *apk, prefix: "/tok/"}
	srv := httptest.NewServer(s.routes())
	defer srv.Close()

	res, err := http.Get(srv.URL + "/tok/")
	if err != nil {
		t.Fatal(err)
	}
	body := make([]byte, 4096)
	n, _ := res.Body.Read(body)
	res.Body.Close()
	page := string(body[:n])
	if res.StatusCode != 200 || !strings.Contains(page, "下载安装包") || !strings.Contains(page, "/tok/apk") {
		t.Fatalf("落地页不符：%d %q", res.StatusCode, page)
	}

	res2, err := http.Get(srv.URL + "/tok/apk")
	if err != nil {
		t.Fatal(err)
	}
	data := make([]byte, 64)
	n2, _ := res2.Body.Read(data)
	res2.Body.Close()
	if res2.StatusCode != 200 || string(data[:n2]) != "APKDATA-123" {
		t.Fatalf("APK 下载不符：%d %q", res2.StatusCode, string(data[:n2]))
	}
	if ct := res2.Header.Get("Content-Type"); ct != "application/vnd.android.package-archive" {
		t.Fatalf("Content-Type 不符：%q", ct)
	}
	if cd := res2.Header.Get("Content-Disposition"); !strings.Contains(cd, "attachment") || !strings.Contains(cd, ".apk") {
		t.Fatalf("Content-Disposition 不符：%q", cd)
	}

	// 非口令前缀一律 404，避免变成目录浏览或探针
	for _, p := range []string{"/", "/other/", "/tok", "/tok/../etc/passwd"} {
		r, err := http.Get(srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		if r.StatusCode == 200 && p != "/tok/" {
			t.Fatalf("%s 不应返回 200（got %d）", p, r.StatusCode)
		}
	}
}

func TestAndroidLandingPage(t *testing.T) {
	page := androidLandingPage(androidApk{Name: "toolbox-android-0.2.1.apk", Version: "0.2.1", Size: 35317703}, "/abc/apk")
	if !strings.Contains(page, "版本 0.2.1") || !strings.Contains(page, "33.7 MB") || !strings.Contains(page, `href="/abc/apk"`) {
		t.Fatalf("落地页内容不符：%s", page)
	}
}

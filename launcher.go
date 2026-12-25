package main

import (
	"context"
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type projectSpec struct {
	ID         string
	Name       string
	DefaultDir string
	ZipPrefix  string // 包名 = ZipPrefix + "-test.zip" / "-pro.zip"，固定不加版本号
}

var projects = []projectSpec{
	{"web", "通关宝前台", "/Users/css/Documents/projects/company-projects/tongguanbao/tongguanbao-web", "dist-web"},
	{"admin", "通关宝后管", "/Users/css/Documents/projects/company-projects/tongguanbao/tongguanbao-admin", "dist-admin"},
}

const prodUploadBaseDefault = "http://192.168.70.199:18888"

// 交付站的局域网客户端：读响应头 5s、整体 3 分钟上限
var lanClient = &http.Client{
	Timeout: 3 * time.Minute,
	Transport: func() *http.Transport {
		t := http.DefaultTransport.(*http.Transport).Clone()
		t.Proxy = nil // 交付站在内网，系统代理只会碍事（curl --noproxy '*' 的同义）
		t.ResponseHeaderTimeout = 5 * time.Second
		return t
	}(),
}

type LauncherService struct{}

func specByID(id string) (projectSpec, error) {
	for _, p := range projects {
		if p.ID == id {
			return p, nil
		}
	}
	return projectSpec{}, errors.New("未知的项目：" + id)
}

func projectDir(spec projectSpec) (string, error) {
	cfg, err := readSettings()
	if err != nil {
		return "", err
	}
	if dir := strAt(cfg, "projects", spec.ID); dir != "" {
		return dir, nil
	}
	return spec.DefaultDir, nil
}

type zipInfo struct {
	Name    string `json:"name"`
	Exists  bool   `json:"exists"`
	Size    int64  `json:"size"`
	ModTime string `json:"modTime"`
}

func describeZip(dir, name string) zipInfo {
	info := zipInfo{Name: name}
	st, err := os.Stat(filepath.Join(dir, name))
	if err != nil {
		return info
	}
	info.Exists, info.Size, info.ModTime = true, st.Size(), st.ModTime().Format("2006-01-02 15:04")
	return info
}

// Status 返回两个项目的目录与现有产物，以及当前是否有任务在跑
func (l *LauncherService) Status() (map[string]any, error) {
	cfg, err := readSettings()
	if err != nil {
		return nil, err
	}
	list := []map[string]any{}
	for _, spec := range projects {
		dir, err := projectDir(spec)
		if err != nil {
			return nil, err
		}
		st, statErr := os.Stat(dir)
		list = append(list, map[string]any{
			"id":               spec.ID,
			"name":             spec.Name,
			"dir":              dir,
			"dirExists":        statErr == nil && st.IsDir(),
			"hasDeploySecrets": fileExists(filepath.Join(dir, ".deploy-secrets")),
			"testZip":          describeZip(dir, spec.ZipPrefix+"-test.zip"),
			"prodZip":          describeZip(dir, spec.ZipPrefix+"-pro.zip"),
		})
	}
	runner.Lock()
	active := map[string]any(nil)
	if runner.active != nil {
		active = map[string]any{"id": runner.active.id, "project": runner.active.project, "title": runner.active.title, "startedAt": runner.active.started.UnixMilli()}
	}
	runner.Unlock()
	base := asString(orVal(cfg["prodUploadBase"], prodUploadBaseDefault))
	return map[string]any{"projects": list, "active": active, "prodUploadBase": base}, nil
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

func (l *LauncherService) Stop() error {
	stopRun()
	return nil
}

func (l *LauncherService) SetProjectDir(id, dir string) (map[string]any, error) {
	if dir != "" {
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			return nil, errors.New("目录不存在或不是文件夹")
		}
	}
	cfg, err := readSettings()
	if err != nil {
		return nil, err
	}
	next := map[string]any{}
	for k, v := range asMap(cfg["projects"]) {
		next[k] = v
	}
	if dir == "" {
		delete(next, id)
	} else {
		next[id] = dir
	}
	if _, err := writeSettings(map[string]any{"projects": next}); err != nil {
		return nil, err
	}
	return l.Status()
}

func (l *LauncherService) SetProdBase(base string) error {
	base = strings.TrimSpace(base)
	if base != "" {
		if !isHTTPURL(base) {
			return errors.New("交付站地址需以 http:// 或 https:// 开头")
		}
		base = strings.TrimRight(base, "/")
	}
	_, err := writeSettings(map[string]any{"prodUploadBase": base})
	return err
}

/**
 * action:
 *   test-build    只打包测试包         pnpm build:test
 *   test-release  打包并发测试         pnpm build:test + pnpm deploy:test
 *   prod-build    只打包生产包         pnpm build:prod
 *   prod-release  打包并上传生产包     pnpm build:prod + 上传交付站
 *   prod-upload   上传现有生产包       不构建
 */
func (l *LauncherService) Run(projectID, action string) error {
	spec, err := specByID(projectID)
	if err != nil {
		return err
	}
	dir, err := projectDir(spec)
	if err != nil {
		return err
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return fmt.Errorf("项目目录不存在：%s（点「更换目录」重新选择）", dir)
	}
	build := func(script, desc string) runStep {
		return runStep{title: desc, run: func(ctx context.Context) error {
			runner.Lock()
			run := runner.active
			runner.Unlock()
			return runScript(ctx, run, dir, script, desc, nil)
		}}
	}
	deploy := runStep{title: "发到测试服务器（pnpm deploy:test）", run: func(ctx context.Context) error {
		// 脚本自己会读环境变量 DEPLOY_ROOT_PASS → 项目里的 .deploy-secrets；两处都没有时它会等终端输入，
		// 而这里没有终端可输入，提前拦住比让它跑到一半失败清楚
		if !fileExists(filepath.Join(dir, ".deploy-secrets")) && os.Getenv("DEPLOY_ROOT_PASS") == "" {
			return errors.New("项目目录里没有 .deploy-secrets，发测试需要先在里面配置服务器 root 密码")
		}
		runner.Lock()
		run := runner.active
		runner.Unlock()
		return runScript(ctx, run, dir, "deploy:test", "发到测试服务器", nil)
	}}
	upload := runStep{title: "上传生产包到运维交付站", run: func(ctx context.Context) error {
		return uploadProd(ctx, dir, spec)
	}}

	var steps []runStep
	var title string
	switch action {
	case "test-build":
		title = spec.Name + "：打包测试包"
		steps = []runStep{build("build:test", "打包测试包（pnpm build:test）")}
	case "test-release":
		title = spec.Name + "：打包并发测试"
		steps = []runStep{build("build:test", "打包测试包（pnpm build:test）"), deploy}
	case "prod-build":
		title = spec.Name + "：打包生产包"
		steps = []runStep{build("build:prod", "打包生产包（pnpm build:prod）")}
	case "prod-release":
		title = spec.Name + "：打包并上传生产包"
		steps = []runStep{build("build:prod", "打包生产包（pnpm build:prod）"), upload}
	case "prod-upload":
		title = spec.Name + "：上传现有生产包"
		steps = []runStep{upload}
	default:
		return errors.New("未知的操作：" + action)
	}
	return startRun(projectID, title, steps)
}

func md5OfFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := md5.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func humanSize(n int64) string {
	switch {
	case n >= 1048576:
		return fmt.Sprintf("%.2f MB", float64(n)/1048576)
	case n >= 1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%d 字节", n)
	}
}

var (
	listNameRe   = regexp.MustCompile(`<span class="file-name">([^<]*)</span>`)
	downloadRe   = regexp.MustCompile(`href="/download/([^"&]+)"`)
	uploadAPIErr = errors.New("交付站返回异常")
)

// uploadProd 把生产包传到运维交付站，再按「列表里有 + 回传 MD5 一致」两步确认。
// 交付站模板改过一次导致解析失效，所以列表解析留 href 兜底并交叉核对；HEAD 会超时，一律不用。
func uploadProd(ctx context.Context, dir string, spec projectSpec) error {
	cfg, err := readSettings()
	if err != nil {
		return err
	}
	base := strings.TrimRight(asString(orVal(cfg["prodUploadBase"], prodUploadBaseDefault)), "/")
	return uploadProdTo(ctx, base, dir, spec)
}

// uploadProdTo 是上传的可注入版本（地址由调用方给），便于用本地假交付站验证契约
func uploadProdTo(ctx context.Context, base, dir string, spec projectSpec) error {
	base = strings.TrimRight(base, "/")
	zipPath := filepath.Join(dir, spec.ZipPrefix+"-pro.zip")
	localMD5, size, err := md5OfFile(zipPath)
	if err != nil {
		return fmt.Errorf("没找到生产包 %s，请先打包", spec.ZipPrefix+"-pro.zip")
	}
	line := func(text string) { emit("run:line", map[string]any{"text": text}) }

	line(fmt.Sprintf("上传 %s（%s）到 %s …", filepath.Base(zipPath), humanSize(size), base))
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, _ := writer.CreateFormFile("file", filepath.Base(zipPath))
	f, err := os.Open(zipPath)
	if err != nil {
		return err
	}
	if _, err := io.Copy(part, f); err != nil {
		f.Close()
		return err
	}
	f.Close()
	if err := writer.Close(); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/upload", &buf)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	res, err := lanClient.Do(req)
	if err != nil {
		return fmt.Errorf("连接交付站失败：%v（需要在公司网络内）", err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	var reply struct {
		Success bool   `json:"success"`
		Message string `json:"msg"`
	}
	_ = json.Unmarshal(body, &reply)
	if res.StatusCode != http.StatusOK || !reply.Success {
		return fmt.Errorf("交付站拒绝上传：HTTP %d %s", res.StatusCode, strings.TrimSpace(reply.Message+" "+string(body)))
	}
	line("上传完成：" + strings.TrimSpace(reply.Message))
	line("同名覆盖了交付站上的旧包；如果是追加修复，请口头知会运维")

	line("核对交付站文件列表 …")
	page, err := lanClient.Get(base + "/")
	if err != nil {
		return fmt.Errorf("读取交付站列表失败：%v", err)
	}
	pageBody, _ := io.ReadAll(io.LimitReader(page.Body, 4<<20))
	page.Body.Close()
	html := string(pageBody)
	name := filepath.Base(zipPath)
	listed := false
	for _, m := range listNameRe.FindAllStringSubmatch(html, -1) {
		if strings.TrimSpace(m[1]) == name {
			listed = true
		}
	}
	for _, m := range downloadRe.FindAllStringSubmatch(html, -1) {
		if m[1] == name {
			listed = true
		}
	}
	if !listed {
		return errors.New("交付站列表里没有看到这个包，请打开交付站页面确认")
	}

	line("回传下载并比对 MD5 …")
	dl, err := lanClient.Get(base + "/download/" + name)
	if err != nil {
		return fmt.Errorf("回传下载失败：%v", err)
	}
	defer dl.Body.Close()
	if dl.StatusCode != http.StatusOK {
		return fmt.Errorf("回传下载失败 HTTP %d", dl.StatusCode)
	}
	h := md5.New()
	got, _ := io.Copy(h, io.LimitReader(dl.Body, size+1))
	if hex.EncodeToString(h.Sum(nil)) != localMD5 {
		return fmt.Errorf("回传 MD5 不一致（本地 %s，交付站 %s），请重新上传", localMD5[:8], hex.EncodeToString(h.Sum(nil))[:8])
	}
	line(fmt.Sprintf("✓ 回传校验一致（%s，%d 字节）", humanSize(got), got))
	return nil
}

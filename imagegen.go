package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

/**
 * AI 生图的 Go 侧通道。
 *
 * 为什么不直连 https://img.aigoing.top/v1：该域名对 /v1 一律 307 回首页，
 * 真正可用的是它的公开网页代理：POST /api/public-models（JSON 取模型列表）与
 * POST /api/public-image（multipart：baseUrl/apiKey/model/prompt/size/quality/
 * outputFormat/background/quantity + 可选 images 参考图）。本文件照该契约转发，
 * 上游返回的 b64_json 在 Go 侧直接落盘，前端只拿 /imggen?f= 的本地地址，
 * 避免把 1MB+ 的 base64 塞进桥接通道（桥接结果与事件的体积上限都会被撑破）。
 *
 * 落盘位置：数据目录 / imagegen（原图）与 / imagegen / thumbs（缩略图）。
 * 历史浏览不依赖上游直链（直链会过期），扫目录即画廊，重启后仍在。
 */

const (
	imagegenDefaultBase = "https://img.aigoing.top/v1"
	imageTimeout        = 8 * time.Minute
	thumbMaxEdge        = 480
)

func imagegenDir() string { return filepath.Join(dataDir(), "imagegen") }
func thumbDir() string    { return filepath.Join(imagegenDir(), "thumbs") }

// imagegenConfig 从设置里读生图连接；baseUrl 与密钥缺一时在通道层给明确报错。
func imagegenConfig() (base, key, model string, err error) {
	cfg, err := readSettings()
	if err != nil {
		return "", "", "", err
	}
	base = strings.TrimRight(asString(orVal(cfg["imagegenBaseUrl"], imagegenDefaultBase)), "/")
	key = asString(cfg["imagegenApiKey"])
	// 密钥只进本机 secrets.json（0600），不落普通 settings.json
	if key == "" {
		if secrets, _ := readSecrets(); secrets != nil {
			key = asString(secrets["imagegenApiKey"])
		}
	}
	model = asString(orVal(cfg["imagegenModel"], "gpt-image-2.6-flare"))
	if base == "" || key == "" {
		return "", "", "", errors.New("还没配置生图服务：请到「设置 → AI 生图」填写访问地址与 API 密钥")
	}
	return base, key, model, nil
}

// workshopURL 把用户填的 /v1 地址归一成工坊站点根：代理端点挂在站点根 /api 下，
// 与 /v1 无关；若用户改填官方 OpenAI 地址，这里不适用（口径见设置页说明）。
func workshopURL() string {
	base, _, _, err := imagegenConfig()
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(base, "/v1")
}

func imagegenModels(ctx context.Context) (map[string]any, error) {
	base, key, model, err := imagegenConfig()
	if err != nil {
		return nil, err
	}
	site := strings.TrimSuffix(base, "/v1")
	body, _ := json.Marshal(map[string]string{"baseUrl": base, "apiKey": key})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, site+"/api/public-models", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("获取模型列表失败：%v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	if err := json.Unmarshal(raw, &out); err != nil || resp.StatusCode/100 != 2 {
		msg := errTextOf(raw)
		if msg == "" {
			msg = fmt.Sprintf("获取模型列表失败（HTTP %d）", resp.StatusCode)
		}
		return nil, errors.New(msg)
	}
	models, _ := out["models"].([]any)
	names := make([]string, 0, len(models))
	for _, m := range models {
		if s := asString(m); s != "" {
			names = append(names, s)
		}
	}
	return map[string]any{"models": names, "current": model}, nil
}

// errTextOf 从上游 JSON 里取 message/error，人话优先于状态码数字。
func errTextOf(raw []byte) string {
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return ""
	}
	if s := asString(out["error"]); s != "" {
		return s
	}
	if e := asMap(out["error"]); e != nil {
		if s := asString(e["message"]); s != "" {
			return s
		}
	}
	if s := asString(out["message"]); s != "" {
		return s
	}
	return ""
}

// imagegenGenerate 是通道 imagegen:generate 的实现：转发到工坊代理后落盘，
// 返回落盘后的可引用项（与前端画廊项同形）。
func imagegenGenerate(ctx context.Context, args map[string]any) (map[string]any, error) {
	base, key, _, err := imagegenConfig()
	if err != nil {
		return nil, err
	}
	site := strings.TrimSuffix(base, "/v1")
	ctx, cancel := context.WithTimeout(ctx, imageTimeout)
	defer cancel()

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	field := func(name, value string) { _ = mw.WriteField(name, value) }
	field("baseUrl", base)
	field("apiKey", key)
	field("model", asString(orVal(args["model"], "gpt-image-2.6-flare")))
	field("prompt", asString(args["prompt"]))
	field("size", asString(orVal(args["size"], "1024x1024")))
	field("quality", asString(orVal(args["quality"], "low")))
	field("outputFormat", asString(orVal(args["outputFormat"], "png")))
	field("background", asString(orVal(args["background"], "auto")))
	field("quantity", fmt.Sprintf("%d", clampInt(int(num(args["quantity"])), 1, 4)))

	// 参考图：前端把每张图转成 base64 data URL 同传（桥接只走 JSON）。
	// 上限在前端先挡一道（4 张/10MB），这里再按相同口径兜底。
	refCount := 0
	for _, raw := range asSlice(args["images"]) {
		ref := asMap(raw)
		data := asString(ref["data"])
		if data == "" {
			continue
		}
		payload := data
		if i := strings.Index(data, ","); strings.HasPrefix(data, "data:") && i >= 0 {
			payload = data[i+1:]
		}
		imgBytes, err := base64.StdEncoding.DecodeString(payload)
		if err != nil || len(imgBytes) == 0 {
			return nil, errors.New("参考图 pic 数据损坏，无法解码")
		}
		if len(imgBytes) > 10*1024*1024 {
			return nil, errors.New("参考图超过 10MB，请换一张更小的图")
		}
		if err := writeReference(mw, imgBytes, refCount+1); err != nil {
			return nil, err
		}
		refCount++
		if refCount >= 4 {
			break
		}
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, site+"/api/public-image", &buf)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := httpClient.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, errors.New("生成超时（8 分钟）：上游繁忙时可稍后重试，不会自动重发以免重复计费")
		}
		return nil, fmt.Errorf("生图请求失败：%v", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("上游返回无法解析（HTTP %d）", resp.StatusCode)
	}
	if resp.StatusCode/100 != 2 {
		if msg := errTextOf(raw); msg != "" {
			return nil, errors.New(msg)
		}
		return nil, fmt.Errorf("生图失败（HTTP %d）", resp.StatusCode)
	}
	items, err := persistGenerated(out, asString(orVal(args["outputFormat"], "png")))
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, errors.New("接口已响应，但没有找到图片数据")
	}
	meta := map[string]any{
		"model":    asString(orVal(args["model"], "gpt-image-2.6-flare")),
		"prompt":   asString(args["prompt"]),
		"size":     asString(args["size"]),
		"quality":  asString(args["quality"]),
		"format":   asString(orVal(args["outputFormat"], "png")),
		"quantity": len(items),
		"usage":    out["usage"],
	}
	saveSidecars(items, meta)
	return map[string]any{"items": items, "meta": meta, "created": out["created"]}, nil
}

// persistGenerated 把上游 data[] 的 b64_json 落盘并补缩略图；
// 上游若只给了 url（部分渠道），回退为下载该 url 再落盘，保证画廊项都是本地文件。
func persistGenerated(out map[string]any, format string) ([]map[string]any, error) {
	data, _ := out["data"].([]any)
	ext := normalizeExt(format)
	if err := os.MkdirAll(imagegenDir(), 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(thumbDir(), 0o755); err != nil {
		return nil, err
	}
	stemBase := time.Now().Format("20060102-150405")
	items := []map[string]any{}
	for i, raw := range data {
		node := asMap(raw)
		var imgBytes []byte
		if b64 := asString(node["b64_json"]); b64 != "" {
			b, err := base64.StdEncoding.DecodeString(b64)
			if err == nil {
				imgBytes = b
			}
		}
		if len(imgBytes) == 0 {
			u := asString(node["url"])
			if u != "" {
				fetched, err := fetchBytes(u)
				if err == nil {
					imgBytes = fetched
				}
			}
		}
		if len(imgBytes) == 0 {
			continue
		}
		name := fmt.Sprintf("%s-%02d.%s", stemBase, i+1, ext)
		dest := filepath.Join(imagegenDir(), name)
		if err := os.WriteFile(dest, imgBytes, 0o644); err != nil {
			return nil, err
		}
		_ = writeThumb(dest, name)
		w, h := imageSize(imgBytes)
		item := map[string]any{
			"id":            name,
			"url":           "/imggen?f=" + name,
			"thumb":         "/imggen?f=thumbs/" + name,
			"width":         w,
			"height":        h,
			"bytes":         len(imgBytes),
			"revisedPrompt": asString(node["revised_prompt"]),
		}
		items = append(items, item)
	}
	return items, nil
}

func fetchBytes(rawURL string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

// writeThumb 用系统解码器外部不可用时跳过：这里走标准库 image 解码 → 缩放 → JPEG。
// 解码失败不阻塞主流程（画廊项会回退用原图地址展示）。
func writeThumb(src, name string) error {
	return makeThumb(src, filepath.Join(thumbDir(), name))
}

// imagegenList 扫落盘目录，按修改时间倒序返回画廊项；元数据（提示词/模型）
// 从同名 .json 边车读，缺边车时只回图片本身（老文件或手动拷贝进来的）。
func imagegenList() (map[string]any, error) {
	entries, err := os.ReadDir(imagegenDir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]any{"items": []any{}}, nil
		}
		return nil, err
	}
	type row struct {
		name string
		info os.FileInfo
	}
	rows := []row{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		ext := strings.ToLower(filepath.Ext(name))
		if ext != ".png" && ext != ".jpg" && ext != ".jpeg" && ext != ".webp" && ext != ".gif" && ext != ".svg" {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		rows = append(rows, row{name, info})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].info.ModTime().After(rows[j].info.ModTime()) })
	items := []map[string]any{}
	limit := 120
	for i, r := range rows {
		if i >= limit {
			break
		}
		item := map[string]any{
			"id":            r.name,
			"url":           "/imggen?f=" + r.name,
			"thumb":         "/imggen?f=thumbs/" + r.name,
			"bytes":         r.info.Size(),
			"createdAt":     r.info.ModTime().UnixMilli(),
			"revisedPrompt": readSidecarPrompt(r.name),
		}
		if meta := readSidecarMeta(r.name); meta != nil {
			for k, v := range meta {
				if _, dup := item[k]; !dup {
					item[k] = v
				}
			}
		}
		items = append(items, item)
	}
	return map[string]any{"items": items}, nil
}

func sidecarPath(name string) string {
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	return filepath.Join(imagegenDir(), stem+".json")
}

func readSidecarMeta(name string) map[string]any {
	raw, err := os.ReadFile(sidecarPath(name))
	if err != nil {
		return nil
	}
	out := map[string]any{}
	if json.Unmarshal(raw, &out) != nil {
		return nil
	}
	return out
}

func readSidecarPrompt(name string) string {
	if meta := readSidecarMeta(name); meta != nil {
		return asString(meta["prompt"])
	}
	return ""
}

// imagegenSave 把指定画廊项另存为：弹系统保存框，用户选位置后复制文件过去。
// 直链不落盘时前端只能下临时文件，正规做法是这里先弹框再写。
func imagegenSave(name string) (map[string]any, error) {
	clean := filepath.Base(name)
	src := filepath.Join(imagegenDir(), clean)
	if _, err := os.Stat(src); err != nil {
		return nil, fmt.Errorf("找不到这张图片：%s", clean)
	}
	dialog := appRef.Dialog.SaveFile().SetFilename(clean).CanCreateDirectories(true)
	dest, err := dialog.PromptForSingleSelection()
	if err != nil || dest == "" {
		return map[string]any{"saved": false}, nil
	}
	raw, err := os.ReadFile(src)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(dest, raw, 0o644); err != nil {
		// 保存框选中的路径若是目录（多数字符串截断），按原文件名拼进去兜底
		if info, serr := os.Stat(dest); serr == nil && info.IsDir() {
			dest = filepath.Join(dest, clean)
			err = os.WriteFile(dest, raw, 0o644)
		}
		if err != nil {
			return nil, err
		}
	}
	return map[string]any{"saved": true, "path": dest}, nil
}

// imagegenDelete 删原图与缩略图/边车，一并清干净，不留半截。
func imagegenDelete(name string) (map[string]any, error) {
	clean := filepath.Base(name)
	_ = os.Remove(filepath.Join(imagegenDir(), clean))
	_ = os.Remove(filepath.Join(thumbDir(), clean))
	_ = os.Remove(sidecarPath(clean))
	return map[string]any{"deleted": true}, nil
}

// saveSidecars 生成后把提示词等元数据写成边车，供列表回显与“再次生成”复用。
func saveSidecars(items []map[string]any, meta map[string]any) {
	for _, item := range items {
		name := asString(item["id"])
		if name == "" {
			continue
		}
		data := map[string]any{}
		for k, v := range meta {
			data[k] = v
		}
		data["revisedPrompt"] = item["revisedPrompt"]
		data["width"] = item["width"]
		data["height"] = item["height"]
		if raw, err := json.MarshalIndent(data, "", "  "); err == nil {
			_ = os.WriteFile(sidecarPath(name), raw, 0o644)
		}
	}
}

func normalizeExt(format string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "jpg", "jpeg":
		return "jpg"
	case "webp":
		return "webp"
	case "gif":
		return "gif"
	case "svg":
		return "svg"
	default:
		return "png"
	}
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func referenceType(data []byte) string {
	typ := http.DetectContentType(data)
	switch typ {
	case "image/jpeg", "image/png", "image/webp":
		return typ
	}
	return ""
}

func writeReference(w *multipart.Writer, data []byte, index int) error {
	typ := referenceType(data)
	if typ == "" {
		return errors.New("无法识别参考图内容，请导出为 JPG、PNG 或 WebP")
	}
	ext := strings.TrimPrefix(typ, "image/")
	if ext == "jpeg" {
		ext = "jpg"
	}
	part, err := w.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {fmt.Sprintf(`form-data; name="images"; filename="ref-%d.%s"`, index, ext)},
		"Content-Type":        {typ},
	})
	if err != nil {
		return err
	}
	_, err = part.Write(data)
	return err
}

func droppedReference(path string) map[string]string {
	f, err := os.Open(path)
	if err != nil {
		return map[string]string{"error": "无法读取拖入的图片，请尝试复制后粘贴"}
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 10<<20+1))
	if err != nil || len(data) == 0 {
		return map[string]string{"error": "读取图片失败，请尝试复制后粘贴"}
	}
	if len(data) > 10<<20 {
		return map[string]string{"error": "参考图超过 10MB"}
	}
	typ := referenceType(data)
	if typ == "" {
		return map[string]string{"error": "无法识别图片，请导出为 JPG、PNG 或 WebP"}
	}
	return map[string]string{"name": filepath.Base(path), "dataUrl": "data:" + typ + ";base64," + base64.StdEncoding.EncodeToString(data)}
}

package main

import (
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/skip2/go-qrcode"
)

//go:embed transfer.html
var phonePage []byte // 手机端页面（含 100dvh 外壳防微信内置浏览器把底栏顶出）

// 单条文字上限：按字数拒绝，避免手机端一次塞进整本书把对话撑爆
const maxTransferText = 4000

type transferFile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	Time int64  `json:"time"`
	// Mime / Preview 让两端聊天窗按文件类型决定用缩略图、播放器还是普通文件卡片
	Mime    string `json:"mime,omitempty"`
	Preview string `json:"preview,omitempty"` // image | video | audio | ""
	seq     int64
	path    string
}

type transferText struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	From string `json:"from"`
	Time int64  `json:"time"`
	seq  int64
}

// previewKind 按扩展名给出预览类型：聊天窗据此决定渲染缩略图、内联播放器还是普通文件卡片。
// 只认浏览器原生可解码的常见格式；其余一律按普通文件处理，不做转码（局域网传的是原文件，不压缩画质）。
func previewKind(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".avif", ".svg", ".heic", ".heif":
		return "image"
	case ".mp4", ".webm", ".mov", ".m4v", ".ogv":
		return "video"
	case ".mp3", ".wav", ".ogg", ".m4a", ".flac", ".aac", ".opus":
		return "audio"
	}
	return ""
}

// fileMime 给聊天窗的 <img>/<video> 一个明确类型；浏览器拿不到扩展名映射时用 octet-stream 兜底。
func fileMime(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if ct := mime.TypeByExtension(ext); ct != "" {
		return ct
	}
	switch previewKind(name) {
	case "image":
		return "image/" + strings.TrimPrefix(ext, ".")
	case "video":
		return "video/" + strings.TrimPrefix(ext, ".")
	case "audio":
		return "audio/" + strings.TrimPrefix(ext, ".")
	}
	return "application/octet-stream"
}

// transferMessage 是两端对话流里的统一条目：文字与文件按发送先后排在同一条时间线上
type transferMessage struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"` // text | file
	From    string `json:"from"` // pc | phone
	Text    string `json:"text,omitempty"`
	Name    string `json:"name,omitempty"`
	Size    int64  `json:"size,omitempty"`
	Mime    string `json:"mime,omitempty"`
	Preview string `json:"preview,omitempty"` // image | video | audio | ""
	Time    int64  `json:"time"`
	seq     int64
}

type transferSession struct {
	mu               sync.Mutex
	server           *http.Server
	dir, link        string
	shared, received []transferFile
	texts            []transferText
	seq              int64
	lastSeen         time.Time
}

var transfer struct {
	sync.Mutex
	current *transferSession
}

func stopTransfer() {
	transfer.Lock()
	defer transfer.Unlock()
	if transfer.current != nil {
		transfer.current.server.Close()
		transfer.current = nil
	}
}

func lanAddresses() []string {
	var ips []string
	interfaces, _ := net.Interfaces()
	for _, i := range interfaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, addr := range addrs {
			if ip, ok := addr.(*net.IPNet); ok && ip.IP.To4() != nil && ip.IP.IsPrivate() {
				ips = append(ips, ip.IP.String())
			}
		}
	}
	return ips
}

func startTransfer(ip string) (any, error) {
	valid := false
	for _, addr := range lanAddresses() {
		if addr == ip {
			valid = true
		}
	}
	if !valid {
		return nil, errors.New("未找到局域网地址，请连接 Wi-Fi 或有线网络后刷新")
	}
	cfg, err := readSettings()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(asString(cfg["downloadDir"]), "局域网快传")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	transfer.Lock()
	defer transfer.Unlock()
	if transfer.current != nil {
		// 页面意外重载后旧会话可能仍在监听，重新开启时先让旧链接失效。
		transfer.current.server.Close()
		transfer.current = nil
	}
	listener, err := net.Listen("tcp4", ip+":0")
	if err != nil {
		return nil, err
	}
	host := listener.Addr().String()
	prefix := "/" + rand.Text() + "/"
	s := &transferSession{dir: dir, link: "http://" + host + prefix}
	png, err := qrcode.Encode(s.link, qrcode.Medium, 300)
	if err != nil {
		listener.Close()
		return nil, err
	}
	s.server = &http.Server{Handler: s.routes(host, prefix), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second}
	transfer.current = s
	go s.server.Serve(listener)
	return map[string]string{"link": s.link, "qr": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png), "dir": dir}, nil
}

func transferAction(action string, args map[string]any) (any, error) {
	if action == "addresses" {
		return lanAddresses(), nil
	}
	if action == "start" {
		return startTransfer(asString(args["ip"]))
	}
	transfer.Lock()
	s := transfer.current
	if s == nil || s.link != asString(args["link"]) {
		transfer.Unlock()
		return nil, errors.New("连接已结束，请重新开启")
	}
	if action == "stop" {
		transfer.current = nil
		transfer.Unlock()
		return nil, s.server.Close()
	}
	transfer.Unlock()
	switch action {
	case "pick":
		paths, err := appRef.Dialog.OpenFile().CanChooseFiles(true).PromptForMultipleSelection()
		if err != nil {
			return nil, err
		}
		for _, path := range paths {
			if err = s.share(path); err != nil {
				return nil, err
			}
		}
	case "send":
		if err := s.addText("pc", asString(args["text"])); err != nil {
			return nil, err
		}
	case "remove":
		s.removeShared(asString(args["id"]))
	}
	return s.snapshot(), nil
}

// snapshot 把文字与文件合成一条按发送顺序排列的对话流；切片先复制再返回，避免序列化时与写入竞争。
func (s *transferSession) snapshot() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return map[string]any{
		"messages": s.messagesLocked(),
		"shared":   append([]transferFile{}, s.shared...),
		"received": append([]transferFile{}, s.received...),
		"online":   time.Since(s.lastSeen) < 8*time.Second,
	}
}

// messagesLocked 调用方必须持有 s.mu
func (s *transferSession) messagesLocked() []transferMessage {
	out := make([]transferMessage, 0, len(s.shared)+len(s.received)+len(s.texts))
	for _, f := range s.shared {
		out = append(out, transferMessage{ID: f.ID, Kind: "file", From: "pc", Name: f.Name, Size: f.Size, Mime: f.Mime, Preview: f.Preview, Time: f.Time, seq: f.seq})
	}
	for _, f := range s.received {
		out = append(out, transferMessage{ID: f.ID, Kind: "file", From: "phone", Name: f.Name, Size: f.Size, Mime: f.Mime, Preview: f.Preview, Time: f.Time, seq: f.seq})
	}
	for _, t := range s.texts {
		out = append(out, transferMessage{ID: t.ID, Kind: "text", From: t.From, Text: t.Text, Time: t.Time, seq: t.seq})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].seq < out[j].seq })
	return out
}

// findFileLocked 按 ID 在已共享或已收到的文件里找一份；调用方必须持有 s.mu
func (s *transferSession) findFileLocked(id string) (transferFile, bool) {
	for _, f := range s.shared {
		if f.ID == id {
			return f, true
		}
	}
	for _, f := range s.received {
		if f.ID == id {
			return f, true
		}
	}
	return transferFile{}, false
}

func (s *transferSession) addText(from, text string) error {
	if strings.TrimSpace(text) == "" {
		return errors.New("内容不能为空")
	}
	if utf8.RuneCountInString(text) > maxTransferText {
		return fmt.Errorf("单条文字最多 %d 字", maxTransferText)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	s.texts = append(s.texts, transferText{ID: rand.Text(), Text: text, From: from, Time: time.Now().UnixMilli(), seq: s.seq})
	return nil
}

func (s *transferSession) share(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("请添加普通文件")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range s.shared {
		if f.path == path {
			return nil
		}
	}
	mimeType, preview := fileMime(info.Name()), previewKind(info.Name())
	s.seq++
	s.shared = append(s.shared, transferFile{ID: rand.Text(), Name: info.Name(), Size: info.Size(), Time: time.Now().UnixMilli(), Mime: mimeType, Preview: preview, seq: s.seq, path: path})
	return nil
}

func (s *transferSession) removeShared(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, f := range s.shared {
		if f.ID == id {
			s.shared = append(s.shared[:i], s.shared[i+1:]...)
			return
		}
	}
}

func (s *transferSession) routes(host, prefix string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+prefix+"{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		// img/media 要放行同源，对话里的图片缩略图与视频/音频内联播放靠它
		w.Header().Set("Content-Security-Policy", "default-src 'none'; connect-src 'self'; img-src 'self' data: blob:; media-src 'self' blob:; script-src 'unsafe-inline'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
		w.Write(phonePage)
	})
	mux.HandleFunc("GET "+prefix+"files", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.lastSeen = time.Now()
		files := append([]transferFile{}, s.shared...)
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(files)
	})
	mux.HandleFunc("GET "+prefix+"messages", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.lastSeen = time.Now()
		messages := s.messagesLocked()
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(messages)
	})
	mux.HandleFunc("POST "+prefix+"message", s.postMessage)
	mux.HandleFunc("GET "+prefix+"file/{id}", func(w http.ResponseWriter, r *http.Request) {
		// 持有链接的设备能读共享文件；手机也能读回自己刚上传的文件，用于在对话里回显缩略图
		s.serveFile(w, r, r.PathValue("id"), r.URL.Query().Get("inline") == "1", true)
	})
	mux.HandleFunc("POST "+prefix+"upload", s.upload)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host || !strings.HasPrefix(r.URL.Path, prefix) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mux.ServeHTTP(w, r)
	})
}

// serveFile 发一份会话里的文件。inline 给图片/视频/音频预览用（不带 attachment），
// 否则按下载处理。allowReceived 为 true 时也能读电脑已收到的文件（桌面端预览手机发来的图）。
func (s *transferSession) serveFile(w http.ResponseWriter, r *http.Request, id string, inline, allowReceived bool) {
	s.mu.Lock()
	file, ok := transferFile{}, false
	for _, f := range s.shared {
		if f.ID == id {
			file, ok = f, true
			break
		}
	}
	if !ok && allowReceived {
		for _, f := range s.received {
			if f.ID == id {
				file, ok = f, true
				break
			}
		}
	}
	s.mu.Unlock()
	if !ok || file.path == "" {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(file.path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil || !stat.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	disposition := "attachment"
	if inline {
		disposition = "inline"
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": file.Name}))
	contentType := file.Mime
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	http.ServeContent(w, r, file.Name, stat.ModTime(), f)
}

// isLocalAppOrigin 判断请求是否来自应用自己的页面（wails://localhost 或本机 dev server），
// 挡住外部网页拿 <img src> 做跨站探针。
func isLocalAppOrigin(origin string) bool {
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1" {
		return false
	}
	return u.Scheme == "wails" || u.Scheme == "http" || u.Scheme == "https"
}

// serveTransferFile 是桌面端 /transfer 路由：给对话流里的图片、视频与文件做同源预览/下载。
// 只在当前会话内有效，结束快传后立即 404——与「离开页面链接即失效」的约束一致。
func serveTransferFile(w http.ResponseWriter, r *http.Request) {
	if !isLocalAppOrigin(r.Header.Get("Origin")) || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		http.NotFound(w, r)
		return
	}
	id := r.URL.Query().Get("id")
	transfer.Lock()
	s := transfer.current
	transfer.Unlock()
	if s == nil || id == "" {
		http.NotFound(w, r)
		return
	}
	s.serveFile(w, r, id, r.URL.Query().Get("inline") == "1", true)
}

func (s *transferSession) postMessage(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Toolbox") != "text" {
		http.Error(w, "缺少请求标识", http.StatusBadRequest)
		return
	}
	// 按单条上限截断读取：UTF-8 单字最多 4 字节，再多留一点余量给超限报错
	body, err := io.ReadAll(io.LimitReader(r.Body, maxTransferText*4+64))
	if err != nil {
		http.Error(w, "读取内容失败", http.StatusBadRequest)
		return
	}
	if err := s.addText("phone", string(body)); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

// validTransferName 校验收到的文件名：只允许单层普通文件名，挡掉路径穿越、隐藏文件与
// Windows 盘符/冒号，服务端落盘与桌面端/手机端上传共用这一套规则。
func validTransferName(name string) bool {
	return name != "" && filepath.IsLocal(name) && filepath.Base(name) == name && !strings.ContainsAny(name, "\\:\x00") && !strings.HasPrefix(name, ".")
}

// transferFileName 从 multipart 的 filename 里取纯文件名：部分客户端会带
// /storage/emulated/0/... 或 Windows 反斜杠路径，去掉目录只留基名。
func transferFileName(raw string) string {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if i := strings.LastIndex(raw, "/"); i >= 0 {
		raw = raw[i+1:]
	}
	return raw
}

// createUpload 在会话目录里按「原名，重名加 (1)」规则建新文件。
func (s *transferSession) createUpload(name string) (*os.File, string, error) {
	ext := filepath.Ext(name)
	for i := 0; ; i++ {
		dst := name
		if i > 0 {
			dst = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), i, ext)
		}
		path := filepath.Join(s.dir, dst)
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return nil, "", err
		}
		return f, dst, nil
	}
}

// finishUpload 记一笔收到的文件并回 201；写盘中断时由调用方先删半截文件。
func (s *transferSession) finishUpload(w http.ResponseWriter, dst, path string, size int64) {
	mimeType, preview := fileMime(dst), previewKind(dst)
	s.mu.Lock()
	s.seq++
	s.received = append(s.received, transferFile{ID: rand.Text(), Name: dst, Size: size, Time: time.Now().UnixMilli(), Mime: mimeType, Preview: preview, seq: s.seq, path: path})
	s.mu.Unlock()
	w.WriteHeader(http.StatusCreated)
}

// upload 收手机端发来的文件。桌面端自带的 H5 与旧调用走裸 body（整段流直接落盘）；
// 原生 App 端走 uni.uploadFile 只能发 multipart/form-data，这里同样接住：
// 按 query 的 name（或 part 的 filename 基名）建文件，把文件流原样写进去。
func (s *transferSession) upload(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Toolbox") != "file" {
		http.Error(w, "缺少请求标识", http.StatusBadRequest)
		return
	}
	queryName := r.URL.Query().Get("name")
	multipartForm := strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data")
	if multipartForm {
		mr, err := r.MultipartReader()
		if err != nil {
			http.Error(w, "上传格式无效", http.StatusBadRequest)
			return
		}
		for {
			part, err := mr.NextPart()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				http.Error(w, "读取上传内容失败", http.StatusBadRequest)
				return
			}
			// 只认文件 part：要么 query 指定了 name，要么 part 自带 filename；其余表单字段跳过
			name := queryName
			if name == "" {
				name = transferFileName(part.FileName())
			}
			if name == "" && part.FileName() == "" {
				part.Close()
				continue
			}
			if !validTransferName(name) {
				part.Close()
				http.Error(w, "文件名无效", http.StatusBadRequest)
				return
			}
			f, dst, err := s.createUpload(name)
			if err != nil {
				part.Close()
				http.Error(w, "无法创建文件，请检查保存目录", http.StatusInternalServerError)
				return
			}
			path := f.Name()
			size, copyErr := io.Copy(f, part)
			closeErr := f.Close()
			part.Close()
			if copyErr != nil || closeErr != nil || r.Context().Err() != nil {
				os.Remove(path)
				http.Error(w, "传输中断或磁盘空间不足", http.StatusInternalServerError)
				return
			}
			s.finishUpload(w, dst, path, size)
			return
		}
		http.Error(w, "没有找到上传文件", http.StatusBadRequest)
		return
	}
	if !validTransferName(queryName) {
		http.Error(w, "文件名无效", http.StatusBadRequest)
		return
	}
	f, dst, err := s.createUpload(queryName)
	if err != nil {
		http.Error(w, "无法创建文件，请检查保存目录", http.StatusInternalServerError)
		return
	}
	path := f.Name()
	size, copyErr := io.Copy(f, r.Body)
	closeErr := f.Close()
	if copyErr != nil || closeErr != nil || r.Context().Err() != nil {
		os.Remove(path)
		http.Error(w, "传输中断或磁盘空间不足", http.StatusInternalServerError)
		return
	}
	s.finishUpload(w, dst, path, size)
}

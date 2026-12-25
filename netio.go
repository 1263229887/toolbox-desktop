package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// 抖音只对爬虫 UA 做 SEO 服务端渲染；普通浏览器 UA 拿到的是不含数据的空壳页。
	uaBot     = "Googlebot/2.1 (+http://www.google.com/bot.html)"
	uaDesktop = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

// 仅 X 的短链、帖子和媒体，以及备用解析源 fxtwitter 使用代理，抖音和内网交付站等保持直连。
// fxtwitter 直连也能通，但经系统代理实测更快（约 0.4~1.4s vs 1.6~4.6s），所以一并走代理。
func isXHost(host string) bool {
	host = strings.ToLower(host)
	return isTwimgHost(host) || host == fxHost || host == "t.co" || host == "www.t.co" ||
		host == "x.com" || strings.HasSuffix(host, ".x.com") ||
		host == "twitter.com" || strings.HasSuffix(host, ".twitter.com")
}

func proxyForX(req *http.Request) (*url.URL, error) {
	if isXHost(req.URL.Hostname()) {
		return xSystemProxy(req)
	}
	return nil, nil
}

var httpClient = func() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = proxyForX
	return &http.Client{Transport: t}
}()

type httpResult struct {
	Status     int
	URL        string // 跟随重定向后的最终地址
	Header     http.Header
	SetCookies []string // 每条只留 name=value
	body       []byte
}

func (r *httpResult) Text() string { return string(r.body) }

func (r *httpResult) JSON(v any) error { return json.Unmarshal(r.body, v) }

func (r *httpResult) OK() bool { return r.Status >= 200 && r.Status < 300 }

type reqOptions struct {
	method  string
	headers map[string]string
	body    []byte
	timeout time.Duration
}

// request 是 netio.js 里 request 的移植：整段请求（含读 body）受 timeout 约束，默认 20s。
func request(ctx context.Context, rawURL string, opts reqOptions) (*httpResult, error) {
	if opts.method == "" {
		opts.method = http.MethodGet
	}
	if opts.timeout == 0 {
		opts.timeout = 20 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, opts.timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, opts.method, rawURL, bytes.NewReader(opts.body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	for k, v := range opts.headers {
		req.Header.Set(k, v)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	cookies := make([]string, 0, len(resp.Header.Values("Set-Cookie")))
	for _, line := range resp.Header.Values("Set-Cookie") {
		cookies = append(cookies, strings.Split(line, ";")[0])
	}
	return &httpResult{
		Status:     resp.StatusCode,
		URL:        resp.Request.URL.String(),
		Header:     resp.Header,
		SetCookies: cookies,
		body:       body,
	}, nil
}

// getJson 对应 netio.js 的 getJson：非 2xx 直接报错，返回解析后的任意 JSON。
func getJson(ctx context.Context, rawURL string, headers map[string]string) (any, error) {
	res, err := request(ctx, rawURL, reqOptions{headers: mergeHeaders(map[string]string{"Accept": "application/json, text/plain, */*"}, headers)})
	if err != nil {
		return nil, err
	}
	if !res.OK() {
		return nil, fmt.Errorf("HTTP %d %s", res.Status, cutRunes(rawURL, 80))
	}
	var v any
	if err := res.JSON(&v); err != nil {
		return nil, err
	}
	return v, nil
}

func mergeHeaders(base, extra map[string]string) map[string]string {
	out := make(map[string]string, len(base)+len(extra))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

// encodeURI 对应 JS 的 encodeURIComponent（未编码字符集一致；url.QueryEscape 会对空格等用不同规则）。
func encodeURI(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
			strings.IndexByte("-_.!~*'()", c) >= 0 {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&15])
	}
	return b.String()
}

func isHTTPURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

package main

import (
	"context"
	"fmt"
	"strings"
)

func settingsForParse() (map[string]any, error) {
	cfg, err := readSettings()
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"strategy":       cfg["parseStrategy"],
		"demoApiHost":    cfg["demoApiHost"],
		"nologoEndpoint": cfg["nologoEndpoint"],
		"nologoToken":    cfg["nologoToken"],
	}, nil
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

/**
 * @param text 分享口令原文或链接（抖音 / 小红书 / X）
 * @param cfg  { strategy, demoApiHost, nologoEndpoint, nologoToken }
 */
func parseDouyin(ctx context.Context, text string, cfg map[string]any) (map[string]any, error) {
	source, err := extractShareUrl(text)
	if err != nil {
		return nil, err
	}
	// 小红书靠移动端 UA 的 SSR 就能拿到直链，和抖音那三条需要签名接口的链路完全不同，先分流。
	if isXhsLink(source) {
		result, err := parseXiaohongshu(ctx, source)
		if err != nil {
			return nil, err
		}
		result["source"] = source
		result["via"] = "xhs:ssr"
		result["attempts"] = []map[string]any{{"method": "xhs:ssr", "ok": true, "message": ""}}
		return result, nil
	}
	// X 先走官方 syndication、失败自动退到 fxtwitter 备用源，同样不进抖音三条链路。
	if isXLink(source) {
		result, attempts, err := parseTwitterWithAttempts(ctx, source)
		if err != nil {
			return nil, err
		}
		result["source"] = source
		// via 兼容旧消费方：保持 x:syndication 作为平台级标记，真实来源看 attempts 最后一条
		result["via"] = "x:syndication"
		for _, a := range attempts {
			if truthy(a["ok"]) {
				result["via"] = a["method"]
				break
			}
		}
		result["attempts"] = attempts
		return result, nil
	}
	strategy := asString(orVal(cfg["strategy"], "auto"))
	link, kind := source, ""
	if strategy == "auto" {
		link, kind = resolveShortLink(ctx, source)
	}
	var chain []string
	switch {
	case strategy == "auto" && kind == "video":
		chain = []string{"demoApi", "nologo"}
	case strategy == "auto":
		chain = []string{"seo", "demoApi", "nologo"}
	default:
		chain = []string{strategy}
	}
	attempts := []map[string]any{}

	for _, method := range chain {
		if method == "nologo" && !(truthy(cfg["nologoEndpoint"]) && truthy(cfg["nologoToken"])) {
			attempts = append(attempts, map[string]any{"method": method, "ok": false, "message": "未配置备用接口，已跳过"})
			continue
		}
		var result map[string]any
		var err error
		switch method {
		case "seo":
			result, err = parseViaSeo(ctx, link)
		case "demoApi":
			result, err = demoParseOnce(ctx, link, asString(orVal(cfg["demoApiHost"], demoHostDefault)))
		default:
			result, err = parseViaNologo(ctx, link, asString(cfg["nologoEndpoint"]), asString(cfg["nologoToken"]))
		}
		if err == nil {
			result["source"] = source
			result["via"] = method
			attempts = append(attempts, map[string]any{"method": method, "ok": true, "message": ""})
			result["attempts"] = attempts
			return result, nil
		}
		attempts = append(attempts, map[string]any{"method": method, "ok": false, "message": errText(err)})
		// 风控类失败换下一条链路是有意义的；参数类失败（口令里没链接）已经在上抛了
	}
	var detail []string
	for _, a := range attempts {
		detail = append(detail, fmt.Sprintf("%s: %s", a["method"], a["message"]))
	}
	return nil, fmt.Errorf("三条解析链路都没成功（%s）", strings.Join(detail, " / "))
}

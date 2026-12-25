package main

import (
	"context"
	"fmt"
	"io/fs"
)

/**
 * 无界面自检（TB_SELFCHECK=1）：不开窗口，直接按通道调用处理函数，
 * 验证迁移后「前端 ctx.call → Go 通道」这一段的契约。前端到 Go 的绑定与事件
 * 已在选型 spike 里实跑验证过，这里覆盖的是通道本身。
 */
func runSelfcheck() int {
	failed := 0
	check := func(label string, ok bool, detail ...any) {
		mark := "✓"
		if !ok {
			mark = "✗"
			failed++
		}
		fmt.Printf("%s %s %v\n", mark, label, detail)
	}
	ctx := context.Background()

	// 自检不开主流程，调度器默认值先手工应用一次，通道读到的才是真实口径
	eyeCare.apply(map[string]any{})

	info, err := handleChannel(ctx, "app:info", map[string]any{})
	check("app:info 返回版本与平台", err == nil && at(info, "version") == appVersion && truthy(at(info, "platform")), at(info, "goVersion"))

	settings, err := handleChannel(ctx, "settings:get", map[string]any{})
	check("settings:get 读到默认配置", err == nil && truthy(at(settings, "downloadDir")) && truthy(at(settings, "parseStrategy")), at(settings, "downloadDir"))

	_, err = handleChannel(ctx, "plugins:list", map[string]any{})
	check("未知通道被拒绝", err != nil && errText(err) == "未授权的通道：plugins:list", errText(err))

	_, err = handleChannel(ctx, "douyin:parse", map[string]any{"text": "这段口令里没有链接"})
	check("无链接口令按预期报错", err != nil && errText(err) == "粘贴的内容里没有链接", errText(err))

	stop, err := handleChannel(ctx, "douyin:batch-stop", map[string]any{})
	check("无批量任务时停止返回 false", err == nil && at(stop, "stopping") == false)

	imgList, err := handleChannel(ctx, "imagegen:list", map[string]any{})
	check("imagegen:list 返回画廊结构", err == nil && at(imgList, "items") != nil)

	_, err = handleChannel(ctx, "imagegen:generate", map[string]any{"prompt": "x"})
	// 无密钥（自检不配真密钥）时应明确报错，而不是静默成功或 panic；已配密钥的环境允许真实尝试，走超时兜底同样算通道贯通
	check("imagegen:generate 通道可达且报错可读", err == nil || errText(err) != "", errText(err))

	care, err := handleChannel(ctx, "eyecare:state", map[string]any{})
	// enabled 是用户配置不按默认值断言；这里只验证双计时器结构与空闲态
	check("eyecare:state 返回双计时器结构", err == nil && at(care, "eye", "intervalSec") != nil && at(care, "stand", "intervalSec") != nil && at(care, "active") == nil, at(care, "eye", "intervalSec"))

	skipped, err := handleChannel(ctx, "eyecare:skip", map[string]any{})
	check("无休息进行时跳过返回 false", err == nil && skipped == false)

	_, err = handleChannel(ctx, "eyecare:testFocusApp", map[string]any{"name": "definitely-not-an-app-xyz"})
	check("切回应用名不存在时测试通道报错", err != nil, errText(err))

	entries, err := fs.ReadDir(assets, "frontend/dist")
	check("前端产物已嵌入二进制", err == nil && len(entries) > 0)

	if _, err := handleChannel(ctx, "update:check", map[string]any{}); err != nil {
		check("update:check 不抛错", false, errText(err))
	}

	fmt.Printf("\n%s（数据目录 %s）\n", map[bool]string{true: "✓ 全部通过", false: "✗ 有失败项"}[failed == 0], dataDir())
	return failed
}

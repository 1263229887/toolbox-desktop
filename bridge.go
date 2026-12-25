package main

import (
	"context"
	"encoding/json"
	"log"
)

/**
 * Bridge 是渲染进程能力的唯一入口：前端 ctx.js 按通道名调用（douyin:parse、media:save…），
 * 返回 { ok, data | error }。Electron 时代靠 preload 的一张白名单放行通道，
 * 这里改成 switch 里列出的才是可调用的，语义相同。
 */
type Bridge struct{}

type bridgeResult struct {
	OK    bool   `json:"ok"`
	Data  any    `json:"data,omitempty"`
	Error string `json:"error,omitempty"`
}

func (b *Bridge) Invoke(channel, payload string) (string, error) {
	args := map[string]any{}
	if payload != "" {
		// 载荷不是对象时按空载荷处理，交给各通道的必填校验报错
		_ = json.Unmarshal([]byte(payload), &args)
	}
	data, err := handleChannel(context.Background(), channel, args)
	res := bridgeResult{OK: err == nil, Data: data}
	if err != nil {
		res.Data = nil
		res.Error = errText(err)
	}
	out, marshalErr := json.Marshal(res)
	if marshalErr != nil {
		// 结果里有无法序列化的值（通道内部错误），按失败返回而不是让前端卡在无响应上
		fallback, _ := json.Marshal(bridgeResult{Error: marshalErr.Error()})
		return string(fallback), nil
	}
	return string(out), nil
}

func handleChannel(ctx context.Context, channel string, args map[string]any) (any, error) {
	switch channel {
	case "transfer:addresses", "transfer:start", "transfer:pick", "transfer:send", "transfer:state", "transfer:remove", "transfer:stop":
		return transferAction(channel[len("transfer:"):], args)
	case "android:state":
		return androidShareState(), nil
	case "android:open", "android:pick", "android:stop":
		return androidShareAction(channel[len("android:"):], args)
	case "workspace:apps":
		return workspaceApps()
	case "workspace:running":
		return workspaceRunning(args)
	case "workspace:action":
		return workspaceAction(args)
	case "app:info":
		return appInfo(), nil
	case "settings:get":
		return readSettings()
	case "settings:reset":
		next, err := resetSettings()
		if err == nil {
			eyeCare.apply(next)
		}
		return next, err
	case "settings:set":
		// 生图密钥只进 secrets.json：前端在设置页改一次就落凭证文件，普通设置里不留痕
		imageKey, hasImageKey := args["imagegenApiKey"]
		if hasImageKey {
			delete(args, "imagegenApiKey")
			if _, serr := writeSecrets(map[string]any{"imagegenApiKey": asString(imageKey)}); serr != nil {
				return nil, serr
			}
		}
		next, err := writeSettings(args)
		// 刚写入的密钥回带给前端，否则设置页字段会被返回值冲成空白（值其实已落盘）
		if err == nil && hasImageKey && next != nil {
			next["imagegenApiKey"] = asString(imageKey)
		}
		if err == nil {
			eyeCare.apply(next)
		}
		return next, err
	case "imagegen:models":
		return imagegenModels(ctx)
	case "imagegen:generate":
		return imagegenGenerate(ctx, args)
	case "imagegen:list":
		return imagegenList()
	case "imagegen:save":
		return imagegenSave(asString(args["name"]))
	case "imagegen:delete":
		return imagegenDelete(asString(args["name"]))
	case "eyecare:state":
		return eyeCare.state(), nil
	case "eyecare:skip":
		return eyeCare.skip(), nil
	case "eyecare:preview":
		return eyeCare.preview(), nil
	case "eyecare:testFocusApp":
		return testFocusAppAction(asString(args["name"]))
	case "douyin:parse":
		cfg, err := settingsForParse()
		if err != nil {
			return nil, err
		}
		result, err := parseDouyin(ctx, asString(args["text"]), cfg)
		if err != nil {
			return nil, err
		}
		return proxifyMedia(result), nil
	case "douyin:author-posts":
		cfg, err := settingsForParse()
		if err != nil {
			return nil, err
		}
		cfg["count"] = args["count"]
		cfg["cursor"] = args["cursor"]
		result, err := authorPosts(ctx, asString(args["input"]), cfg)
		if err != nil {
			return nil, err
		}
		return proxifyMedia(result), nil
	case "media:save":
		return mediaSave(ctx, asSlice(args["items"]), asString(args["folder"]), asString(args["title"]))
	case "douyin:batch-save":
		return batchSave(ctx, asSlice(args["posts"]), asString(args["author"]))
	case "douyin:batch-stop":
		return batchStop(), nil
	case "dialog:pickFolder":
		return pickFolder(asString(args["defaultPath"]))
	case "shell:openPath":
		return openPath(asString(args["target"]))
	case "clipboard:readText":
		text, _ := appRef.Clipboard.Text()
		return text, nil
	case "log:error":
		log.Printf("[renderer:error] %s", asString(args["message"]))
		return true, nil
	case "update:check", "update:download", "update:install", "update:releasePage":
		return updateAction(channel)
	}
	return nil, errUnknownChannel(channel)
}

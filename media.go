package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var mediaHeaders = map[string]string{"User-Agent": uaBot, "Referer": douyinReferer}

// progressMeter 把逐块的下载进度收敛到约 10 次/秒：每次进度都是一次跨进程事件，大文件逐块发纯属浪费。
type progressMeter struct {
	last time.Time
	emit func(received, total int64)
}

func (m *progressMeter) update(received, total int64) {
	now := time.Now()
	finished := total > 0 && received >= total
	if !finished && now.Sub(m.last) < 100*time.Millisecond {
		return
	}
	m.last = now
	m.emit(received, total)
}

func extOf(item map[string]any) string {
	if ext := asString(item["ext"]); ext != "" {
		return ext
	}
	if asString(item["type"]) == "video" {
		return ".mp4"
	}
	return ".jpg"
}

/**
 * 批量落地。图片和视频都走同一条流式下载，失败项不影响成功项，
 * 因为一张 15 图的图文里挂两张是常态，不能因为尾巴失败就把前面全丢掉。
 */
func mediaSave(ctx context.Context, items []any, folder, title string) (map[string]any, error) {
	cfg, err := readSettings()
	if err != nil {
		return nil, err
	}
	sub := asString(folder)
	if sub == "" {
		sub = "douyin"
	}
	dir := filepath.Join(asString(cfg["downloadDir"]), sub, stamp())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	saved := []map[string]any{}
	failed := []map[string]any{}
	total := len(items)
	done := 0

	for i, raw := range items {
		item := asMap(raw)
		typ := asString(item["type"])
		base := fmt.Sprintf("%03d", i+1)
		if typ == "video" {
			base = safeName(title, fmt.Sprintf("video-%d", i+1))
		}
		dest := filepath.Join(dir, base+extOf(item))
		rawTarget := realURL(asString(item["url"]))
		meter := &progressMeter{emit: func(received, _ int64) {
			// 与 Electron 版事件形状一致：此阶段 total 是条目总数，字节数不在此事件里
			emit("media:progress", map[string]any{"phase": "item", "index": i, "dest": dest, "received": received, "done": done, "total": total})
		}}
		size, err := downloadFile(ctx, rawTarget, dest, headersForMedia(rawTarget), 0, nil, 8, 0, meter.update)
		if err != nil {
			failed = append(failed, map[string]any{"index": i, "url": rawTarget, "error": errText(err)})
		} else {
			saved = append(saved, map[string]any{"name": filepath.Base(dest), "size": size, "type": typ})
		}
		done++
		emit("media:progress", map[string]any{"phase": "overall", "done": done, "total": total})
	}
	return map[string]any{"dir": dir, "saved": saved, "failed": failed}, nil
}

var batch struct {
	sync.Mutex
	stop   chan struct{}
	active bool
}

func batchStop() map[string]any {
	batch.Lock()
	defer batch.Unlock()
	if !batch.active {
		return map[string]any{"stopping": false}
	}
	select {
	case <-batch.stop:
	default:
		close(batch.stop)
	}
	return map[string]any{"stopping": true}
}

func batchActive() bool {
	batch.Lock()
	defer batch.Unlock()
	return batch.active
}

/** 抖音标题基本是「文案 + 一串 #话题」，直接拿来当文件名会长到没法看，截到第一个话题前 */
func postStem(post map[string]any, index int) string {
	caption := cutRunes(strings.TrimSpace(strings.Join(strings.Fields(strings.Split(asString(post["title"]), "#")[0]), " ")), 40)
	// JS 的 `caption || post.id`：空标题回落到作品 id，id 也缺时 safeName 用自己的兜底
	fallback := asString(orVal(post["id"], "untitled"))
	return fmt.Sprintf("%02d-%s", index+1, safeName(asString(orVal(caption, fallback)), fallback))
}

/**
 * 作者作品批量下载。三个实测事实决定了它的形态：
 *  - 直链只有 3 小时有效期，所以「先把 N 条解析完再慢慢下」不成立；必须一条落完再进下一条。
 *  - 串行不并发：个人用量下多路并发省不了多少时间，却要多处理一套进度归属。
 *  - 间隔只在出错后拉长：对面是令牌桶 + 端点熔断，预先按序号递增只会白白拖慢自己。
 */
func batchSave(ctx context.Context, posts []any, author string) (map[string]any, error) {
	cfg, err := settingsForParse()
	if err != nil {
		return nil, err
	}
	settings, err := readSettings()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(asString(settings["downloadDir"]), "douyin", safeName(author, "作者作品")+"-"+stamp())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}

	stop := make(chan struct{})
	batch.Lock()
	if batch.active {
		batch.Unlock()
		return nil, errors.New("已有批量下载在运行")
	}
	batch.stop = stop
	batch.active = true
	batch.Unlock()
	defer func() {
		batch.Lock()
		batch.active = false
		batch.stop = nil
		batch.Unlock()
	}()

	// 解析请求也要能被「停止」打断
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-stop:
			cancel()
		case <-ctx.Done():
		}
	}()

	total := len(posts)
	saved := []map[string]any{}
	failed := []map[string]any{}
	done := 0
	gap := 1200.0
	streak := 0
	send := func(p map[string]any) {
		p["done"] = done
		p["total"] = total
		emit("douyin:batch-progress", p)
	}
	isStopped := func() bool { return stopped(stop) }

	for i, raw := range posts {
		if isStopped() {
			break
		}
		post := asMap(raw)
		id := asString(post["id"])
		// 一条图文可能有十几张图，中途失败就从头重下太浪费：按下标记住已落地的，重试只补剩下的
		landed := map[int]bool{}
		var items []any
		if !truthy(post["needsParse"]) {
			items = append(items, asSlice(post["items"])...)
		}
		lastError := ""
		for attempt := 0; attempt < 3; attempt++ {
			if isStopped() {
				break
			}
			errRun := func() error {
				if len(items) == 0 {
					res, err := parseDouyin(ctx, asString(orVal(post["webUrl"], post["id"])), cfg)
					if err != nil {
						return err
					}
					items = asSlice(res["items"])
				}
				for k, rawIt := range items {
					if isStopped() {
						break
					}
					if landed[k] {
						continue
					}
					it := asMap(rawIt)
					stem := postStem(post, i)
					if len(items) > 1 {
						stem = fmt.Sprintf("%s-%d", stem, k+1)
					}
					name := stem + extOf(it)
					send(map[string]any{"phase": "post", "index": i, "id": id, "title": post["title"], "state": "downloading", "file": name, "fileIndex": k + 1, "fileTotal": len(items)})
					meter := &progressMeter{emit: func(received, bytesTotal int64) {
						send(map[string]any{"phase": "file", "index": i, "id": id, "file": name, "received": received, "total": bytesTotal})
					}}
					target := realURL(asString(it["url"]))
					r, err := downloadFile(ctx, target, filepath.Join(dir, name), headersForMedia(target), 0, stop, 3, int64(num(it["sizeBytes"])), meter.update)
					if err != nil {
						return err
					}
					landed[k] = true
					saved = append(saved, map[string]any{"name": name, "size": r})
				}
				return nil
			}()
			if errRun == nil {
				lastError = ""
				break
			}
			lastError = errText(errRun)
			// 直链可能已经过期，下一轮只重解析这一条，不回头刷整个列表
			items = nil
			if isStopped() {
				break
			}
			// 上游给了明确的冷却时长，就照它说的等，别自己猜倍数
			cool := 0
			var risk *UpstreamRisk
			if errors.As(errRun, &risk) {
				// JS：`e.retryAfter || 60` —— 上游没给时长时按 60 秒等
				cool = risk.retryAfter
				if cool == 0 {
					cool = 60
				}
				if cool < 5 {
					cool = 5
				} else if cool > 180 {
					cool = 180
				}
			}
			if attempt < 2 {
				state := "retrying"
				if cool > 0 {
					state = "cooling"
				}
				send(map[string]any{"phase": "post", "index": i, "id": id, "title": post["title"], "state": state, "error": lastError, "waitSec": cool})
				for s := 0; s < cool && !isStopped(); s++ {
					time.Sleep(time.Second)
				}
			}
		}
		done++
		state := "done"
		if lastError != "" {
			state = "failed"
			failed = append(failed, map[string]any{"index": i, "id": id, "title": post["title"], "error": lastError})
			streak++
			if streak >= 2 {
				gap = gap * 2
			} else {
				gap = gap * 1.6
			}
			if gap > 15000 {
				gap = 15000
			}
		} else {
			streak = 0
			gap = gap * 0.7
			if gap < 1200 {
				gap = 1200
			}
		}
		send(map[string]any{"phase": "overall", "index": i, "id": id, "state": state, "error": lastError, "gap": int(gap)})
		if i < total-1 && !isStopped() {
			select {
			case <-time.After(time.Duration(gap) * time.Millisecond):
			case <-stop:
			}
		}
	}
	wasStopped := isStopped()
	emit("douyin:batch-progress", map[string]any{"phase": "end", "stopped": wasStopped, "done": done, "total": total})
	return map[string]any{"dir": dir, "saved": saved, "failed": failed, "stopped": wasStopped}, nil
}

package main

import (
	"testing"
	"time"
)

// eyeCareHarness 用假时钟驱动调度器，窗口钩子只计数不真开窗。
type eyeCareHarness struct {
	s      *eyeCareScheduler
	now    time.Time
	opened []breakSession
	closed int
}

func newEyeCareHarness(eyeInterval, eyeRest, standInterval, standRest time.Duration) *eyeCareHarness {
	h := &eyeCareHarness{s: &eyeCareScheduler{}, now: time.Unix(0, 0)}
	h.s.now = func() time.Time { return h.now }
	h.s.openBreak = func(session breakSession) { h.opened = append(h.opened, session) }
	h.s.closeBreak = func() { h.closed++ }
	h.s.cfg = eyeCareConfig{
		Enabled:       true,
		EyeInterval:   eyeInterval,
		EyeRest:       eyeRest,
		StandInterval: standInterval,
		StandRest:     standRest,
	}
	return h
}

// advance 按 tick 步长推进，模拟真实循环的逐 tick 累计。
func (h *eyeCareHarness) advance(d time.Duration) {
	end := h.now.Add(d)
	for h.now.Before(end) {
		step := min(tickInterval, end.Sub(h.now))
		h.now = h.now.Add(step)
		h.s.tick(h.now, step)
	}
}

func (h *eyeCareHarness) active() *breakSession {
	h.s.mu.Lock()
	defer h.s.mu.Unlock()
	return h.s.active
}

func (h *eyeCareHarness) remainSec(t *testing.T, timer string) float64 {
	t.Helper()
	state := h.s.state()
	block, ok := state[timer].(map[string]any)
	if !ok {
		t.Fatalf("state 里没有 %s 计时器: %+v", timer, state)
	}
	return block["remainSec"].(float64)
}

func TestEyeBreakFiresAndResets(t *testing.T) {
	h := newEyeCareHarness(20*time.Minute, 20*time.Second, 60*time.Minute, 5*time.Minute)

	h.advance(20*time.Minute - tickInterval)
	if len(h.opened) != 0 {
		t.Fatalf("20 分钟前不该触发，已触发 %d 次", len(h.opened))
	}
	h.advance(tickInterval)
	if len(h.opened) != 1 || h.opened[0].Kind != breakEye {
		t.Fatalf("20 分钟应触发远眺，实际 %+v", h.opened)
	}
	if h.opened[0].Total != 20 {
		t.Fatalf("远眺休息应为 20 秒，实际 %v", h.opened[0].Total)
	}

	// 休息期间不再触发，到点自动收；起身倒计时同时被冻结（60m-20m 而不是再少 20 秒）
	h.advance(20 * time.Second)
	if h.closed != 1 || h.active() != nil {
		t.Fatalf("休息到点应收窗，closed=%d active=%+v", h.closed, h.active())
	}
	if got := h.remainSec(t, "stand"); got != 40*60 {
		t.Fatalf("休息期间起身倒计时不该走表，剩余 %v", got)
	}

	// 归零后重新计满才会再触发
	h.advance(19 * time.Minute)
	if len(h.opened) != 1 {
		t.Fatalf("未满间隔不该再次触发")
	}
	h.advance(time.Minute)
	if len(h.opened) != 2 || h.opened[1].Kind != breakEye {
		t.Fatalf("满 20 分钟应再次触发远眺，实际 %+v", h.opened)
	}
}

func TestStandBreakWinsOverlapAndCoversEye(t *testing.T) {
	h := newEyeCareHarness(20*time.Minute, 20*time.Second, 60*time.Minute, 5*time.Minute)

	// 墙钟 61 分钟含两次 20 秒远眺休息，工作时长正好走满 60 分钟
	h.advance(61 * time.Minute)
	if len(h.opened) != 3 {
		t.Fatalf("应先触发两次远眺、再在 60 分钟处触发起身，实际 %d 次", len(h.opened))
	}
	if h.opened[2].Kind != breakStand || h.opened[2].Total != 5*60 {
		t.Fatalf("远眺与起身同时到点应以起身活动为准，实际 %+v", h.opened[2])
	}
	// 两次远眺休息已在推进过程中自然结束
	if h.closed != 2 || h.active().Kind != breakStand {
		t.Fatalf("61 分钟后应处于起身休息中，closed=%d active=%+v", h.closed, h.active())
	}

	// 起身休息从 61:00 起还剩 4:40；正好推到收窗点，不留多余的工作时间
	h.advance(4*time.Minute + 40*time.Second)
	if h.closed != 3 || h.active() != nil {
		t.Fatalf("起身休息到点应收窗")
	}
	// 起身这段同时算一次远眺：计时归零，所以剩余是满间隔且不会立刻又到点
	if got := h.remainSec(t, "eye"); got != 20*60 {
		t.Fatalf("起身活动后远眺计时应归零，剩余 %v", got)
	}
	h.advance(500 * time.Millisecond)
	if len(h.opened) != 3 {
		t.Fatalf("起身活动结束不应立刻触发远眺")
	}
	h.advance(20 * time.Minute)
	if len(h.opened) != 4 || h.opened[3].Kind != breakEye {
		t.Fatalf("起身活动后满 20 分钟应触发远眺，实际 %+v", h.opened[3])
	}
}

func TestApplyDisabledClosesBreakAndResets(t *testing.T) {
	h := newEyeCareHarness(20*time.Minute, 20*time.Second, 60*time.Minute, 5*time.Minute)

	h.advance(10 * time.Minute)
	h.s.apply(map[string]any{"eyeCareEnabled": false})
	if h.closed != 0 || h.active() != nil {
		t.Fatalf("没在休息中，关闭不该关窗")
	}
	h.advance(10 * time.Minute)
	if len(h.opened) != 0 {
		t.Fatalf("关闭后不应触发任何提醒")
	}

	h.s.apply(map[string]any{"eyeCareEnabled": true})
	h.advance(10 * time.Minute)
	if len(h.opened) != 0 {
		t.Fatalf("重新开启后计时应从零开始，实际触发 %+v", h.opened)
	}
	h.advance(10 * time.Minute)
	if len(h.opened) != 1 {
		t.Fatalf("重新开启满 20 分钟应触发")
	}

	// 休息进行中关闭：立刻收窗
	h.s.apply(map[string]any{"eyeCareEnabled": false})
	if h.closed != 1 || h.active() != nil {
		t.Fatalf("休息中关闭应立刻收窗，closed=%d active=%+v", h.closed, h.active())
	}
}

func TestShorterIntervalAppliesImmediately(t *testing.T) {
	h := newEyeCareHarness(20*time.Minute, 20*time.Second, 60*time.Minute, 5*time.Minute)

	h.advance(10 * time.Minute)
	h.s.apply(map[string]any{"eyeCareInterval": 5})
	h.advance(500 * time.Millisecond)
	if len(h.opened) != 1 || h.opened[0].Kind != breakEye {
		t.Fatalf("已累计 10 分钟超过新间隔 5 分钟，下一个 tick 就该触发，实际 %+v", h.opened)
	}
}

func TestSkipEndsBreakLikeNaturalFinish(t *testing.T) {
	h := newEyeCareHarness(20*time.Minute, 20*time.Second, 60*time.Minute, 5*time.Minute)

	h.advance(20 * time.Minute)
	if !h.s.skip() || h.closed != 1 || h.active() != nil {
		t.Fatalf("跳过应结束当前休息")
	}
	h.advance(500 * time.Millisecond)
	if len(h.opened) != 1 {
		t.Fatalf("跳过后不应立刻重新触发")
	}
	if h.s.skip() {
		t.Fatalf("没有休息进行时 skip 应返回 false")
	}
}

func TestPreviewOnlyWhenEnabledAndIdle(t *testing.T) {
	h := newEyeCareHarness(20*time.Minute, 20*time.Second, 60*time.Minute, 5*time.Minute)

	if !h.s.preview() || len(h.opened) != 1 || h.opened[0].Kind != breakEye {
		t.Fatalf("空闲时应可预览远眺")
	}
	if h.s.preview() {
		t.Fatalf("休息进行中不应重复预览")
	}
	h.s.skip()

	h.s.apply(map[string]any{"eyeCareEnabled": false})
	if h.s.preview() {
		t.Fatalf("功能关闭时不应预览")
	}
}

func TestParseEyeCareConfigClampsAndCoerces(t *testing.T) {
	got := parseEyeCareConfig(map[string]any{
		"eyeCareEnabled":  false,
		"eyeCareInterval": 0,
		"eyeCareRest":     1,
		"standUpInterval": "30",
		"standUpRest":     -5,
		"eyeCareFocusApp": "  Visual Studio Code  ",
	})
	if got.Enabled {
		t.Fatalf("显式 false 应生效")
	}
	if got.EyeInterval != minInterval || got.EyeRest != minEyeRest || got.StandRest != minStandRest {
		t.Fatalf("0/负值应收到下限，实际 %+v", got)
	}
	if got.StandInterval != 30*time.Minute {
		t.Fatalf("数字字符串应被解析，实际 %v", got.StandInterval)
	}
	if got.FocusApp != "Visual Studio Code" {
		t.Fatalf("切回应用名应去首尾空白，实际 %q", got.FocusApp)
	}

	// 旧配置文件没有护眼字段：按默认值走且开启、不固定切回应用
	legacy := parseEyeCareConfig(map[string]any{"downloadDir": "/tmp"})
	if legacy.EyeInterval != time.Duration(defaultEyeIntervalMin)*time.Minute ||
		legacy.EyeRest != time.Duration(defaultEyeRestSec)*time.Second ||
		legacy.StandInterval != time.Duration(defaultStandIntervalMin)*time.Minute ||
		legacy.StandRest != time.Duration(defaultStandRestMin)*time.Minute ||
		!legacy.Enabled || legacy.FocusApp != "" {
		t.Fatalf("缺字段应回落默认值，实际 %+v", legacy)
	}
}

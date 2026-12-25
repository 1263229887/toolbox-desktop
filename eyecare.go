package main

import (
	"errors"
	"log"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

/**
 * 护眼提醒：远眺（默认每 20 分钟休息 20 秒）与起身活动（默认每 60 分钟休息 5 分钟）两类倒计时。
 *
 * 口径：
 *   - 间隔只在「没有休息进行」时累计。休息本身就是在休息，不该把这段也算成用眼时间，
 *     否则 5 分钟起身活动一结束，远眺倒计时立刻又到点。
 *   - 两者撞在一起时起身活动优先，并且这段起身活动同时算作一次远眺（远眺计时一并归零）。
 *   - 计时只按 time.Now 的差值累加，系统休眠造成的空档不计入，锁屏挂机回来不会被连环轰炸。
 *
 * 窗口操作通过 openBreak / closeBreak 两个钩子交给 main 注入，测试里留空即可只测时间逻辑。
 */

type breakKind string

const (
	breakEye   breakKind = "eye"
	breakStand breakKind = "stand"
)

// 四个默认值同时是 settingDefaults 的来源，别在那边再抄一份字面量。
const (
	defaultEyeIntervalMin   = 20 // 远眺间隔（分钟）
	defaultEyeRestSec       = 20 // 远眺休息（秒）
	defaultStandIntervalMin = 60 // 起身间隔（分钟）
	defaultStandRestMin     = 5  // 起身休息（分钟）
)

const (
	minInterval   = time.Minute
	minEyeRest    = 5 * time.Second
	minStandRest  = time.Minute
	tickInterval  = 500 * time.Millisecond
	sleepGapReset = 5 * time.Second
)

type breakSession struct {
	Kind   breakKind `json:"kind"`
	Total  float64   `json:"total"`  // 秒
	EndsAt int64     `json:"endsAt"` // 毫秒时间戳，与前端 Date.now 同一时钟
}

func (b *breakSession) endsAtTime() time.Time { return time.UnixMilli(b.EndsAt) }

type eyeCareConfig struct {
	Enabled       bool
	EyeInterval   time.Duration
	EyeRest       time.Duration
	StandInterval time.Duration
	StandRest     time.Duration
	// FocusApp 非空时，休息结束后固定把焦点切给这个应用（macOS 的应用名，如
	// "Visual Studio Code"），替代「自动还给休息前的前台应用」；空则走自动行为。
	FocusApp string
}

type eyeCareScheduler struct {
	mu           sync.Mutex
	cfg          eyeCareConfig
	eyeElapsed   time.Duration
	standElapsed time.Duration
	active       *breakSession

	now        func() time.Time
	openBreak  func(breakSession)
	closeBreak func()
}

var eyeCare eyeCareScheduler

// asNumber 兼容 JSON 数字与手改配置文件时写成的数字字符串。
func asNumber(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(x, 64)
		return f, err == nil
	}
	return 0, false
}

func parseEyeCareConfig(cfg map[string]any) eyeCareConfig {
	out := eyeCareConfig{
		Enabled:       true,
		EyeInterval:   time.Duration(defaultEyeIntervalMin) * time.Minute,
		EyeRest:       time.Duration(defaultEyeRestSec) * time.Second,
		StandInterval: time.Duration(defaultStandIntervalMin) * time.Minute,
		StandRest:     time.Duration(defaultStandRestMin) * time.Minute,
	}
	if enabled, ok := cfg["eyeCareEnabled"].(bool); ok {
		out.Enabled = enabled
	}
	if v, ok := asNumber(cfg["eyeCareInterval"]); ok {
		out.EyeInterval = time.Duration(v * float64(time.Minute))
	}
	if v, ok := asNumber(cfg["eyeCareRest"]); ok {
		out.EyeRest = time.Duration(v * float64(time.Second))
	}
	if v, ok := asNumber(cfg["standUpInterval"]); ok {
		out.StandInterval = time.Duration(v * float64(time.Minute))
	}
	if v, ok := asNumber(cfg["standUpRest"]); ok {
		out.StandRest = time.Duration(v * float64(time.Minute))
	}
	out.FocusApp = strings.TrimSpace(asString(cfg["eyeCareFocusApp"]))
	// 下限只防 0 / 负数造成的「休息一结束立刻又到点」死循环，不替用户改合理的值
	out.EyeInterval = max(out.EyeInterval, minInterval)
	out.EyeRest = max(out.EyeRest, minEyeRest)
	out.StandInterval = max(out.StandInterval, minInterval)
	out.StandRest = max(out.StandRest, minStandRest)
	return out
}

func (s *eyeCareScheduler) run() {
	last := s.now()
	ticker := time.NewTicker(tickInterval)
	defer ticker.Stop()
	for range ticker.C {
		now := s.now()
		delta := now.Sub(last)
		last = now
		if delta > sleepGapReset {
			// 休眠唤醒或长时间卡顿：这段空档不算用眼时间
			delta = 0
		}
		s.tick(now, delta)
	}
}

func (s *eyeCareScheduler) tick(now time.Time, delta time.Duration) {
	s.mu.Lock()
	if !s.cfg.Enabled {
		s.mu.Unlock()
		return
	}
	if s.active != nil {
		if now.Before(s.active.endsAtTime()) {
			s.mu.Unlock()
			return
		}
		s.finishLocked()
		s.mu.Unlock()
		if s.closeBreak != nil {
			s.closeBreak()
		}
		return
	}

	s.eyeElapsed += delta
	s.standElapsed += delta
	var session breakSession
	switch {
	case s.standElapsed >= s.cfg.StandInterval:
		session = s.beginLocked(breakStand, s.cfg.StandRest, now)
	case s.eyeElapsed >= s.cfg.EyeInterval:
		session = s.beginLocked(breakEye, s.cfg.EyeRest, now)
	default:
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	if s.openBreak != nil {
		s.openBreak(session)
	}
}

func (s *eyeCareScheduler) beginLocked(kind breakKind, total time.Duration, now time.Time) breakSession {
	session := breakSession{Kind: kind, Total: total.Seconds(), EndsAt: now.Add(total).UnixMilli()}
	s.active = &session
	return session
}

// finishLocked 按刚结束的休息类型重置计时：起身活动同时算作一次远眺。
func (s *eyeCareScheduler) finishLocked() {
	if s.active.Kind == breakStand {
		s.standElapsed = 0
		s.eyeElapsed = 0
	} else {
		s.eyeElapsed = 0
	}
	s.active = nil
}

// apply 在设置变化后调用：关闭功能时清零计时并收掉正在进行的休息，重新开启从零计起。
func (s *eyeCareScheduler) apply(cfg map[string]any) {
	next := parseEyeCareConfig(cfg)
	s.mu.Lock()
	s.cfg = next
	var closeFn func()
	if !next.Enabled {
		if s.active != nil {
			s.active = nil
			closeFn = s.closeBreak
		}
		s.eyeElapsed = 0
		s.standElapsed = 0
	}
	s.mu.Unlock()
	if closeFn != nil {
		closeFn()
	}
}

// skip 让用户提前结束当前这次休息，计时效果与自然结束相同。
func (s *eyeCareScheduler) skip() bool {
	s.mu.Lock()
	if s.active == nil {
		s.mu.Unlock()
		return false
	}
	s.finishLocked()
	closeFn := s.closeBreak
	s.mu.Unlock()
	if closeFn != nil {
		closeFn()
	}
	return true
}

// preview 立刻进入一次远眺休息，用来确认提醒效果，不必等 20 分钟。
func (s *eyeCareScheduler) preview() bool {
	s.mu.Lock()
	if !s.cfg.Enabled || s.active != nil {
		s.mu.Unlock()
		return false
	}
	session := s.beginLocked(breakEye, s.cfg.EyeRest, s.now())
	openFn := s.openBreak
	s.mu.Unlock()
	if openFn != nil {
		openFn(session)
	}
	return true
}

func (s *eyeCareScheduler) focusApp() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.FocusApp
}

func (s *eyeCareScheduler) state() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	state := map[string]any{
		"enabled": s.cfg.Enabled,
		"eye": map[string]any{
			"intervalSec": s.cfg.EyeInterval.Seconds(),
			"restSec":     s.cfg.EyeRest.Seconds(),
			"remainSec":   max(s.cfg.EyeInterval-s.eyeElapsed, 0).Seconds(),
		},
		"stand": map[string]any{
			"intervalSec": s.cfg.StandInterval.Seconds(),
			"restSec":     s.cfg.StandRest.Seconds(),
			"remainSec":   max(s.cfg.StandInterval-s.standElapsed, 0).Seconds(),
		},
	}
	if s.active != nil {
		state["active"] = map[string]any{
			"kind":   string(s.active.Kind),
			"total":  s.active.Total,
			"endsAt": s.active.EndsAt,
		}
	} else {
		state["active"] = nil
	}
	return state
}

// ---- 窗口：每次休息现开现关，平时不多占一个 WebView 的内存 ----

var (
	mainWindow  *application.WebviewWindow
	breakWindow *application.WebviewWindow
	// 休息开始前工具箱主窗口是否就是焦点窗口。不是的话，休息结束后把工具箱藏起来，
	// 让系统把焦点还给用户原来在用的应用，而不是跳回工具箱。
	breakReturnFocus bool
)

func startEyeCare() {
	cfg, err := readSettings()
	if err != nil {
		// 读不出设置时不动调度器的默认配置（关着的不许被误打开），只记日志
		log.Printf("[eyecare] 读取设置失败，按上次配置继续: %v", err)
	} else {
		eyeCare.apply(cfg)
	}
	eyeCare.now = time.Now
	eyeCare.openBreak = openBreakWindow
	eyeCare.closeBreak = closeBreakWindow
	go eyeCare.run()
}

// openBreakWindow 在主窗口所在的那块屏上铺满一个无边框置顶窗口。
// 不用系统的真全屏（会切 Space、带进出场动画、慢半拍），直接按屏幕尺寸盖住整块屏。
func openBreakWindow(session breakSession) {
	// GetScreen / IsFocused 内部也是 InvokeSync，不能放进下面的主线程闭包里嵌套调用
	var screen *application.Screen
	if mainWindow != nil {
		if s, err := mainWindow.GetScreen(); err == nil {
			screen = s
		}
		breakReturnFocus = mainWindow.IsFocused()
	}
	application.InvokeSync(func() {
		if appRef == nil {
			return
		}
		const oversize = 2
		opts := application.WebviewWindowOptions{
			Name:          "break",
			Title:         "休息提醒",
			Frameless:     true,
			AlwaysOnTop:   true,
			DisableResize: true,
			// InitialPosition 的零值是 WindowCentered，会顶掉 X/Y 把窗口建完居中；
			// 必须显式 WindowXY 才按 X/Y 落位
			InitialPosition: application.WindowXY,
			X:               0,
			Y:               0,
			Width:           1440 + oversize,
			Height:          900 + oversize,
			// Wails v3.1.0 建窗时原生尺寸是 width-1/height-1（createNativeWindow
			// 故意缩 1pt），上面超配的 oversize 就是为了盖满整屏；多出的部分溢到屏外。
			// 底色与 BreakView 顶部一致，避免页面加载出来之前白闪一下
			BackgroundColour: breakBackdrop(session.Kind),
			URL:              "/#/break",
			Windows: application.WindowsWindow{
				DisableFramelessWindowDecorations: true,
			},
			Mac: application.MacWindow{
				// 圆角会在四角露出桌面；screenSaver 层级才能盖住菜单栏，floating 层级盖不住
				CornerType:  application.MacWindowCornerTypeSquare,
				WindowLevel: application.MacWindowLevelScreenSaver,
				// 跟到每个 Space（含其他 App 的全屏 Space），切桌面躲不掉
				CollectionBehavior: application.MacWindowCollectionBehaviorCanJoinAllSpaces |
					application.MacWindowCollectionBehaviorStationary |
					application.MacWindowCollectionBehaviorFullScreenAuxiliary,
			},
		}
		if screen != nil && !screen.Bounds.IsEmpty() {
			opts.X, opts.Y = screen.Bounds.X, screen.Bounds.Y
			opts.Width = screen.Bounds.Width + oversize
			opts.Height = screen.Bounds.Height + oversize
		}
		breakWindow = appRef.Window.NewWithOptions(opts)
		breakWindow.Focus()
	})
}

func breakBackdrop(kind breakKind) application.RGBA {
	if kind == breakStand {
		return application.NewRGB(0x1a, 0x15, 0x0c)
	}
	return application.NewRGB(0x10, 0x1b, 0x16)
}

func closeBreakWindow() {
	// 固定切回应用：先激活目标再收窗。收的是后台应用的窗口，焦点不会顺路落到工具箱上闪一下；
	// 激活失败（应用名写错等）就回落到自动还焦点行为。
	activated := false
	if app := eyeCare.focusApp(); app != "" {
		if err := activateApp(app); err != nil {
			log.Printf("[eyecare] 切回应用 %q 失败: %v", app, err)
		} else {
			activated = true
		}
	}
	autoReturn := !activated

	// 自动还焦点：休息前工具箱不是前台时把它收走，焦点才会回到用户原来的应用。
	// macOS 隐藏整个应用（系统会自动激活上一个应用，主窗口留在隐藏状态，点 Dock 图标即恢复）；
	// Windows 没有「藏应用」的概念，只能把主窗口最小化到任务栏。
	// Minimise 内部自带 InvokeSync，必须放在下面的主线程闭包外面。
	if autoReturn && breakWindow != nil && !breakReturnFocus && runtime.GOOS == "windows" && mainWindow != nil {
		mainWindow.Minimise()
	}
	application.InvokeSync(func() {
		if breakWindow == nil {
			return
		}
		if autoReturn && !breakReturnFocus && runtime.GOOS == "darwin" && appRef != nil {
			appRef.Hide()
		}
		breakWindow.Close()
		breakWindow = nil
	})
}

// activateApp 把指定应用调到前台；没在运行的话 macOS 会把它启动起来。
func activateApp(name string) error {
	if runtime.GOOS != "darwin" {
		return errors.New("按应用名切换目前只在 macOS 上支持")
	}
	out, err := exec.Command("open", "-a", name).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return errors.New(msg)
	}
	return nil
}

// testFocusAppAction 是设置页「测试」按钮的通道：立刻切一次，切不动就带回原因。
func testFocusAppAction(name string) (any, error) {
	if name == "" {
		return nil, errors.New("先填应用名再测试")
	}
	if err := activateApp(name); err != nil {
		return nil, err
	}
	return true, nil
}

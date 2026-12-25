package main

import (
	"embed"
	"log"
	"os"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// 前端产物（frontend/dist）嵌进二进制；开发态由 wails dev 改为加载 vite dev server
//
//go:embed all:frontend/dist
var assets embed.FS

var appRef *application.App

// emit 是主进程往渲染进程推事件的统一出口：事件名沿用通道名，前端 ctx.on 同名订阅
var emitSink func(channel string, v any) // 测试里接住事件，界面上走 appRef

func emit(channel string, v any) {
	if emitSink != nil {
		emitSink(channel, v)
		return
	}
	if appRef != nil {
		appRef.Event.Emit(channel, v)
	}
}

func main() {
	// 先搬旧数据再起界面：首次读取设置发生在任何一次调用里，必须排在迁移之后
	migrateLegacyData()

	// 无界面自检：TB_SELFCHECK=1 时只跑通道契约检查后退出
	if os.Getenv("TB_SELFCHECK") != "" {
		os.Exit(runSelfcheck())
	}

	appRef = application.New(application.Options{
		Name:        "工具箱",
		Description: "抖音在线解析 + 项目打包发布",
		Services: []application.Service{
			application.NewService(&Bridge{}),
			application.NewService(&LauncherService{}),
		},
		// 关窗口时把正在跑的打包/发版进程一并收掉，免得它在后台跑完才结束
		OnShutdown: func() {
			stopTransfer()
			stopAndroidShare()
			if hasActiveRun() {
				stopRun()
			}
		},
		Assets: application.AssetOptions{
			Handler: newProxyHandler(application.AssetFileServerFS(assets)),
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "dev.css.toolbox.desktop",
			// 再次启动时把已有窗口拉到前台，不开第二个实例
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				// 休息窗口在前台时 Current 会指到它，拉起主窗口要按名字找
				if mainWindow != nil {
					mainWindow.Restore()
					mainWindow.Focus()
				}
			},
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	// 窗口几何记忆：上次的位置/尺寸优先，读不到再回默认 1200×780
	winW, winH, winX, winY := 1200, 780, 0, 0
	hasPos := false
	if saved := loadWindowState(); saved != nil {
		winW, winH, winX, winY, hasPos = saved.Width, saved.Height, saved.X, saved.Y, true
	}
	winOpts := application.WebviewWindowOptions{
		Title:            "工具箱",
		Width:            winW,
		Height:           winH,
		EnableFileDrop:   true,
		MinWidth:         640,
		MinHeight:        560,
		BackgroundColour: application.NewRGB(0xee, 0xf1, 0xf6),
		Mac: application.MacWindow{
			// 红绿灯内嵌在左上角，拖拽区由前端 .drag / .no-drag 声明
			TitleBar: application.MacTitleBarHiddenInset,
		},
		URL: "/",
	}
	if hasPos {
		winOpts.X, winOpts.Y = winX, winY
	}
	mainWindow = appRef.Window.NewWithOptions(winOpts)
	mainWindow.OnWindowEvent(events.Common.WindowFilesDropped, func(event *application.WindowEvent) {
		target := event.Context().DropTargetDetails()
		if target != nil && target.ElementID == "imagegen-drop" {
			for i, path := range event.Context().DroppedFiles() {
				if i >= 4 {
					break
				}
				emit("imagegen:drop", droppedReference(path))
			}
		}
	})
	// 移动/缩放后落盘：Position/Size 读当前值，事件本身已去抖
	persistWin := func() {
		x, y := mainWindow.Position()
		w, h := mainWindow.Size()
		saveWindowState(windowState{X: x, Y: y, Width: w, Height: h})
	}
	mainWindow.OnWindowEvent(events.Common.WindowDidMove, func(*application.WindowEvent) { persistWin() })
	mainWindow.OnWindowEvent(events.Common.WindowDidResize, func(*application.WindowEvent) { persistWin() })

	// 护眼提醒的计时循环：读设置 → 应用 → 起循环，休息窗口到点再开
	startEyeCare()

	if err := appRef.Run(); err != nil {
		log.Fatal(err)
	}
}

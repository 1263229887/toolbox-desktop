package main

import (
	"bytes"
	"regexp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

// 整个应用同一时刻只跑一个任务：两个项目共用同一台服务器，并行发版只会互相踩
var runner struct {
	sync.Mutex
	cancel context.CancelFunc
	active *activeRun
}

type activeRun struct {
	id      string
	project string
	title   string
	started time.Time
	cmd     *exec.Cmd
}

var runSeq int

type runStep struct {
	title string
	run   func(ctx context.Context) error
}

// hasActiveRun 供关闭应用时判断要不要收尾
func hasActiveRun() bool {
	runner.Lock()
	defer runner.Unlock()
	return runner.active != nil
}

// startRun 在后台按顺序执行步骤；每一步的输出逐行推给界面，任一步失败即停。
// 返回的 error 只表示「没能启动」（已有任务在跑、目录不存在），执行结果走事件。
func startRun(projectID, title string, steps []runStep) error {
	runner.Lock()
	defer runner.Unlock()
	if runner.active != nil {
		return errors.New("已有任务在运行，请先停止或等它结束")
	}
	ctx, cancel := context.WithCancel(context.Background())
	runSeq++
	run := &activeRun{id: fmt.Sprintf("run-%d-%d", time.Now().UnixMilli(), runSeq), project: projectID, title: title, started: time.Now()}
	runner.cancel = cancel
	runner.active = run

	go func() {
		status := "done"
		var finalErr error
		defer func() {
			runner.Lock()
			runner.active = nil
			runner.cancel = nil
			runner.Unlock()
			if finalErr != nil {
				status = "failed"
				if errors.Is(finalErr, errStopped) {
					status = "stopped"
				}
			}
			emit("run:status", map[string]any{"id": run.id, "state": status, "title": title, "project": projectID, "error": errText(finalErr), "seconds": int(time.Since(run.started).Seconds())})
		}()
		for _, step := range steps {
			if ctx.Err() != nil {
				finalErr = errStopped
				return
			}
			emit("run:line", map[string]any{"id": run.id, "text": fmt.Sprintf("── %s ──", step.title)})
			if err := step.run(ctx); err != nil {
				finalErr = err
				emit("run:line", map[string]any{"id": run.id, "text": "✗ " + errText(err)})
				return
			}
		}
	}()
	emit("run:status", map[string]any{"id": run.id, "state": "running", "title": title, "project": projectID})
	return nil
}

var errStopped = errors.New("已停止")

// stopRun 取消当前任务并连同子进程一起结束（pnpm → vite / expect → ssh 都在同一个进程组里）
func stopRun() {
	runner.Lock()
	cmd := (*exec.Cmd)(nil)
	if runner.active != nil {
		cmd = runner.active.cmd
		if runner.cancel != nil {
			runner.cancel()
		}
	}
	runner.Unlock()
	if cmd != nil {
		killTree(cmd)
	}
}

// lineCollector 把逐块输出按行切开，\r 结尾的进度行也当作一行（vite 会用它刷新进度）
type lineCollector struct {
	mu   sync.Mutex
	buf  []byte
	emit func(line string)
}

func (w *lineCollector) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, p...)
	for {
		idx := bytes.IndexAny(w.buf, "\r\n")
		if idx < 0 {
			break
		}
		line := strings.TrimRight(string(w.buf[:idx]), " \t")
		w.buf = w.buf[idx+1:]
		if line != "" {
			w.emit(line)
		}
	}
	return len(p), nil
}

func (w *lineCollector) flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if line := strings.TrimRight(string(w.buf), " \t"); line != "" {
		w.emit(line)
	}
	w.buf = nil
}

// runScript 在项目目录里执行项目自带的脚本。脚本只许执行、不许改：
// 发测试需要的服务器操作全部封装在项目里，工具只负责调起来并把输出带回来。
func runScript(ctx context.Context, run *activeRun, dir, script, desc string, extraEnv []string) error {
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return fmt.Errorf("项目目录不存在：%s", dir)
	}
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/c", "pnpm", script)
	} else {
		// 登录 shell 才拿得到用户 PATH 里的 pnpm
		cmd = exec.Command("bash", "-lc", "pnpm "+script)
	}
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), extraEnv...)
	return runExec(ctx, run, cmd, desc)
}

// runExec 启动命令并逐行转发输出，直到结束或被取消
func runExec(ctx context.Context, run *activeRun, cmd *exec.Cmd, desc string) error {
	setNewProcessGroup(cmd)
	lines := &lineCollector{emit: func(line string) { emit("run:line", map[string]any{"id": run.id, "text": stripControl(line)}) }}
	cmd.Stdout = lines
	cmd.Stderr = lines

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%s 启动失败：%v", desc, err)
	}
	runner.Lock()
	if runner.active == run {
		runner.active.cmd = cmd
	}
	runner.Unlock()

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		// 进程退出时把没等到换行的最后半行补出去
		lines.flush()
		if err != nil {
			code := -1
			if exitErr, ok := err.(*exec.ExitError); ok {
				code = exitErr.ExitCode()
			}
			return fmt.Errorf("%s 失败（退出码 %d）", desc, code)
		}
		return nil
	case <-ctx.Done():
		killTree(cmd)
		<-done
		return errStopped
	}
}

// vite 等工具即使输出到管道也会带终端控制序列：擦除行（ESC[2K）、光标移动、
// 按键判断的回询（ESC[6n）。界面按纯文本显示，这些原样带过去会显示成「☒[2K」这类乱码。
var (
	csiRe  = regexp.MustCompile("\x1b\\[[0-?]*[ -/]*[@-~]") // CSI 序列：颜色、光标、擦除
	oscRe  = regexp.MustCompile("\x1b\\][^]*(?:|\x1b\\\\)?") // OSC：窗口标题等
	escRe  = regexp.MustCompile("\x1b[@-Z\\\\-_]") // 其余两字节 ESC 序列
	ctlRe  = regexp.MustCompile("[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]") // 残留控制字符（保留制表、换行由分帧处理）
)

func stripControl(line string) string {
	s := csiRe.ReplaceAllString(line, "")
	s = oscRe.ReplaceAllString(s, "")
	s = escRe.ReplaceAllString(s, "")
	return ctlRe.ReplaceAllString(s, "")
}

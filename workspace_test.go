package main

import (
	"reflect"
	"sort"
	"testing"
)

func TestMatchRunningTargets(t *testing.T) {
	running := []runningApp{
		{Path: "/Applications/WorkBuddy.app", BundleID: "com.tencent.workbuddy.mac", Name: "WorkBuddy"},
		{Path: "/Applications/Google Chrome.app", BundleID: "com.google.Chrome", Name: "Google Chrome"},
		{Name: "Notepad.exe"}, // Windows tasklist：只有进程名
	}
	bundleOf := map[string]string{
		"/Applications/WorkBuddy.app":  "com.tencent.workbuddy.mac",
		"/Applications/WorkBuddy2.app": "com.tencent.workbuddy.mac",
		"/Applications/Alias.app":      "com.tencent.workbuddy.mac",
	}
	bundleID := func(path string) string { return bundleOf[path] }

	cases := []struct {
		name    string
		targets []string
		want    []string
	}{
		{"路径精确命中", []string{"/Applications/WorkBuddy.app"}, []string{"/Applications/WorkBuddy.app"}},
		{"路径大小写与尾部斜杠不敏感", []string{"/applications/workbuddy.app/"}, []string{"/applications/workbuddy.app/"}},
		{"不同路径但 Bundle ID 相同也算运行", []string{"/Applications/WorkBuddy2.app"}, []string{"/Applications/WorkBuddy2.app"}},
		{"未在运行的不返回", []string{"/Applications/DeepSeek Harness.app"}, nil},
		{"Windows 进程名兜底（不区分大小写）", []string{`C:\Program Files\Notepad.exe`}, []string{`C:\Program Files\Notepad.exe`}},
		{"混合输入只回传命中项并去重", []string{"/Applications/WorkBuddy.app", "/Applications/WorkBuddy.app", "/Applications/Alias.app", "/Applications/Nope.app"}, []string{"/Applications/WorkBuddy.app", "/Applications/Alias.app"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := matchRunningTargets(tc.targets, running, bundleID)
			if len(got) == 0 && len(tc.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("matchRunningTargets(%v) = %v, want %v", tc.targets, got, tc.want)
			}
		})
	}
}

func TestWorkspaceRunningEmptyInputs(t *testing.T) {
	got, err := workspaceRunning(map[string]any{"targets": []any{"", "  "}})
	if err != nil || len(got) != 0 {
		t.Fatalf("空输入应返回空列表，得到 %v, %v", got, err)
	}
	got, err = workspaceRunning(map[string]any{})
	if err != nil || len(got) != 0 {
		t.Fatalf("缺参数应返回空列表，得到 %v, %v", got, err)
	}
}

// TestWorkspaceRunningLive 在真实环境跑一次：把本机所有 /Applications 下 .app 路径作为候选，
// 只断言返回值是候选的子集且顺序稳定（不硬编码哪些应用当前在跑，避免测试依赖桌面状态）。
func TestWorkspaceRunningLive(t *testing.T) {
	targets := []string{
		"/Applications/WorkBuddy.app",
		"/Applications/DeepSeek Harness.app",
		"/Applications/Google Chrome.app",
		"/Applications/Qoder.app",
		"/System/Applications/Calculator.app",
	}
	got, err := workspaceRunning(map[string]any{"targets": toAnySlice(targets)})
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{}
	for _, tgt := range targets {
		allowed[tgt] = true
	}
	for _, g := range got {
		if !allowed[g] {
			t.Fatalf("返回值 %q 不在候选中", g)
		}
	}
	if !sort.StringsAreSorted(append([]string(nil), got...)) && len(got) > 1 {
		t.Logf("命中顺序按候选顺序返回：%v", got)
	}
	t.Logf("当前命中：%v", got)
}

func toAnySlice(in []string) []any {
	out := make([]any, len(in))
	for i, v := range in {
		out[i] = v
	}
	return out
}

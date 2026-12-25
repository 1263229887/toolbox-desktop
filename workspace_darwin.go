package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework AppKit
#import <AppKit/AppKit.h>

static char *appInfoJSON(const char *path) {
 @autoreleasepool {
  NSString *p = [NSString stringWithUTF8String:path];
  NSString *name = [[NSFileManager defaultManager] displayNameAtPath:p];
  NSImage *image = [[NSWorkspace sharedWorkspace] iconForFile:p];
  NSRect rect = NSMakeRect(0,0,64,64);
  CGImageRef cg = [image CGImageForProposedRect:&rect context:nil hints:nil];
  NSString *icon = @"";
  if (cg) {
   NSBitmapImageRep *rep = [[NSBitmapImageRep alloc] initWithCGImage:cg];
   NSData *png = [rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
   [rep release];
   icon = [png base64EncodedStringWithOptions:0] ?: @"";
  }
  NSData *data = [NSJSONSerialization dataWithJSONObject:@{@"name":name,@"path":p,@"icon":icon} options:0 error:nil];
  return strdup([[[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding] autorelease].UTF8String);
 }
}

static int quitWorkspaceApp(const char *path) {
 @autoreleasepool {
  NSString *target = [NSString stringWithUTF8String:path];
  int result = 0;
  for(NSRunningApplication *app in NSWorkspace.sharedWorkspace.runningApplications) {
   if (![app.bundleURL.path isEqualToString:target]) continue;
   if (app.processIdentifier == NSProcessInfo.processInfo.processIdentifier || ![app terminate]) return -1;
   result = 1;
  }
  return result;
 }
}

// 正在运行的应用快照：带 bundle 路径、Bundle ID 与本地化名称。
// 不能只按路径比：同一应用可能从别名/另一份副本启动，路径不同但 Bundle ID 相同；
// 也要带名称，Windows 的 tasklist 只有进程名，前端统一用一份匹配逻辑。
static char *runningAppsJSON(void) {
 @autoreleasepool {
  NSMutableArray *list = [NSMutableArray array];
  for (NSRunningApplication *app in NSWorkspace.sharedWorkspace.runningApplications) {
   NSString *path = app.bundleURL.path ?: @"";
   NSString *bid = app.bundleIdentifier ?: @"";
   NSString *name = app.localizedName ?: @"";
   if (path.length == 0 && bid.length == 0 && name.length == 0) continue;
   [list addObject:@{@"path": path, @"bundleId": bid, @"name": name}];
  }
  NSData *data = [NSJSONSerialization dataWithJSONObject:list options:0 error:nil];
  return strdup([[[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding] autorelease].UTF8String);
 }
}

static char *bundleIDForPath(const char *path) {
 @autoreleasepool {
  NSString *p = [NSString stringWithUTF8String:path];
  NSBundle *bundle = [NSBundle bundleWithPath:p];
  NSString *bid = bundle.bundleIdentifier ?: @"";
  return strdup(bid.UTF8String);
 }
}

*/
import "C"

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"
)

func workspaceApps() ([]json.RawMessage, error) {
	var result []json.RawMessage
	for _, root := range []string{"/Applications", "/System/Applications", filepath.Join(homeDir(), "Applications")} {
		for _, dir := range []string{root, filepath.Join(root, "Utilities")} {
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, entry := range entries {
				if !strings.HasSuffix(entry.Name(), ".app") || strings.HasPrefix(entry.Name(), ".") {
					continue
				}
				path := C.CString(filepath.Join(dir, entry.Name()))
				data := C.appInfoJSON(path)
				result = append(result, json.RawMessage(C.GoString(data)))
				C.free(unsafe.Pointer(data))
				C.free(unsafe.Pointer(path))
			}
		}
	}
	return result, nil
}

func workspaceApp(path string, closeApp bool) (string, error) {
	if !filepath.IsAbs(path) || filepath.Ext(path) != ".app" || strings.ContainsRune(path, 0) {
		return "", errors.New("请选择有效的应用")
	}
	if !closeApp {
		return "已打开", exec.Command("/usr/bin/open", "-a", path).Run()
	}
	p := C.CString(filepath.Clean(path))
	defer C.free(unsafe.Pointer(p))
	switch C.quitWorkspaceApp(p) {
	case -1:
		return "", errors.New("应用拒绝退出，请检查是否有未保存的文档")
	case 0:
		return "未运行", nil
	}
	return "已请求退出", nil
}

// runningApps 读取当前运行的 GUI 应用快照；供 workspace:running 判定哪些启动项正在运行。
func runningApps() []runningApp {
	data := C.runningAppsJSON()
	if data == nil {
		return nil
	}
	defer C.free(unsafe.Pointer(data))
	var apps []runningApp
	if err := json.Unmarshal([]byte(C.GoString(data)), &apps); err != nil {
		return nil
	}
	return apps
}

// appBundleID 读取 .app 的 CFBundleIdentifier（同一应用换路径也能对上），读不到返回空串。
func appBundleID(path string) string {
	if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
		return ""
	}
	p := C.CString(path)
	defer C.free(unsafe.Pointer(p))
	data := C.bundleIDForPath(p)
	if data == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(data))
	return C.GoString(data)
}

// 只记录本进程创建的标签。Chrome 重启后 ID 可能复用，不能按网址误关用户原有的页面。
var chromeTabs = struct {
	sync.Mutex
	pid string
	ids map[string][]string
}{}

const createTab = `on run argv
 tell application id "com.google.Chrome"
  if (count of windows) is 0 then make new window
  set t to make new tab at end of tabs of front window with properties {URL:item 1 of argv}
  activate
  return id of t as text
 end tell
end run`

const closeTabs = `on run argv
 if application id "com.google.Chrome" is not running then return 0
 set n to 0
 tell application id "com.google.Chrome"
  repeat with w in windows
   set tabIDs to id of tabs of w
   repeat with targetID in argv
    if tabIDs contains (targetID as text) then
     close tab id (targetID as integer) of w
     set n to n + 1
    end if
   end repeat
  end repeat
 end tell
 return n
end run`

func chromeCommand(script string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/osascript", append([]string{"-e", script}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if strings.Contains(string(out), "-1743") {
			return "", errors.New("请在系统设置的隐私与安全性 → 自动化中允许工具箱控制 Chrome")
		}
		return "", errors.New("无法操作 Chrome，请检查安装及自动化权限：" + strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

func chromePID() string {
	out, _ := exec.Command("/usr/bin/pgrep", "-x", "Google Chrome").Output()
	return strings.TrimSpace(string(out))
}

func workspaceBookmark(key, address string, closing bool) (string, error) {
	chromeTabs.Lock()
	defer chromeTabs.Unlock()
	pid := chromePID()
	if pid == "" || pid != chromeTabs.pid {
		chromeTabs.ids = map[string][]string{}
	}
	if closing {
		ids := chromeTabs.ids[key]
		if len(ids) == 0 {
			return "没有关联标签页", nil
		}
		count, err := chromeCommand(closeTabs, ids...)
		if err != nil {
			return "", err
		}
		delete(chromeTabs.ids, key)
		if count == "0" {
			return "标签页已关闭", nil
		}
		return "已关闭 " + count + " 个标签页", nil
	}
	id, err := chromeCommand(createTab, address)
	if err != nil {
		return "", err
	}
	chromeTabs.pid = chromePID()
	chromeTabs.ids[key] = append(chromeTabs.ids[key], id)
	return "已打开", nil
}

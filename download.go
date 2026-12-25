package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// 两小时是 downloadFile 的默认整段上限，大文件要给到小时级
const defaultDownloadTimeout = 7200 * time.Second

/**
 * 流式下载，支持断点续传。先写 .part 再改名，中断不会留下半截文件占用目标名。
 * GitHub Release 资产在国内实测只有一两百 KB/s 且常在几十 MB 处断掉，
 * 没有续传的大文件下载基本注定失败，所以这里默认带 Range 续传 + 多次退避重试。
 *
 * stop 非 nil 时只受它取消（沿用 Node 版「给了 signal 就不再设超时」的语义）；
 * 为 nil 时整段请求受 timeout 约束。
 */
func downloadFile(parent context.Context, rawURL, dest string, headers map[string]string, timeout time.Duration, stop <-chan struct{}, retries int, totalHint int64, onProgress func(received, total int64)) (int64, error) {
	if timeout == 0 {
		timeout = defaultDownloadTimeout
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return 0, err
	}
	tmpPath := dest + ".part"
	expected := totalHint

	base := parent
	if base == nil {
		base = context.Background()
	}

	for attempt := 0; attempt <= retries; attempt++ {
		have := int64(0)
		if st, err := os.Stat(tmpPath); err == nil {
			have = st.Size()
		}
		if expected > 0 && have >= expected {
			break
		}

		ctx, cancel := context.WithCancel(base)
		if stop != nil {
			go func() {
				select {
				case <-stop:
					cancel()
				case <-ctx.Done():
				}
			}()
		} else {
			var cancelTimeout context.CancelFunc
			ctx, cancelTimeout = context.WithTimeout(ctx, timeout)
			defer cancelTimeout()
		}

		send := map[string]string{}
		for k, v := range headers {
			send[k] = v
		}
		if have > 0 {
			send["Range"] = fmt.Sprintf("bytes=%d-", have)
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			cancel()
			return 0, err
		}
		for k, v := range send {
			req.Header.Set(k, v)
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			cancel()
			// 取消不当成网络抖动：否则「停止」还要被重试多次才停下来
			if stopped(stop) {
				return 0, errors.New("已取消下载")
			}
			if attempt < retries {
				backoff(attempt, stop)
				continue
			}
			return 0, fmt.Errorf("下载失败：%v（已重试 %d 次）", err, retries)
		}

		if have > 0 && resp.StatusCode == http.StatusOK {
			have = 0 // 源不支持 Range，只能整份重来
		}
		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
			resp.Body.Close()
			cancel()
			return 0, fmt.Errorf("下载失败 HTTP %d", resp.StatusCode)
		}
		total, _ := strconv.ParseInt(resp.Header.Get("content-length"), 10, 64)
		if resp.StatusCode == http.StatusPartialContent {
			total += have
		}

		flags := os.O_WRONLY | os.O_CREATE
		if resp.StatusCode == http.StatusPartialContent {
			flags |= os.O_APPEND
		} else {
			flags |= os.O_TRUNC
		}
		file, err := os.OpenFile(tmpPath, flags, 0o644)
		if err != nil {
			resp.Body.Close()
			cancel()
			return 0, err
		}
		received := have
		readErr := func() error {
			buf := make([]byte, 32*1024)
			for {
				n, rerr := resp.Body.Read(buf)
				if n > 0 {
					if _, werr := file.Write(buf[:n]); werr != nil {
						return werr
					}
					received += int64(n)
					if onProgress != nil {
						onProgress(received, total)
					}
				}
				if rerr == io.EOF {
					return nil
				}
				if rerr != nil {
					return rerr
				}
			}
		}()
		resp.Body.Close()
		file.Close()
		cancel()

		if readErr != nil {
			if stopped(stop) {
				return 0, errors.New("已取消下载")
			}
			if attempt < retries {
				backoff(attempt, stop)
				continue
			}
			return 0, fmt.Errorf("下载中断：%v（已收 %d 字节，可续传重试）", readErr, received)
		}
		if total > 0 && received < total {
			if attempt < retries {
				backoff(attempt, stop)
				continue
			}
			return 0, fmt.Errorf("下载不完整（%d/%d 字节），请重试续传", received, total)
		}
		if err := os.Rename(tmpPath, dest); err != nil {
			return 0, err
		}
		return received, nil
	}
	return 0, errors.New("下载失败：重试次数用尽")
}

func stopped(stop <-chan struct{}) bool {
	select {
	case <-stop:
		return true
	default:
		return false
	}
}

// 连接层失败不退避会瞬间打满重试
func backoff(attempt int, stop <-chan struct{}) {
	select {
	case <-time.After(time.Duration(1500*(attempt+1)) * time.Millisecond):
	case <-stop:
	}
}

func stamp() string {
	return strconv.FormatInt(time.Now().UnixMilli(), 36)
}

var unsafeNameChars = regexp.MustCompile(`[\\/:*?"<>|\x00-\x1f]`)

func safeName(name, fallback string) string {
	cleaned := strings.TrimSpace(unsafeNameChars.ReplaceAllString(name, "_"))
	cleaned = cutRunes(cleaned, 80)
	if cleaned == "" {
		return fallback
	}
	return cleaned
}

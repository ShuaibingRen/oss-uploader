package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const updateBinaryLimit int64 = 32 << 20
const updateAttempts = 3

func waitUpdateRetry(ctx context.Context, attempt int, show Status) error {
	if show != nil {
		show("更新下载重试", fmt.Sprintf("网络中断，正在进行第 %d/%d 次下载尝试", attempt+1, updateAttempts))
	}
	timer := time.NewTimer(time.Duration(attempt) * 500 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
func updateNetworkError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var timeout interface{ Timeout() bool }
	if errors.As(err, &timeout) && timeout.Timeout() {
		return fmt.Errorf("更新下载超时，请检查到更新源的网络连接后重试: %w", err)
	}
	return fmt.Errorf("更新传输中断，请检查网络后重试: %w", err)
}
func updateHTTPError(code int) error {
	return fmt.Errorf("更新源返回 HTTP %d，请稍后重试或手动下载完整软件包", code)
}
func retryUpdateStatus(code int) bool { return code == 429 || code >= 500 }

// Resume a partial response only when the server confirms its exact range.
// The signed manifest's SHA-256 is verified before any file is activated.
func downloadUpdate(ctx context.Context, client *http.Client, target, path string, show Status) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer file.Close()
	validator := ""
	var last error
	for attempt := 0; attempt < updateAttempts; attempt++ {
		if attempt > 0 {
			if err := waitUpdateRetry(ctx, attempt, show); err != nil {
				return err
			}
		}
		size, err := file.Seek(0, io.SeekEnd)
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, "GET", target, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Accept-Encoding", "identity")
		if size > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", size))
			if validator != "" {
				req.Header.Set("If-Range", validator)
			}
		}
		response, err := client.Do(req)
		if err != nil {
			last = updateNetworkError(ctx, err)
			continue
		}
		total := response.ContentLength
		if response.StatusCode == http.StatusPartialContent {
			var start, end int64
			n, e := fmt.Sscanf(response.Header.Get("Content-Range"), "bytes %d-%d/%d", &start, &end, &total)
			if e != nil || n != 3 || start != size || end < start || end >= total || total > updateBinaryLimit || total <= 0 {
				response.Body.Close()
				return errors.New("更新源返回无效的断点范围，保留原版本")
			}
		} else if response.StatusCode == http.StatusOK {
			if err = file.Truncate(0); err != nil {
				response.Body.Close()
				return err
			}
			if _, err = file.Seek(0, io.SeekStart); err != nil {
				response.Body.Close()
				return err
			}
			size = 0
		} else {
			response.Body.Close()
			last = updateHTTPError(response.StatusCode)
			if response.StatusCode == http.StatusRequestedRangeNotSatisfiable {
				if err = file.Truncate(0); err != nil {
					return err
				}
				continue
			}
			if !retryUpdateStatus(response.StatusCode) {
				return last
			}
			continue
		}
		if total > updateBinaryLimit || response.ContentLength > updateBinaryLimit-size {
			response.Body.Close()
			return errors.New("更新程序超过 32 MiB 安全上限，请手动下载完整软件包")
		}
		validator = response.Header.Get("ETag")
		if validator == "" {
			validator = response.Header.Get("Last-Modified")
		}
		progress := &updateProgress{file: file, show: show, done: size, total: total}
		if show != nil {
			progress.report()
		}
		count, readErr := io.Copy(progress, io.LimitReader(response.Body, updateBinaryLimit-size+1))
		response.Body.Close()
		if size+count > updateBinaryLimit {
			return errors.New("更新程序超过 32 MiB 安全上限，请手动下载完整软件包")
		}
		if readErr == nil && total > 0 && size+count != total {
			readErr = io.ErrUnexpectedEOF
		}
		if readErr != nil {
			var disk *os.PathError
			if errors.As(readErr, &disk) {
				return fmt.Errorf("无法写入更新文件，请检查软件目录权限和磁盘空间: %w", readErr)
			}
			last = updateNetworkError(ctx, readErr)
			continue
		}
		if err = file.Sync(); err != nil {
			return err
		}
		if show != nil {
			progress.report()
		}
		return nil
	}
	return fmt.Errorf("更新下载尝试 %d 次后未完成。%w", updateAttempts, last)
}

type updateProgress struct {
	file        *os.File
	show        Status
	done, total int64
	last        time.Time
}

func (p *updateProgress) Write(data []byte) (int, error) {
	n, err := p.file.Write(data)
	p.done += int64(n)
	if time.Since(p.last) > 500*time.Millisecond {
		p.report()
	}
	return n, err
}
func (p *updateProgress) report() {
	p.last = time.Now()
	if p.show == nil {
		return
	}
	detail := fmt.Sprintf("已下载 %.2f MiB", float64(p.done)/(1<<20))
	if p.total > 0 {
		detail += fmt.Sprintf(" / %.2f MiB（%.0f%%）", float64(p.total)/(1<<20), 100*float64(p.done)/float64(p.total))
	}
	p.show("正在下载更新", strings.TrimSpace(detail))
}

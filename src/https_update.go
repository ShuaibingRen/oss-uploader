package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func updateURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !strings.HasSuffix(u.Path, "/") {
		return nil, errors.New("更新地址应为以 / 结尾的 HTTPS 目录，不能包含密码或临时签名")
	}
	return u, nil
}
func installHTTPS(ctx context.Context, raw, dir, key string) (string, error) {
	return installHTTPSProgress(ctx, raw, dir, key, nil)
}
func installHTTPSProgress(ctx context.Context, raw, dir, key string, show Status) (string, error) {
	return installHTTPSUsing(ctx, raw, dir, key, &http.Client{Timeout: 10 * time.Minute}, show)
}
func installHTTPSClient(ctx context.Context, raw, dir, key string, input *http.Client) (string, error) {
	return installHTTPSUsing(ctx, raw, dir, key, input, nil)
}
func installHTTPSUsing(ctx context.Context, raw, dir, key string, input *http.Client, show Status) (string, error) {
	base, err := updateURL(raw)
	if err != nil {
		return "", err
	}
	client := *input
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || req.URL.Host != base.Host || len(via) >= 5 {
			return errors.New("更新地址跳转不被允许")
		}
		return nil
	}
	var doc []byte
	for attempt := 0; attempt < updateAttempts; attempt++ {
		if attempt > 0 {
			if err = waitUpdateRetry(ctx, attempt, show); err != nil {
				return "", err
			}
		}
		fetchCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		req, e := http.NewRequestWithContext(fetchCtx, "GET", base.ResolveReference(&url.URL{Path: "latest.json"}).String(), nil)
		if e != nil {
			cancel()
			return "", e
		}
		req.Header.Set("Cache-Control", "no-cache")
		response, e := client.Do(req)
		if e != nil {
			err = updateNetworkError(ctx, e)
			cancel()
			continue
		}
		if response.StatusCode != 200 {
			err = updateHTTPError(response.StatusCode)
			response.Body.Close()
			cancel()
			if !retryUpdateStatus(response.StatusCode) {
				return "", err
			}
			continue
		}
		doc, e = io.ReadAll(io.LimitReader(response.Body, 16385))
		response.Body.Close()
		cancel()
		if e != nil {
			err = updateNetworkError(ctx, e)
			continue
		}
		if len(doc) > 16384 {
			return "", errors.New("更新清单超过 16 KiB 安全上限")
		}
		err = nil
		break
	}
	if err != nil {
		return "", fmt.Errorf("读取更新清单失败: %w", err)
	}
	r, err := parseRelease(doc, key)
	if err != nil {
		return "", err
	}
	if !r.newer() {
		return "当前已是最新版本 " + appVersion, nil
	}
	// Keep the temporary file on the destination volume for atomic rename.
	temporary, err := os.CreateTemp(dir, "OssUploader-update-*.download")
	if err != nil {
		return "", fmt.Errorf("无法在软件目录创建更新文件，请检查写入权限: %w", err)
	}
	path := temporary.Name()
	temporary.Close()
	defer os.Remove(path)
	if err = downloadUpdate(ctx, &client, base.ResolveReference(&url.URL{Path: r.name()}).String(), path, show); err != nil {
		return "", err
	}
	if show != nil {
		show("校验更新签名与 SHA-256", r.Version)
	}
	if _, err = verifiedBinary(path, r.SHA256); err != nil {
		return "", err
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	if err = os.Rename(path, filepath.Join(dir, r.name())); err != nil {
		return "", err
	}
	if err = save(activePath(dir), doc); err != nil {
		return "", err
	}
	return "已安装 " + r.Version + "，重新打开原启动程序后生效。", nil
}

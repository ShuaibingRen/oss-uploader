package main

import (
	"context"
	"errors"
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
	return installHTTPSClient(ctx, raw, dir, key, &http.Client{Timeout: 90 * time.Second})
}
func installHTTPSClient(ctx context.Context, raw, dir, key string, input *http.Client) (string, error) {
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
	fetch := func(name string, limit int64) ([]byte, error) {
		target := base.ResolveReference(&url.URL{Path: name})
		req, err := http.NewRequestWithContext(ctx, "GET", target.String(), nil)
		if err != nil {
			return nil, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, errors.New("无法连接 HTTPS 更新源")
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return nil, errors.New("更新文件未发布或无法访问")
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		if err != nil || int64(len(data)) > limit {
			return nil, errors.New("更新文件下载失败或过大")
		}
		return data, nil
	}
	doc, err := fetch("latest.json", 16384)
	if err != nil {
		return "", err
	}
	r, err := parseRelease(doc, key)
	if err != nil {
		return "", err
	}
	if !r.newer() {
		return "当前已是最新版本 " + appVersion, nil
	}
	data, err := fetch(r.name(), 32<<20)
	if err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp("", "HuabioHTTPS-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	path := filepath.Join(tmp, r.name())
	if err = save(path, data); err != nil {
		return "", err
	}
	if _, err = verifiedBinary(path, r.SHA256); err != nil {
		return "", err
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	if err = save(filepath.Join(dir, r.name()), data); err != nil {
		return "", err
	}
	if err = save(activePath(dir), doc); err != nil {
		return "", err
	}
	return "已安装 " + r.Version + "，重新打开 HuabioUploader.exe 后生效。", nil
}

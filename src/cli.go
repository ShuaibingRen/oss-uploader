package main

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

type Runner interface {
	Run(context.Context, ...string) ([]byte, error)
}
type CLI struct {
	Path      string
	Flags     []string
	Show      Status
	Configure func(*exec.Cmd)
}

var progressPattern = regexp.MustCompile(`[0-9.]+%[^\r\n\x1b]{0,100}`)
var codePattern = regexp.MustCompile(`(?i)AccessDenied|InvalidAccessKeyId|SignatureDoesNotMatch|SecurityTokenExpired|RequestTimeTooSkewed|NoSuchBucket|NoSuchUpload|InvalidPart|timeout|connection reset|connection refused|no such host|region must be set|profile[^\r\n]{0,40}not found`)

type progressWriter struct {
	last time.Time
	show Status
}

func (p *progressWriter) Write(buf []byte) (int, error) {
	if p.show != nil && time.Since(p.last) > 500*time.Millisecond {
		if hit := progressPattern.Find(buf); hit != nil {
			p.last = time.Now()
			p.show("ossutil 正在传输", string(hit))
		}
	}
	return len(buf), nil
}
func (c CLI) Run(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, c.Path, append(args, c.Flags...)...)
	if c.Configure != nil {
		c.Configure(cmd)
	}
	var out, diag bytes.Buffer
	if args[0] == "cp" {
		cmd.Stdout = &progressWriter{show: c.Show}
	} else {
		cmd.Stdout = &out
	}
	cmd.Stderr = &diag
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		// Do not copy raw CLI diagnostics (which can contain signed URLs) into the UI.
		code := codePattern.FindString(diag.String())
		if code == "" {
			code = codePattern.FindString(out.String())
		}
		return nil, fmt.Errorf("ossutil %s %s (%w)", args[0], code, err)
	}
	return out.Bytes(), nil
}

type listing struct {
	XMLName                                          xml.Name `xml:"ListBucketResult"`
	Name, Prefix, IsTruncated, NextContinuationToken string
	KeyCount                                         *int
	Contents                                         []struct {
		Key  string
		Size *int64
	}
}

func (b *Batch) list(ctx context.Context) (Inventory, error) {
	inv := make(Inventory)
	seen := map[string]bool{}
	token := ""
	for {
		args := []string{"api", "list-objects-v2", "--bucket", b.bucketName(), "--prefix", b.prefix(), "--max-keys", "1000", "--output-format", "xml"}
		if token != "" {
			args = append(args, "--continuation-token", token)
		}
		data, err := b.CLI.Run(ctx, args...)
		if err != nil {
			return nil, err
		}
		var page listing
		if err = xml.Unmarshal(data, &page); err != nil {
			return nil, fmt.Errorf("无法解析 OSS 列表 %w", err)
		}
		if page.Name != b.bucketName() || page.Prefix != b.prefix() || page.KeyCount == nil || *page.KeyCount != len(page.Contents) {
			return nil, errors.New("OSS 列表范围或数量不一致")
		}
		for _, item := range page.Contents {
			k, ok := strings.CutPrefix(item.Key, b.prefix())
			if !ok || k == "" || item.Size == nil || *item.Size < 0 {
				return nil, errors.New("OSS 对象信息异常")
			}
			if strings.HasSuffix(k, "/") && *item.Size == 0 {
				continue
			}
			if _, ok := inv[k]; ok {
				return nil, errors.New("OSS 分页有重复对象")
			}
			inv[k] = Object{Size: *item.Size}
		}
		if page.IsTruncated == "false" {
			return inv, nil
		}
		token = page.NextContinuationToken
		if page.IsTruncated != "true" || token == "" || seen[token] {
			return nil, errors.New("OSS 分页不完整")
		}
		seen[token] = true
	}
}

// A task-specific control key can be verified using ListObjects alone.
func (b *Batch) inspect(ctx context.Context, want Inventory) (Inventory, error) {
	got, err := b.list(ctx)
	if err != nil || len(got) == 0 || b.Adopt {
		return got, err
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			return nil, fmt.Errorf("云端存在清单外对象，已停止写入 %s", k)
		}
	}
	if got[b.manifestKey()] != want[b.manifestKey()] {
		return nil, errors.New("云端批次缺少匹配的清单，已停止写入")
	}
	return got, nil
}

package main

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

type Runner interface {
	Run(context.Context, ...string) ([]byte, error)
}
type CLI struct {
	Path             string
	Flags            []string
	Show             Status
	Configure        func(*exec.Cmd)
	LogDir, LogLevel string
}

var progressPattern = regexp.MustCompile(`[0-9.]+%[^\r\n\x1b]{0,100}`)
var codePattern = regexp.MustCompile(`(?i)AccessDenied|FileAlreadyExists|InvalidAccessKeyId|SignatureDoesNotMatch|SecurityTokenExpired|RequestTimeTooSkewed|NoSuchBucket|NoSuchUpload|InvalidPart|timeout|connection reset|connection refused|no such host|region must be set|profile[^\r\n]{0,40}not found`)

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
	if len(args) == 0 {
		return nil, fmt.Errorf("缺少 ossutil 操作")
	}
	trace, arguments, err := c.trace(args)
	if err != nil {
		return nil, traceError(err)
	}
	cmd := exec.CommandContext(ctx, c.Path, append(arguments, c.Flags...)...)
	if c.Configure != nil {
		c.Configure(cmd)
	}
	var out bytes.Buffer
	var recent, diag recentOutput
	var stdout io.Writer = &out
	if args[0] == "cp" {
		stdout = io.MultiWriter(&progressWriter{show: c.Show}, &recent)
	}
	var stdoutFile, stderrFile *os.File
	if trace != nil {
		stdoutFile = trace.stdout
		stderrFile = trace.stderr
	}
	cmd.Stdout = traceWriter(stdoutFile, stdout)
	cmd.Stderr = traceWriter(stderrFile, &diag)
	err = cmd.Run()
	if logErr := trace.finish(err); logErr != nil {
		return nil, traceError(logErr)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		if args[0] == "cp" && (crcMismatch.MatchString(diag.String()) || crcMismatch.MatchString(recent.String())) {
			return nil, fmt.Errorf("%w (%v)", errTransferCRC, err)
		}
		code := codePattern.FindString(diag.String())
		if code == "" {
			code = codePattern.FindString(recent.String())
		}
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
		Key, ETag, LastModified string
		Size                    *int64
	}
}

func (b *Batch) list(ctx context.Context) (Inventory, error) {
	objects, err := b.listObjects(ctx, b.prefix())
	if _, exists := objects[""]; exists {
		return nil, errors.New("OSS 对象信息异常")
	}
	return objects, err
}

func (b *Batch) listObjects(ctx context.Context, prefix string) (Inventory, error) {
	inv := make(Inventory)
	seen := map[string]bool{}
	token := ""
	for {
		page, err := b.listPage(ctx, prefix, token)
		if err != nil {
			return nil, err
		}
		for _, item := range page.Contents {
			k, ok := strings.CutPrefix(item.Key, prefix)
			if !ok || item.Size == nil || *item.Size < 0 {
				return nil, errors.New("OSS 对象信息异常")
			}
			if strings.HasSuffix(item.Key, "/") && k != "" && *item.Size == 0 {
				continue
			}
			if _, ok := inv[k]; ok {
				return nil, errors.New("OSS 分页有重复对象")
			}
			inv[k] = Object{Size: *item.Size, ETag: item.ETag, LastModified: item.LastModified}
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

func (b *Batch) listPage(ctx context.Context, prefix, token string) (listing, error) {
	args := []string{"api", "list-objects-v2", "--bucket", b.bucketName(), "--prefix", prefix, "--max-keys", "1000", "--output-format", "xml"}
	if token != "" {
		args = append(args, "--continuation-token", token)
	}
	data, err := b.CLI.Run(ctx, args...)
	if err != nil {
		return listing{}, err
	}
	var page listing
	if err = xml.Unmarshal(data, &page); err != nil {
		return listing{}, fmt.Errorf("无法解析 OSS 列表 %w", err)
	}
	if page.Name != b.bucketName() || page.Prefix != prefix || page.KeyCount == nil || *page.KeyCount != len(page.Contents) {
		return listing{}, errors.New("OSS 列表范围或数量不一致")
	}
	return page, nil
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
	manifest, exists := got[b.manifestKey()]
	if !exists || manifest.Size != want[b.manifestKey()].Size {
		return nil, errors.New("云端批次缺少匹配的清单，已停止写入")
	}
	return got, nil
}

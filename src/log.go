package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Only these fields can reach the receiver. Never serialize a Task or raw CLI output.
type entry struct {
	UTC       time.Time `json:"utc"`
	Version   string    `json:"version"`
	Event     string    `json:"event"`
	Round     int       `json:"round,omitempty"`
	Matched   int       `json:"matched,omitempty"`
	Total     int       `json:"total,omitempty"`
	Missing   int       `json:"missing,omitempty"`
	WrongSize int       `json:"wrong_size,omitempty"`

	Code string `json:"code,omitempty"`
}

var stages = map[string]string{
	"旧版引擎": "engine_v1", "新版引擎": "engine_v2",
	"检查 ossutil": "cli_check", "扫描源目录": "scan", "检查 OSS 访问权限": "preflight",
	"核对 OSS 路径和字节数": "verify",
	"提交批次清单":        "manifest", "等待重试": "backoff", "已暂停": "paused",
	"未通过核验": "failed", "传输核验通过": "verified", "执行上传": "transfer",
	"传输进程异常": "transfer_error", "核验差异": "diff",
}
var errorLabels = []string{"AccessDenied", "InvalidAccessKeyId", "SignatureDoesNotMatch", "SecurityTokenExpired", "RequestTimeTooSkewed", "NoSuchBucket", "NoSuchUpload", "InvalidPart", "timeout", "connection reset", "connection refused", "no such host", "region must be set", "exit status", "同名云端目录", "云端存在清单外对象", "云端清单与本机不同", "云端批次缺少匹配的清单", "文件数量已变化", "源文件已变化", "空图像文件", "文件仍在写入", "OSS 分页", "ossutil.exe", "拒绝访问", "Access is denied", "disk full", "no space left", "网络", "目录中没有文件"}

func labelError(detail string) string {
	for _, token := range errorLabels {
		if strings.Contains(strings.ToLower(detail), strings.ToLower(token)) {
			return token
		}
	}
	return "other"
}
func logPath(base, id string) string { return filepath.Join(filepath.Dir(base), "logs", id+".jsonl") }

type journal struct {
	file *os.File
	err  error
}

func openJournal(path string) (*journal, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}
	return &journal{file: f}, nil
}
func (j *journal) record(e entry) {
	if j == nil || j.err != nil {
		return
	}
	e.UTC = time.Now().UTC()
	e.Version = appVersion
	j.err = json.NewEncoder(j.file).Encode(e)
}
func (j *journal) note(phase, detail string) {
	if j == nil {
		return
	}
	event := stages[phase]
	if event == "" {
		return
	}
	e := entry{Event: event}
	if event == "failed" || event == "transfer_error" {
		e.Code = labelError(detail)
	}
	j.record(e)
}

var releasePattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

// Rebuild the snapshot from a closed set of values, even if the local file was edited.
func safeSnapshot(r io.Reader) ([]byte, error) {
	var out bytes.Buffer
	scan := bufio.NewScanner(r)
	for scan.Scan() {
		var e entry
		if err := json.Unmarshal(scan.Bytes(), &e); err != nil {
			return nil, err
		}
		known := false
		for _, name := range stages {
			if name == e.Event {
				known = true
				break
			}
		}
		if !known || !releasePattern.MatchString(e.Version) || len(e.Version) > 24 {
			return nil, errors.New("无法识别的日志记录")
		}
		if e.Code != "" {
			e.Code = labelError(e.Code)
		}
		if err := json.NewEncoder(&out).Encode(e); err != nil {
			return nil, err
		}
		if out.Len() > 4<<20 {
			return nil, errors.New("日志超过 4 MiB，请联系管理员")
		}
	}
	if err := scan.Err(); err != nil {
		return nil, err
	}
	if out.Len() == 0 {
		return nil, errors.New("尚无日志")
	}
	return out.Bytes(), nil
}
func sendLog(ctx context.Context, c Runner, base, id string, targets ...Task) (string, error) {
	if !idPattern.MatchString(id) {
		return "", errors.New("请选择任务")
	}
	path := logPath(base, id)
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	data, err := safeSnapshot(f)
	f.Close()
	if err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp("", "HuabioLog-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	snap := filepath.Join(tmp, "upload.jsonl")
	if err = save(snap, data); err != nil {
		return "", err
	}
	target := Task{}
	if len(targets) > 0 {
		target = targets[0]
	}
	key := fmt.Sprintf("%slog/%s/%s.jsonl", target.rootPrefix(), id, time.Now().UTC().Format("20060102T150405.000000000Z"))
	_, err = c.Run(ctx, "api", "put-object", "--bucket", target.bucketName(), "--key", key, "--body", "file://"+snap, "--forbid-overwrite", "--retry-times", "3")
	if err != nil {
		return "", err
	}
	return "oss://" + target.bucketName() + "/" + key, nil
}

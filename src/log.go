package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// GUI events use these fields. Upload snapshots redact details separately from
// native ossutil logs and never serialize a Task or account configuration.
type entry struct {
	Detail    string    `json:"detail,omitempty"`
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
	"状态提示": "status", "旧版引擎": "engine_v1", "新版引擎": "engine_v2",
	"检查 ossutil": "cli_check", "扫描源目录": "scan", "检查 OSS 访问权限": "preflight",
	"核对 OSS 路径和字节数": "verify",
	"提交批次清单":        "manifest", "等待重试": "backoff", "已暂停": "paused",
	"未通过核验": "failed", "传输核验通过": "verified", "执行上传": "transfer",
	"传输进程异常": "transfer_error", "核验差异": "diff",
}
var errorLabels = []string{"AccessDenied", "FileAlreadyExists", "InvalidAccessKeyId", "SignatureDoesNotMatch", "SecurityTokenExpired", "RequestTimeTooSkewed", "NoSuchBucket", "NoSuchUpload", "InvalidPart", "timeout", "connection reset", "connection refused", "no such host", "region must be set", "exit status", "同名云端目录", "云端存在清单外对象", "云端清单与本机不同", "云端批次缺少匹配的清单", "文件数量已变化", "源文件已变化", "空图像文件", "文件仍在写入", "OSS 分页", "ossutil.exe", "拒绝访问", "Access is denied", "disk full", "no space left", "网络", "目录中没有文件"}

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
	f, err := os.OpenFile(path, os.O_APPEND|os.O_RDWR|os.O_CREATE, 0600)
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
	if j.err == nil {
		j.err = rotateLog(j.file.Name(), logFileLimit)
	}
}
func (j *journal) note(phase, detail string) {
	if j == nil {
		return
	}
	event := stages[phase]
	if event == "" {
		event = "status"
	}
	e := entry{Event: event, Detail: phase + " · " + detail}
	if event == "failed" || event == "transfer_error" {
		e.Code = labelError(detail)
	}
	j.record(e)
}

var releasePattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

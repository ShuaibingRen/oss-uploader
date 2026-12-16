package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type logRedactor struct{ values []string }

var authLine = regexp.MustCompile(`(?i)((?:proxy-)?authorization["']?\s*[:=]\s*)[^\r\n]*`)
var credentialPair = regexp.MustCompile(`(?i)(["']?(?:access[_-]?key[_-]?(?:id|secret)|ossaccesskeyid|sts[_-]?token|security[_-]?token|x-oss-security-token|x-oss-signature|x-oss-credential|credential|signature)["']?\s*[:=]\s*["']?)[^\s"'&<>,;}\]]+`)
var credentialXML = regexp.MustCompile(`(?is)(<(?:AccessKeyId|AccessKeySecret|SecurityToken|Signature)>)[^<]*`)
var accessID = regexp.MustCompile(`\b(?:LTAI[A-Za-z0-9]+|STS\.[A-Za-z0-9]+)\b`)
var credentialFlag = regexp.MustCompile(`(?i)(--(?:access-key-id|access-key-secret|sts-token)(?:=|\s+))[^\s"']+`)

func (r logRedactor) text(s string) string {
	for _, v := range r.values {
		if len(v) < 4 {
			continue
		}
		for _, form := range []string{v, url.QueryEscape(v), url.PathEscape(v)} {
			s = strings.ReplaceAll(s, form, "[REDACTED]")
		}
	}
	s = authLine.ReplaceAllString(s, "${1}[REDACTED]")
	s = credentialPair.ReplaceAllString(s, "${1}[REDACTED]")
	s = credentialXML.ReplaceAllString(s, "${1}[REDACTED]")
	s = credentialFlag.ReplaceAllString(s, "${1}[REDACTED]")
	return accessID.ReplaceAllString(s, "[REDACTED]")
}
func splitLogLines(data []byte, atEOF bool) (int, []byte, error) {
	if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
		n := i + 1
		if data[i] == '\r' && n < len(data) && data[n] == '\n' {
			n++
		}
		return n, data[:i], nil
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}
func redactLines(ctx context.Context, w io.Writer, r io.Reader, redact logRedactor) error {
	scanner := bufio.NewScanner(r)
	scanner.Split(splitLogLines)
	scanner.Buffer(make([]byte, 65536), 16<<20)
	for scanner.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if _, err := io.WriteString(w, redact.text(scanner.Text())+"\n"); err != nil {
			return err
		}
	}
	return scanner.Err()
}
func diagnosticExtension(path string) bool {
	name := filepath.Base(path)
	for _, suffix := range []string{".1", ".2"} {
		if strings.HasSuffix(path, suffix) {
			path = strings.TrimSuffix(path, suffix)
			break
		}
	}
	if strings.HasPrefix(name, "ossutil.log") {
		return true
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".log", ".report", ".txt", ".json", ".csv":
		return true
	}
	return false
}
func writeGUI(ctx context.Context, w io.Writer, reader io.Reader, redact logRedactor) (int, error) {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 65536), 16<<20)
	skipped := 0
	for scanner.Scan() {
		if ctx.Err() != nil {
			return skipped, ctx.Err()
		}
		var e entry
		if json.Unmarshal(scanner.Bytes(), &e) != nil {
			skipped++
			continue
		}
		known := false
		for _, event := range stages {
			if e.Event == event {
				known = true
				break
			}
		}
		if !known || !releasePattern.MatchString(e.Version) {
			skipped++
			continue
		}
		if e.Code != "" {
			e.Code = labelError(e.Code)
		}
		e.Detail = redact.text(e.Detail)
		if err := json.NewEncoder(w).Encode(e); err != nil {
			return skipped, err
		}
	}
	return skipped, scanner.Err()
}

// Only these three locations are packaged. Source data, checkpoints and configs
// are never traversed. Existing credentials are also removed before zipping.
func diagnosticBundle(ctx context.Context, destination, base, id string, redact logRedactor) error {
	sort.SliceStable(redact.values, func(i, j int) bool { return len(redact.values[i]) > len(redact.values[j]) })
	if !idPattern.MatchString(id) {
		return errors.New("请选择任务")
	}
	file, err := os.Create(destination)
	if err != nil {
		return err
	}
	z := zip.NewWriter(file)
	fail := func(err error) error { z.Close(); file.Close(); return err }
	var included, warnings []string
	for _, suffix := range []string{".2", ".1", ""} {
		gui := logPath(base, id) + suffix
		f, err := os.Open(gui)
		if os.IsNotExist(err) {
			warnings = append(warnings, "GUI log unavailable: events.jsonl"+suffix)
			continue
		}
		if err != nil {
			return fail(err)
		}
		name := "gui/events.jsonl" + suffix
		part, err := z.Create(name)
		if err != nil {
			f.Close()
			return fail(err)
		}
		skipped, e := writeGUI(ctx, part, f, redact)
		f.Close()
		if ctx.Err() != nil {
			return fail(ctx.Err())
		}
		if e != nil || skipped > 0 {
			warnings = append(warnings, fmt.Sprintf("%s had %d invalid records; read error: %v", name, skipped, e))
		}
		included = append(included, name)
	}
	folders := []struct{ disk, archive string }{
		{ossutilLogDir(base, id), "ossutil"},
		{filepath.Join(base, id, "reports"), "reports"},
	}
	for _, folder := range folders {
		root, err := os.Lstat(folder.disk)
		if os.IsNotExist(err) {
			warnings = append(warnings, folder.archive+" logs unavailable for this task")
			continue
		}
		if err != nil {
			return fail(err)
		}
		if !root.IsDir() || root.Mode()&os.ModeSymlink != 0 {
			return fail(errors.New("日志目录类型异常"))
		}
		err = filepath.WalkDir(folder.disk, func(path string, d os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if d.Type()&os.ModeSymlink != 0 {
				return errors.New("日志目录包含链接，已停止打包")
			}
			if d.IsDir() {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() || !diagnosticExtension(path) {
				return nil
			}
			rel, err := filepath.Rel(folder.disk, path)
			if err != nil || !filepath.IsLocal(rel) {
				return errors.New("日志路径异常")
			}
			// Use relative log names. Logs can contain data paths for diagnosis.
			name := folder.archive + "/" + filepath.ToSlash(rel)
			in, err := os.Open(path)
			if err != nil {
				return err
			}
			defer in.Close()
			out, err := z.Create(name)
			if err != nil {
				return err
			}
			if err = redactLines(ctx, out, in, redact); err != nil {
				return err
			}
			included = append(included, name)
			return nil
		})
		if err != nil {
			return fail(err)
		}
	}
	metadata, _ := json.MarshalIndent(struct {
		Version, Task   string
		UTC             time.Time
		Files, Warnings []string
		Description     string
	}{appVersion, id, time.Now().UTC(), included, warnings, "GUI events, native ossutil logs, stdout/stderr and error reports. Credentials/signatures redacted. File names and paths retained for diagnosis."}, "", "  ")
	part, err := z.Create("bundle.json")
	if err != nil {
		return fail(err)
	}
	if _, err = part.Write(metadata); err != nil {
		return fail(err)
	}
	if err = z.Close(); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}
func sendLog(ctx context.Context, c Runner, base, id string, targets ...Task) (string, error) {
	unpin := pinLogs(logPath(base, id), logPath(base, id)+".1", logPath(base, id)+".2", filepath.Dir(ossutilLogDir(base, id)), filepath.Join(base, id, "reports"))
	defer unpin()
	if !idPattern.MatchString(id) {
		return "", errors.New("请选择任务")
	}
	tmp, err := os.MkdirTemp("", "OssUploaderDiagnostics-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	path := filepath.Join(tmp, "diagnostics.zip")
	var values []string
	if cli, ok := c.(CLI); ok {
		values = secretValues(cli)
	}
	if err = diagnosticBundle(ctx, path, base, id, logRedactor{values}); err != nil {
		return "", err
	}
	target := Task{}
	if len(targets) > 0 {
		target = targets[0]
	}
	key := fmt.Sprintf("%slog/%s/%s.zip", target.rootPrefix(), id, time.Now().UTC().Format("20060102T150405.000000000Z"))
	// Single-file cp handles multipart uploads for large debug bundles.
	_, err = c.Run(ctx, "cp", path, "oss://"+target.bucketName()+"/"+key, "--force", "--retry-times", "3")
	if err != nil {
		return "", err
	}
	return "oss://" + target.bucketName() + "/" + key, nil
}

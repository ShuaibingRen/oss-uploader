package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func logLevel(value string) string {
	if value == "debug" {
		return "debug"
	}
	return "info"
}
func ossutilLogDir(base, id string) string {
	return filepath.Join(filepath.Dir(base), "logs", id, "ossutil")
}

type commandTrace struct {
	folder                   string
	stdout, stderr           *os.File
	start                    time.Time
	operation, engine, level string
	stop                     context.CancelFunc
	done                     chan struct{}
	unpin                    func()
}

func (c CLI) trace(args []string) (*commandTrace, []string, string, error) {
	if c.LogDir == "" {
		return nil, args, "", nil
	}
	if err := os.MkdirAll(c.LogDir, 0700); err != nil {
		return nil, nil, "", err
	}
	folder, err := os.MkdirTemp(c.LogDir, time.Now().UTC().Format("20060102T150405.000")+"-")
	if err != nil {
		return nil, nil, "", err
	}
	t := &commandTrace{folder: folder, start: time.Now().UTC(), operation: args[0], engine: "2.4.1", level: logLevel(c.LogLevel)}
	t.stdout, err = os.OpenFile(filepath.Join(folder, "stdout.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return nil, nil, "", err
	}
	t.stderr, err = os.OpenFile(filepath.Join(folder, "stderr.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.stdout.Close()
		return nil, nil, "", err
	}
	dir := ""
	if c.NativeV1 {
		t.engine = "1.7.19"
		// 1.x writes ossutil.log in its working directory. All data,
		// config and checkpoint arguments are absolute, preserving resume.
		dir = folder
		args = append(append([]string(nil), args...), "--loglevel", t.level)
	} else {
		args = append(append([]string(nil), args...), "--loglevel", t.level, "--log-file", filepath.Join(folder, "ossutil.log"))
	}
	t.unpin = pinLogs(folder)
	ctx, stop := context.WithCancel(context.Background())
	t.stop, t.done = stop, make(chan struct{})
	go func() {
		defer close(t.done)
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				t.rotate()
			}
		}
	}()
	return t, args, dir, nil
}
func (t *commandTrace) finish(runErr error) error {
	if t == nil {
		return nil
	}
	defer t.unpin()
	t.stop()
	<-t.done
	a, b := t.stdout.Close(), t.stderr.Close()
	t.rotate()
	result := "success"
	if runErr != nil {
		result = "failed"
	}
	data, _ := json.MarshalIndent(struct {
		StartedUTC, FinishedUTC          time.Time
		Operation, Engine, Level, Result string
	}{t.start, time.Now().UTC(), t.operation, t.engine, t.level, result}, "", "  ")
	err := save(filepath.Join(t.folder, "command.json"), data)
	if err != nil {
		return err
	}
	if a != nil {
		return a
	}
	return b
}
func traceWriter(file *os.File, writer io.Writer) io.Writer {
	if file == nil {
		return writer
	}
	return io.MultiWriter(file, writer)
}

// Keep only the recent output in memory. Full output goes to the task log file.
type recentOutput struct{ bytes []byte }

func (r *recentOutput) Write(b []byte) (int, error) {
	const limit = 32768
	r.bytes = append(r.bytes, b...)
	if len(r.bytes) > limit {
		r.bytes = append([]byte(nil), r.bytes[len(r.bytes)-limit:]...)
	}
	return len(b), nil
}
func (r *recentOutput) String() string { return string(r.bytes) }

func secretValues(c CLI) []string {
	var paths []string
	for i, flag := range c.Flags {
		if (flag == "--config-file" || flag == "-c") && i+1 < len(c.Flags) {
			paths = append(paths, c.Flags[i+1])
		}
	}
	if len(paths) == 0 {
		if home, err := os.UserHomeDir(); err == nil {
			paths = append(paths, filepath.Join(home, ".ossutilconfig"))
		}
	}
	var values []string
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			key, value, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			switch strings.ToLower(strings.TrimSpace(key)) {
			case "accesskeyid", "accesskeysecret", "ststoken", "access_key_id", "access_key_secret", "sts_token":
				if v := strings.Trim(strings.TrimSpace(value), "\"'"); v != "" {
					values = append(values, v)
				}
			}
		}
	}
	return values
}
func traceError(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("无法写入 ossutil 日志 %w", err)
}

func (t *commandTrace) rotate() {
	for _, name := range []string{"ossutil.log", "stdout.log", "stderr.log"} {
		if err := rotateLog(filepath.Join(t.folder, name), logFileLimit); err != nil {
			fmt.Fprintln(os.Stderr, "日志轮转:", err)
		}
	}
}

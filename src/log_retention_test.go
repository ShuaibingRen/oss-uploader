package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRotateOpenAppendLog(t *testing.T) {
	p := filepath.Join(t.TempDir(), "ossutil.log")
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, s := range []string{"123456789", "abcdefghi"} {
		if _, err = f.WriteString(s); err != nil {
			t.Fatal(err)
		}
		if err = rotateLog(p, 8); err != nil {
			t.Fatal(err)
		}
	}
	a, _ := os.ReadFile(p + ".1")
	b, _ := os.ReadFile(p + ".2")
	if string(a) != "bcdefghi" || string(b) != "23456789" {
		t.Fatalf("wrong rotation %q %q", a, b)
	}
	if _, err = f.WriteString("tail"); err != nil {
		t.Fatal(err)
	}
	tail, _ := os.ReadFile(p)
	if string(tail) != "tail" {
		t.Fatalf("append handle invalid after rotation: %q", tail)
	}
}
func TestRetentionScopeAgeQuotaAndPins(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "tasks")
	task, err := newTask(filepath.Join(t.TempDir(), "images"), "")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	write := func(p string, age time.Duration) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, bytes.Repeat([]byte("x"), 10), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	old := logPath(base, task.ID) + ".2"
	recent := logPath(base, task.ID)
	native := filepath.Join(ossutilLogDir(base, task.ID), "cmd", "ossutil.log")
	report := filepath.Join(base, task.ID, "reports", "error.report")
	config := filepath.Join(root, "account.dat")
	checkpoint := filepath.Join(base, task.ID, "checkpoint", "ossutil.log")
	for _, p := range []string{old, native, config, checkpoint, report} {
		write(p, 20*24*time.Hour)
	}
	write(recent, 3*time.Hour)
	unpin := pinLogs(filepath.Dir(native))
	defer unpin()
	if err := cleanLogs(base, now, 25, 14*24*time.Hour); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{native, config, checkpoint} {
		if _, err := os.Stat(p); err != nil {
			t.Fatal("removed protected file", p, err)
		}
	}
	for _, p := range []string{old, report} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatal("old log retained", p)
		}
	}
	// The pinned native log counts toward the quota but is protected. A second old
	// GUI file exceeds that quota, so the oldest unpinned file is removed.
	another := recent + ".1"
	write(another, 4*time.Hour)
	if err := cleanLogs(base, now, 25, 14*24*time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(another); !os.IsNotExist(err) {
		t.Fatal("quota not enforced")
	}
	if _, err := os.Stat(recent); err != nil {
		t.Fatal("newer GUI log removed")
	}
}
func TestMigrateLegacyLog(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "user", "tasks")
	source := filepath.Join(root, "app", "ossutil-1.7.19", "ossutil.log")
	if err := os.MkdirAll(filepath.Dir(source), 0700); err != nil {
		t.Fatal(err)
	}
	content := bytes.Repeat([]byte("x"), int(logFileLimit)+10)
	if err := os.WriteFile(source, content, 0600); err != nil {
		t.Fatal(err)
	}
	if err := migrateLegacyLog(base, filepath.Join(root, "app")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(source); !os.IsNotExist(err) {
		t.Fatal("obsolete shared log remains")
	}
	logs, _ := filepath.Glob(filepath.Join(root, "user", "logs", "legacy", "*.log"))
	if len(logs) != 1 {
		t.Fatal(logs)
	}
	data, err := os.ReadFile(logs[0])
	if err != nil || int64(len(data)) != logFileLimit {
		t.Fatal("legacy log not bounded", err)
	}
}

package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const logFileLimit int64 = 8 << 20
const logTotalLimit int64 = 512 << 20
const logMaxAge = 14 * 24 * time.Hour

// Copy/truncate keeps the native logger's append handle valid on Windows.
// A rotation can lose records written between the snapshot and truncation.
func rotateLog(path string, limit int64) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0600)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() <= limit {
		return err
	}
	if err = os.Remove(path + ".2"); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err = os.Rename(path+".1", path+".2"); err != nil && !os.IsNotExist(err) {
		return err
	}
	out, err := os.OpenFile(path+".1", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, io.NewSectionReader(f, st.Size()-limit, limit))
	closeErr := out.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return f.Truncate(0)
}

type retainedFile struct {
	path     string
	size     int64
	modified time.Time
	pinned   bool
}

var retentionMu sync.Mutex

// Only traverse the application's log root and each task's reports directory.
// Never traverse source data, checkpoints, configs or links.
func cleanLogs(base string, now time.Time, quota int64, age time.Duration) error {
	retentionMu.Lock()
	defer retentionMu.Unlock()
	roots := []string{filepath.Join(filepath.Dir(base), "logs")}
	entries, err := os.ReadDir(base)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	for _, e := range entries {
		if e.IsDir() && idPattern.MatchString(e.Name()) {
			roots = append(roots, filepath.Join(base, e.Name(), "reports"))
		}
	}
	var dirs []string
	var files []retainedFile
	var total int64
	for _, root := range roots {
		st, err := os.Lstat(root)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			continue
		}
		err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			if d.IsDir() {
				dirs = append(dirs, path)
				return nil
			}
			if !diagnosticExtension(path) && !strings.Contains(filepath.Base(path), ".jsonl") {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return nil
			}
			files = append(files, retainedFile{path, info.Size(), info.ModTime(), logPinned(path)})
			total += info.Size()
			return nil
		})
		if err != nil {
			return err
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].modified.Before(files[j].modified) })
	for _, f := range files {
		if f.pinned {
			continue
		}
		if now.Sub(f.modified) <= age && total <= quota {
			continue
		}
		// Recently modified files may be open by ossutil or the GUI. Retain them
		// until idle, even when the total budget is temporarily exceeded.
		if now.Sub(f.modified) < 2*time.Minute {
			continue
		}
		if err := os.Remove(f.path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("清理旧日志: %w", err)
		}
		total -= f.size
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		if !logPinned(dirs[i]) {
			_ = os.Remove(dirs[i])
		}
	}
	return nil
}

func maintainLogs(ctx context.Context, base string) {
	run := func() {
		if err := cleanLogs(base, time.Now(), logTotalLimit, logMaxAge); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}
	run()
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}

var pinnedLogs = map[string]int{}

func pinLogs(paths ...string) func() {
	retentionMu.Lock()
	for _, p := range paths {
		pinnedLogs[filepath.Clean(p)]++
	}
	retentionMu.Unlock()
	return func() {
		retentionMu.Lock()
		defer retentionMu.Unlock()
		for _, p := range paths {
			p = filepath.Clean(p)
			pinnedLogs[p]--
			if pinnedLogs[p] == 0 {
				delete(pinnedLogs, p)
			}
		}
	}
}
func logPinned(path string) bool {
	for p := range pinnedLogs {
		if path == p || strings.HasPrefix(path, p+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}

// 1.4.2 let ossutil 1.x write a shared log next to its executable. Retain
// only its tail in the managed root, then remove that obsolete shared file.
func migrateLegacyLog(base, install string) error {
	source := filepath.Join(install, "ossutil-1.7.19", "ossutil.log")
	st, err := os.Lstat(source)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return nil
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	root := filepath.Join(filepath.Dir(base), "logs", "legacy")
	if err = os.MkdirAll(root, 0700); err != nil {
		return err
	}
	out, err := os.CreateTemp(root, "ossutil.log-*.log")
	if err != nil {
		return err
	}
	offset := st.Size() - logFileLimit
	if offset < 0 {
		offset = 0
	}
	_, err = io.Copy(out, io.NewSectionReader(in, offset, st.Size()-offset))
	ce := out.Close()
	if err != nil {
		return err
	}
	if ce != nil {
		return ce
	}
	if err = in.Close(); err != nil {
		return err
	}
	return os.Remove(source)
}

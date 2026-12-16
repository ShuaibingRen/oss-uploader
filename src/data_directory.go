package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func dataDirectory() string { return filepath.Join(os.Getenv("LOCALAPPDATA"), "OssUploader") }

// Run under the shared old/new single-instance lock, before opening any data.
// Rename preserves encrypted credentials, file timestamps and checkpoints.
// If a prior attempt stopped mid-merge, preflight then resume without overwrite.
func migrateDataDirectory(local string) error {
	old, next := filepath.Join(local, "HuabioUploader"), filepath.Join(local, "OssUploader")
	previous, err := os.Lstat(old)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !previous.IsDir() || previous.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("旧数据目录类型异常: %s", old)
	}
	current, err := os.Lstat(next)
	if os.IsNotExist(err) {
		return os.Rename(old, next)
	}
	if err != nil {
		return err
	}
	if !current.IsDir() || current.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("新数据目录类型异常: %s", next)
	}
	var dirs, files []string
	err = filepath.WalkDir(old, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("迁移目录包含链接: %s", path)
		}
		rel, err := filepath.Rel(old, path)
		if err != nil {
			return err
		}
		source, err := d.Info()
		if err != nil {
			return err
		}
		target, err := os.Lstat(filepath.Join(next, rel))
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if target != nil && (target.Mode()&os.ModeSymlink != 0 || source.IsDir() != target.IsDir()) {
			return fmt.Errorf("目录迁移冲突，已保留两个目录: %s", rel)
		}
		if d.IsDir() {
			dirs = append(dirs, rel)
			return nil
		}
		if !source.Mode().IsRegular() {
			return fmt.Errorf("无法迁移特殊文件: %s", rel)
		}
		if target != nil {
			if !target.Mode().IsRegular() || source.Size() != target.Size() {
				return fmt.Errorf("目录迁移存在不同的同名文件，已保留两个目录: %s", rel)
			}
			a, err := dataFileHash(path)
			if err != nil {
				return err
			}
			b, err := dataFileHash(filepath.Join(next, rel))
			if err != nil {
				return err
			}
			if a != b {
				return fmt.Errorf("目录迁移存在不同的同名文件，已保留两个目录: %s", rel)
			}
		}
		files = append(files, rel)
		return nil
	})
	if err != nil {
		return err
	}
	for _, rel := range dirs {
		if err := os.MkdirAll(filepath.Join(next, rel), 0700); err != nil {
			return err
		}
	}
	for _, rel := range files {
		source, target := filepath.Join(old, rel), filepath.Join(next, rel)
		if _, err := os.Lstat(target); os.IsNotExist(err) {
			if err = os.Rename(source, target); err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else if err = os.Remove(source); err != nil {
			return err
		}
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := os.Remove(filepath.Join(old, dirs[i])); err != nil {
			return err
		}
	}
	return nil
}
func dataFileHash(path string) ([32]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return [32]byte{}, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return [32]byte{}, err
	}
	var sum [32]byte
	copy(sum[:], h.Sum(nil))
	return sum, nil
}

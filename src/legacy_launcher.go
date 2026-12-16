package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const defaultDownloadPageURL = "https://shuaibingren.github.io/oss-uploader/"

// Remove only the obsolete entry point in this installation, never user data
// or the versioned binaries retained for older clients' update compatibility.
func removeLegacyLauncher(install, running string) error {
	target := filepath.Join(install, "HuabioUploader.exe")
	if strings.EqualFold(filepath.Clean(target), filepath.Clean(running)) {
		return nil
	}
	info, err := os.Lstat(target)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("旧启动文件不是普通文件，已保留: %s", target)
	}
	return os.Remove(target)
}

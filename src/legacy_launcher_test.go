package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRemoveLegacyLauncher(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"HuabioUploader.exe", "OssUploader.exe", "ossutil.exe", "HuabioUploader-1.4.4.exe"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := removeLegacyLauncher(root, filepath.Join(root, "HuabioUploader.exe")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "HuabioUploader.exe")); err != nil {
		t.Fatal("removed running launcher")
	}
	if err := removeLegacyLauncher(root, filepath.Join(root, "OssUploader.exe")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "HuabioUploader.exe")); !os.IsNotExist(err) {
		t.Fatal("obsolete launcher remains")
	}
	for _, name := range []string{"OssUploader.exe", "ossutil.exe", "HuabioUploader-1.4.4.exe"} {
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			t.Fatal("unrelated program removed", name, err)
		}
	}
	if err := removeLegacyLauncher(root, filepath.Join(root, "OssUploader.exe")); err != nil {
		t.Fatal("cleanup is not idempotent", err)
	}
}

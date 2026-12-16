//go:build windows && amd64

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestDPAPIAccount(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	a := Account{AccessKeyID: "fake-AK", Secret: "fake-secret", Region: "cn-shanghai"}
	if err := saveAccount(a); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(accountPath())
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(a.Secret)) {
		t.Fatal("unencrypted secret")
	}
	// Simulate an existing installation, then migrate the encrypted blob.
	if err := os.Rename(dataDirectory(), filepath.Join(os.Getenv("LOCALAPPDATA"), "HuabioUploader")); err != nil {
		t.Fatal(err)
	}
	if err := migrateDataDirectory(os.Getenv("LOCALAPPDATA")); err != nil {
		t.Fatal(err)
	}
	migrated, err := os.ReadFile(accountPath())
	if err != nil || !bytes.Equal(raw, migrated) {
		t.Fatal("credential blob changed during migration", err)
	}
	loaded, err := loadAccount()
	if err != nil || loaded != a {
		t.Fatal("roundtrip failed", err)
	}
}

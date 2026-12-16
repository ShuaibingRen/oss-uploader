//go:build windows && amd64

package main

import (
	"bytes"
	"os"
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
	loaded, err := loadAccount()
	if err != nil || loaded != a {
		t.Fatal("roundtrip failed", err)
	}
}

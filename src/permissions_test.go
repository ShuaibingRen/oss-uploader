package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestPutListOnly(t *testing.T) {
	b, f := setup(t, map[string][]byte{"one.vsi": []byte("ok"), "lost.vsi": []byte("lost"), "short.bin": []byte("long")})
	f.Lock()
	f.putListOnly = true
	f.Unlock()
	if err := b.run(context.Background()); err == nil || len(b.LastDiff.SizeMismatch) != 1 || b.LastDiff.SizeMismatch[0] != "short.bin" {
		t.Fatalf("expected a size mismatch after automatic upload: %v, %+v", err, b.LastDiff)
	}
	if err := b.replaceSizeMismatches(context.Background(), func(context.Context, []sizeDifference) []string {
		return []string{"short.bin"}
	}); err != nil {
		t.Fatal(err)
	}
	if err := b.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.Lock()
	defer f.Unlock()
	if f.denied != 0 {
		t.Fatal("unexpected read requests", f.denied)
	}
}
func TestPutListCheckpoint(t *testing.T) {
	b, f := setup(t, map[string][]byte{"video.ets": bytes.Repeat([]byte("test"), 1<<20)})
	b.CLI = smallParts{b.CLI}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	f.Lock()
	f.stop = cancelAfterSavedCheckpoint(t, b, cancel)
	f.putListOnly = true
	f.Unlock()
	if err := b.run(ctx); err != context.Canceled {
		t.Fatal(err)
	}
	if err := b.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.Lock()
	defer f.Unlock()
	t.Log(f.counts)
	if f.denied != 1 || f.counts[1] != 2 || f.counts[2] != 2 || f.counts[4] != 1 {
		t.Fatalf("expected a restart of the interrupted file after ListParts was denied: denied=%d, parts=%v", f.denied, f.counts)
	}
}
func TestAccountConfig(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	if err := os.MkdirAll(filepath.Dir(accountPath()), 0700); err != nil {
		t.Fatal(err)
	}
	a := Account{AccessKeyID: "fake", Secret: "fake-secret", Region: "cn-shanghai"}
	file, cleanup, err := a.temporaryConfig()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil || !bytes.Contains(data, []byte("fake-secret")) {
		t.Fatal(err)
	}
	cleanup()
	if _, err = os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("config not cleaned")
	}
	a.Secret = "foo\nendpoint=bad"
	if a.validate() == nil {
		t.Fatal("config injection")
	}
}

func TestOSSUtilV2UploadWithGUIAccount(t *testing.T) {
	b, f := setup(t, map[string][]byte{"probe.bin": []byte("account probe")})
	t.Setenv("LOCALAPPDATA", t.TempDir())
	if err := os.MkdirAll(filepath.Dir(accountPath()), 0700); err != nil {
		t.Fatal(err)
	}
	account := Account{AccessKeyID: "fake-id", Secret: "fake-secret", Region: "cn-hangzhou"}
	path, cleanup, err := account.temporaryConfig()
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	cli := b.CLI.(CLI)
	endpoint := cli.Flags[slices.Index(cli.Flags, "--endpoint")+1]
	cli.Flags = []string{"--language", "en", "--ignore-env-var", "--addressing-style", "path",
		"--endpoint", endpoint, "--config-file", path, "--region", account.Region}
	b.CLI = cli
	if err := b.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.Lock()
	defer f.Unlock()
	if !bytes.Equal(f.items[b.prefix()+"probe.bin"], []byte("account probe")) {
		t.Fatal("authenticated upload did not reach OSS")
	}
}

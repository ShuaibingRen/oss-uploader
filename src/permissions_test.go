package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPutListOnly(t *testing.T) {
	b, f := setup(t, map[string][]byte{"one.vsi": []byte("ok"), "lost.vsi": []byte("lost"), "short.bin": []byte("long")})
	testV1Engine(t, b)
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
	testV1Engine(t, b)
	b.V1 = smallV1Parts{b.V1}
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
	if f.denied != 0 {
		t.Fatal("unexpected read requests", f.denied)
	}
	if f.counts[1] != 1 {
		t.Fatal("lost checkpoint")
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

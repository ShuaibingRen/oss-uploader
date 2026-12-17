package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestFolderCollision(t *testing.T) {
	b, f := setup(t, map[string][]byte{"one": []byte("c")})
	if b.target() != "oss://experimental-data-receiver/huabio/实验 数据/" {
		t.Fatal(b.target())
	}
	if err := b.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.Lock()
	if string(f.items["huabio/实验 数据/one"]) != "c" {
		t.Error("missing target object")
	}
	f.Unlock()
	b.Task, _ = newTask(b.Source, "")
	b.Dir = filepath.Join(filepath.Dir(b.Dir), b.ID)
	for i := 0; i < 2; i++ {
		if b.run(context.Background()) == nil {
			t.Fatal("collision accepted")
		}
	}
	f.Lock()
	defer f.Unlock()
	for k, n := range f.puts {
		if n != 1 {
			t.Error(k, n)
		}
	}
}
func TestLegacy(t *testing.T) {
	b, _ := setup(t, map[string][]byte{"one": []byte("abc")})
	b.Folder = ""
	b.Control = ""
	if err := b.prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	original := "RelativePath,SizeBytes,CRC64,SourceFolder\none,3,123,实验 数据\n"
	if err := save(b.path("manifest.csv"), []byte(original)); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(b.target(), "/"+b.ID+"/data/") {
		t.Fatal(b.target())
	}
	if err := b.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	buf, err := os.ReadFile(b.path("manifest.csv"))
	if err != nil || string(buf) != original {
		t.Fatal("incompatible legacy manifest")
	}
}
func TestGuard(t *testing.T) {
	if _, err := newTask(filepath.Join(t.TempDir(), "log"), ""); err == nil {
		t.Fatal("log namespace collision")
	}
	b, f := setup(t, map[string][]byte{"manifest.csv": []byte("csv")})
	if b.run(context.Background()) == nil || len(f.puts) != 0 {
		t.Fatal("reserved key was not protected")
	}
}

type capture struct{ commands [][]string }

func (c *capture) Run(ctx context.Context, a ...string) ([]byte, error) {
	c.commands = append(c.commands, a)
	return nil, nil
}
func TestTransferFlags(t *testing.T) {
	b := Batch{Dir: t.TempDir()}
	c := new(capture)
	b.CLI = c
	if err := b.upload(context.Background(), []string{"one"}); err != nil {
		t.Fatal(err)
	}
	a := c.commands[len(c.commands)-1]
	if !slices.Contains(a, "-r") || !slices.Contains(a, "--parallel=8") || !slices.Contains(a, "-j") || a[slices.Index(a, "-j")+1] != "5" || slices.Contains(a, "-u") || a[slices.Index(a, "--checkpoint-dir")+1] != b.path("checkpoints") {
		t.Fatal(a)
	}
}
func TestLog(t *testing.T) {
	b, f := setup(t, map[string][]byte{"name-PRIVATE": []byte("private")})
	base := filepath.Join(t.TempDir(), "tasks")
	log, err := openJournal(logPath(base, b.ID))
	if err != nil {
		t.Fatal(err)
	}
	b.Log = log
	b.Show = log.note
	log.note("传输进程异常", "AccessDenied https://PRIVATE/?signature=secret")
	if err = b.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	log.note("传输核验通过", "PRIVATE")
	log.file.Close()
	key, err := sendLog(context.Background(), b.CLI, base, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(key, "oss://"+bucket+"/huabio/log/"+b.ID+"/") {
		t.Fatal(key)
	}
	f.Lock()
	data := f.items[strings.TrimPrefix(key, "oss://"+bucket+"/")]
	f.Unlock()
	if !strings.HasSuffix(key, ".zip") {
		t.Fatal("expected a diagnostic ZIP")
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var gui []byte
	for _, file := range archive.File {
		if file.Name == "gui/events.jsonl" {
			reader, e := file.Open()
			if e != nil {
				t.Fatal(e)
			}
			gui, e = io.ReadAll(reader)
			reader.Close()
			if e != nil {
				t.Fatal(e)
			}
		}
	}
	if bytes.Contains(gui, []byte("signature=secret")) || !bytes.Contains(gui, []byte("AccessDenied")) || !bytes.Contains(gui, []byte("verified")) || !bytes.Contains(gui, []byte("matched")) {
		t.Fatalf("invalid diagnostic GUI log %s", gui)
	}

	b.Log = nil
	b.Show = func(string, string) {}
	if err = b.run(context.Background()); err != nil {
		t.Fatal(err)
	}
}
func TestUpdate(t *testing.T) {
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	r := release{Version: "1.9.0", SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("MZ test")))}
	r.Signature = hex.EncodeToString(ed25519.Sign(key, r.message()))
	doc, _ := json.Marshal(r)
	if _, err := parseRelease(doc, hex.EncodeToString(pub)); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := save(activePath(dir), doc); err != nil {
		t.Fatal(err)
	}
	if _, err := selectedVersion(dir, hex.EncodeToString(pub)); err == nil {
		t.Fatal("missing binary accepted")
	}
	if err := rollback(dir); err != nil {
		t.Fatal(err)
	}
	r.Version = "2.0.0"
	doc, _ = json.Marshal(r)
	if _, err := parseRelease(doc, hex.EncodeToString(pub)); err == nil {
		t.Fatal("forged version")
	}
}

func testV1Engine(t *testing.T, b *Batch) {
	exe := os.Getenv("OSSUTIL1_TEST")
	if exe == "" {
		t.Skip("set OSSUTIL1_TEST to the official 1.7.19 executable")
	}
	c := b.CLI.(CLI)
	endpoint := c.Flags[slices.Index(c.Flags, "--endpoint")+1]
	if !strings.HasPrefix(endpoint, "http://127.0.0.1:") {
		t.Fatal("loopback only")
	}
	c.Path = exe
	cfg := filepath.Join(t.TempDir(), "dummy")
	text := "[Credentials]\naccessKeyID=fake\naccessKeySecret=fake\nregion=cn-hangzhou\nendpoint=" + endpoint + "\n"
	if err := os.WriteFile(cfg, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	c.Flags = []string{"--force-path-style", "-e", endpoint, "--config-file", cfg, "--region", "cn-hangzhou", "--sign-version", "v4"}
	b.V1 = c
}
func TestRealV1(t *testing.T) {
	files := map[string][]byte{"正常.vsi": []byte("ok"), "_正常_/stack/short.bin": []byte("longer"), "lost.vsi": []byte("lost"), "folder/one.ets": []byte("abcd")}
	b, f := setup(t, files)
	testV1Engine(t, b)
	if err := b.run(context.Background()); err == nil || len(b.LastDiff.SizeMismatch) != 1 || b.LastDiff.SizeMismatch[0] != "_正常_/stack/short.bin" {
		t.Fatalf("expected a size mismatch after automatic upload: %v, %+v", err, b.LastDiff)
	}
	if err := b.replaceSizeMismatches(context.Background(), func(context.Context, []sizeDifference) []string {
		return []string{"_正常_/stack/short.bin"}
	}); err != nil {
		t.Fatal(err)
	}
	f.Lock()
	defer f.Unlock()
	for k, v := range files {
		key := b.prefix() + k
		n := 1
		if strings.HasSuffix(k, "short.bin") || k == "lost.vsi" {
			n = 2
		}
		if !bytes.Equal(f.items[key], v) || f.puts[key] != n {
			t.Errorf("wrong data or counts %s %d", k, f.puts[key])
		}
	}
}

type smallV1Parts struct{ Runner }

func (c smallV1Parts) Run(ctx context.Context, args ...string) ([]byte, error) {
	for i, s := range args {
		if s == "--parallel=8" {
			args[i] = "--parallel=1"
		}
	}
	args = append(args, "--part-size=1048576", "--bigfile-threshold=1048576")
	return c.Runner.Run(ctx, args...)
}

func TestCheckpointV1(t *testing.T) {
	b, f := setup(t, map[string][]byte{"video.ets": bytes.Repeat([]byte("test"), 1<<20)})
	testV1Engine(t, b)
	b.V1 = smallV1Parts{b.V1}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	f.Lock()
	f.stop = cancelAfterSavedCheckpoint(t, b, cancel)
	f.Unlock()
	if err := b.run(ctx); err != context.Canceled {
		t.Fatalf("expected interrupt, got %v", err)
	}
	b.Task = readTaskForTest(t, b.path("task.json"))
	if err := b.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.Lock()
	defer f.Unlock()
	t.Log("1.7.19 part transmissions", f.counts)
	if f.counts[1] != 1 || f.counts[2] != 2 || f.counts[4] != 1 {
		t.Fatal("checkpoint not reused")
	}
}

func TestSizeOnly(t *testing.T) {
	b, f := setup(t, map[string][]byte{"same.ets": []byte("original")})
	if err := b.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.Lock()
	f.dataHeads = 0
	f.Unlock()
	if err := b.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.Lock()
	defer f.Unlock()
	if bytes.Contains(f.items[b.prefix()+b.manifestKey()], []byte("CRC")) || f.dataHeads != 0 || f.puts[b.prefix()+"same.ets"] != 1 || bytes.Equal(f.items[b.prefix()+"same.ets"], []byte("original")) {
		t.Fatal("expected size-only comparison")
	}
	if _, err := os.Stat(b.path("crc.json")); !os.IsNotExist(err) {
		t.Fatal("unexpected CRC cache")
	}
}
func TestCredentials(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config")
	err := os.WriteFile(cfg, []byte("[Credentials]\nendpoint = https://oss-cn-shanghai-internal.aliyuncs.com\n"), 0600)
	if err != nil {
		t.Fatal(err)
	}
	if ok, r := legacyConfig(cfg); !ok || r != "cn-shanghai" {
		t.Fatal(ok, r)
	}
}

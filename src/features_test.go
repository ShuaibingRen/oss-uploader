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
	if err := b.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ready, readOnly, err := b.verificationMode(); !ready || !readOnly || err != nil {
		t.Fatal("same destination must take the read-only path", err)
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
	r.Version = "2.0.0"
	doc, _ = json.Marshal(r)
	if _, err := parseRelease(doc, hex.EncodeToString(pub)); err == nil {
		t.Fatal("forged version")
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

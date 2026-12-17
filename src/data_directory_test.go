package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestDataDirectoryMigration(t *testing.T) {
	for _, merge := range []bool{false, true} {
		t.Run(map[bool]string{false: "rename", true: "merge"}[merge], func(t *testing.T) {
			local := t.TempDir()
			t.Setenv("LOCALAPPDATA", local)
			old := filepath.Join(local, "HuabioUploader")
			next := dataDirectory()
			files := []string{"account.dat", "tasks/id/task.json", "tasks/id/checkpoints/state", "logs/id.jsonl"}
			for _, p := range files {
				path := filepath.Join(old, p)
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(p), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if merge {
				if err := os.MkdirAll(filepath.Join(next, "logs"), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(next, "logs", "new.jsonl"), []byte("new"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			for i := 0; i < 2; i++ {
				if err := migrateDataDirectory(local); err != nil {
					t.Fatal(err)
				}
			}
			for _, p := range files {
				b, err := os.ReadFile(filepath.Join(next, p))
				if err != nil || string(b) != p {
					t.Fatal(p, err)
				}
			}
			if _, err := os.Stat(old); !os.IsNotExist(err) {
				t.Fatal("old directory remains")
			}
			if accountPath() != filepath.Join(next, "account.dat") {
				t.Fatal(accountPath())
			}
		})
	}
}
func TestDataMigrationConflictPreservesFiles(t *testing.T) {
	local := t.TempDir()
	for _, name := range []string{"HuabioUploader", "OssUploader"} {
		dir := filepath.Join(local, name)
		os.MkdirAll(dir, 0700)
		os.WriteFile(filepath.Join(dir, "account.dat"), []byte(name), 0600)
	}
	if err := migrateDataDirectory(local); err == nil {
		t.Fatal("conflict accepted")
	}
	for _, name := range []string{"HuabioUploader", "OssUploader"} {
		b, err := os.ReadFile(filepath.Join(local, name, "account.dat"))
		if err != nil || string(b) != name {
			t.Fatal("overwritten", name, err)
		}
	}
}
func TestCheckpointAfterDataDirectoryMigration(t *testing.T) {
	b, f := setup(t, map[string][]byte{"video.ets": bytes.Repeat([]byte("test"), 1<<20)})
	local := t.TempDir()
	b.Dir = filepath.Join(local, "HuabioUploader", "tasks", b.ID)
	if err := os.MkdirAll(filepath.Dir(b.Dir), 0700); err != nil {
		t.Fatal(err)
	}
	b.CLI = smallParts{b.CLI}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.Lock()
	f.stop = cancelAfterSavedCheckpoint(t, b, cancel)
	f.Unlock()
	if err := b.run(ctx); err != context.Canceled {
		t.Fatal(err)
	}
	if err := migrateDataDirectory(local); err != nil {
		t.Fatal(err)
	}
	b.Dir = filepath.Join(local, "OssUploader", "tasks", b.ID)
	b.Task = readTaskForTest(t, b.path("task.json"))
	if err := b.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.Lock()
	defer f.Unlock()
	if f.counts[1] != 1 || f.counts[2] != 2 {
		t.Fatal("checkpoint not reused after directory migration", f.counts)
	}
}

// A task from the old engine carries the same source snapshot and OSS prefix.
// The new engine must skip completed objects while starting the unfinished file.
func TestContinueLegacyEngineTaskWithV2(t *testing.T) {
	ctx := context.Background()
	complete := []byte("kept")
	pending := bytes.Repeat([]byte("parts"), 1<<20)
	b, f := setup(t, map[string][]byte{"complete.txt": complete, "unfinished.ets": pending})
	b.Workflow = false
	b.Engine = "1.7.19"
	if err := b.prepare(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := b.manifest(ctx); err != nil {
		t.Fatal(err)
	}
	manifest, err := os.ReadFile(b.path("manifest.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(b.path("checkpoints"), 0700); err != nil {
		t.Fatal(err)
	}
	oldCheckpoint := b.path(filepath.Join("checkpoints", "legacy-upload.cp"))
	legacy := []byte(`{"UploadID":"old-upload","Parts":[{"IsCompleted":true}]}`)
	if err := os.WriteFile(oldCheckpoint, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	f.Lock()
	f.items[b.prefix()+b.manifestKey()] = manifest
	f.items[b.prefix()+"complete.txt"] = complete
	f.putListOnly = true
	f.Unlock()
	b.Task = readTaskForTest(t, b.path("task.json"))
	b.CLI = smallParts{b.CLI}
	plan, err := b.stageVerify(ctx, nil)
	if err == nil || plan == nil {
		t.Fatalf("legacy resume must first show a read-only difference: %v", err)
	}
	if _, err := b.stageVerify(ctx, plan); err != nil {
		t.Fatal(err)
	}
	if contents, err := os.ReadFile(oldCheckpoint); err != nil || !bytes.Equal(contents, legacy) {
		t.Fatal("old checkpoint was changed", err)
	}
	f.Lock()
	defer f.Unlock()
	if f.puts[b.prefix()+"complete.txt"] != 0 || f.counts[1] != 1 || f.denied != 0 ||
		!bytes.Equal(f.items[b.prefix()+"unfinished.ets"], pending) {
		t.Fatalf("unexpected legacy task continuation: puts=%v, parts=%v, denied=%d", f.puts, f.counts, f.denied)
	}
}

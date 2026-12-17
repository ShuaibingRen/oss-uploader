package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkflowStagesAndAutomaticRepair(t *testing.T) {
	ctx := context.Background()
	b, f := setup(t, map[string][]byte{"short.bin": []byte("complete"), "lost.vsi": []byte("lost")})
	b.Workflow = true
	f.putListOnly = true

	if plan, err := b.stageVerify(ctx, nil); err == nil || plan != nil {
		t.Fatal("verification must wait for upload")
	}
	if err := b.stageUpload(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(b.path("verified.json")); !os.IsNotExist(err) {
		t.Fatal("upload marked the batch verified")
	}
	// Reload the saved task before verifying to cover the GUI restart path.
	b.Task = readTaskForTest(t, b.path("task.json"))
	if ready, readOnly, err := b.verificationMode(); !ready || readOnly || err != nil {
		t.Fatal("unfinished current batch lost automatic repair eligibility", err)
	}
	if plan, err := b.stageVerify(ctx, nil); err != nil || plan != nil {
		t.Fatalf("current batch did not repair both differences: %v, %+v", err, b.LastDiff)
	}
	text := b.acceptance().text()
	if !strings.Contains(text, b.target()) || !strings.Contains(text, b.ID) || !strings.Contains(text, "2 个文件") {
		t.Fatal("incomplete acceptance summary", text)
	}
	f.Lock()
	defer f.Unlock()
	for _, file := range []string{"short.bin", "lost.vsi"} {
		if f.puts[b.prefix()+file] != 2 {
			t.Fatal("file not repaired automatically", file)
		}
	}
	if f.denied != 0 {
		t.Fatal("automatic repair required more than PutObject and ListObjects")
	}
}

func TestWorkflowRequiresOneConfirmationAndRechecksObjects(t *testing.T) {
	ctx := context.Background()
	b, f := setup(t, map[string][]byte{
		"repair.bin": []byte("correct"), "gone.vsi": []byte("should be present"),
		"changed.bin": []byte("correct"), "intact.vsi": []byte("keep"),
	})
	b.Workflow = true
	if err := b.stageUpload(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := b.stageVerify(ctx, nil); err != nil {
		t.Fatal(err)
	}
	f.Lock()
	f.putListOnly = true
	f.items[b.prefix()+"repair.bin"] = []byte("bad")
	f.items[b.prefix()+"changed.bin"] = []byte("old")
	delete(f.items, b.prefix()+"gone.vsi")
	f.Unlock()
	plan, err := b.stageVerify(ctx, nil)
	if err == nil || plan == nil || len(plan.Missing) != 1 || len(plan.SizeMismatch) != 2 {
		t.Fatalf("wrong historical preview: %v %+v", err, plan)
	}
	f.Lock()
	if f.puts[b.prefix()+"repair.bin"] != 1 || f.puts[b.prefix()+"gone.vsi"] != 1 {
		t.Error("read-only verification wrote to the cloud")
	}
	f.items[b.prefix()+"changed.bin"] = []byte("new") // Same size, different ETag.
	delete(f.items, b.prefix()+"intact.vsi")
	f.Unlock()
	after, err := b.stageVerify(ctx, plan)
	if err == nil || after == nil || len(after.Missing) != 1 || len(after.SizeMismatch) != 1 {
		t.Fatalf("wrong differences after approved repair: %v %+v", err, after)
	}
	f.Lock()
	defer f.Unlock()
	if string(f.items[b.prefix()+"repair.bin"]) != "correct" || f.puts[b.prefix()+"gone.vsi"] != 2 {
		t.Fatal("confirmed files not repaired together")
	}
	if string(f.items[b.prefix()+"changed.bin"]) != "new" || f.puts[b.prefix()+"intact.vsi"] != 1 || f.denied != 0 {
		t.Fatal("wrote an object that changed after confirmation, or required object-read access")
	}
}

func TestWorkflowTreatsExistingDirectoryAsReadOnly(t *testing.T) {
	ctx := context.Background()
	b, f := setup(t, map[string][]byte{"already.bin": []byte("correct"), "absent.bin": []byte("missing")})
	b.Workflow = true
	f.items[b.prefix()+"already.bin"] = []byte("short")
	f.items[b.prefix()+"extra.bin"] = []byte("keep")
	if err := b.stageUpload(ctx); err != nil {
		t.Fatal(err)
	}
	plan, err := b.stageVerify(ctx, nil)
	if err == nil || plan == nil || len(plan.Files) != 2 || len(plan.RemoteOnly) != 1 {
		t.Fatalf("wrong preview for existing prefix: %v %+v", err, plan)
	}
	f.Lock()
	defer f.Unlock()
	if len(f.puts) != 0 {
		t.Fatal("wrote to existing prefix before confirmation")
	}
}

func TestWorkflowDoesNotAuthorizeReplacementAfterObjectChanges(t *testing.T) {
	ctx := context.Background()
	b, f := setup(t, map[string][]byte{"short.bin": []byte("correct")})
	b.Workflow = true
	if err := b.stageUpload(ctx); err != nil {
		t.Fatal(err)
	}
	f.Lock()
	f.items[b.prefix()+"short.bin"] = []byte("x") // Same short size, different object.
	f.Unlock()
	if plan, err := b.stageVerify(ctx, nil); err == nil || plan == nil {
		t.Fatalf("unexpected verification result: %v %+v", err, plan)
	}
	f.Lock()
	defer f.Unlock()
	if f.puts[b.prefix()+"short.bin"] != 1 || !bytes.Equal(f.items[b.prefix()+"short.bin"], []byte("x")) {
		t.Fatal("automatically replaced a changed object")
	}
}

func TestWorkflowCannotVerifyAfterCRCFailure(t *testing.T) {
	ctx := context.Background()
	b, f := setup(t, map[string][]byte{"good.bin": []byte("size alone cannot verify CRC")})
	b.Workflow = true
	f.badCRC = true
	if err := b.stageUpload(ctx); !errors.Is(err, errTransferCRC) {
		t.Fatal("CRC failure was not detected", err)
	}
	b.Task = readTaskForTest(t, b.path("task.json"))
	if err := b.stageUpload(ctx); !errors.Is(err, errTransferCRC) {
		t.Fatal("reopening a failed CRC task silently advanced upload", err)
	}
	if _, err := b.stageVerify(ctx, nil); !errors.Is(err, errTransferCRC) {
		t.Fatal("read-only size check accepted CRC failure", err)
	}
}

func TestWorkflowResumesLegacyTaskOnlyAfterConfirmation(t *testing.T) {
	ctx := context.Background()
	b, f := setup(t, map[string][]byte{"old.bin": []byte("old upload")})
	b.Workflow = false
	if err := b.prepare(ctx); err != nil {
		t.Fatal(err)
	}
	b.Task = readTaskForTest(t, filepath.Join(b.Dir, "task.json"))
	plan, err := b.stageVerify(ctx, nil)
	if err == nil || plan == nil || len(plan.Missing) != 1 {
		t.Fatalf("legacy task did not enter read-only verification: %v %+v", err, plan)
	}
	f.Lock()
	if len(f.puts) != 0 {
		t.Error("legacy reprobe wrote to the cloud")
	}
	f.Unlock()
	if _, err = b.stageVerify(ctx, plan); err != nil {
		t.Fatal("legacy task did not resume after confirmation", err)
	}
}

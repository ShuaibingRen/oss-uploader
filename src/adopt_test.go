package main

import (
	"bytes"
	"context"
	"testing"
)

func TestAdoptDirectory(t *testing.T) {
	ctx := context.Background()
	files := map[string][]byte{"good.vsi": []byte("complete"), "nested/keep.ets": []byte("other complete"), "nested/broken.bin": []byte("expected bytes"), "nested/missing.vsi": []byte("new")}
	b, f := setup(t, files)
	f.putListOnly = true
	f.items[b.prefix()+"good.vsi"] = bytes.Clone(files["good.vsi"])
	f.items[b.prefix()+"nested/keep.ets"] = bytes.Clone(files["nested/keep.ets"])
	f.items[b.prefix()+"nested/broken.bin"] = []byte("x")
	f.items[b.prefix()+"remote-only.txt"] = []byte("must remain")
	f.items[b.prefix()+"../neighbor"] = []byte("untouched")

	if err := b.stageUpload(ctx); err != nil {
		t.Fatal(err)
	}
	b.Task = readTaskForTest(t, b.path("task.json"))
	plan, err := b.stageVerify(ctx, nil)
	if err == nil || plan == nil || plan.Matched != 2 || len(plan.Missing) != 1 ||
		len(plan.SizeMismatch) != 1 || len(plan.RemoteOnly) != 2 {
		t.Fatalf("wrong read-only preview: %v %+v", err, plan)
	}
	f.Lock()
	if len(f.puts) > 0 {
		t.Error("wrote before confirmation")
	}
	f.Unlock()

	// A second read-only check models reopening after cancelling the dialog.
	plan, err = b.stageVerify(ctx, nil)
	if err == nil || plan == nil {
		t.Fatalf("recheck unexpectedly passed: %v %+v", err, plan)
	}
	if _, err := b.stageVerify(ctx, plan); err != nil {
		t.Fatal(err)
	}
	f.Lock()
	defer f.Unlock()
	for name, v := range files {
		if !bytes.Equal(f.items[b.prefix()+name], v) {
			t.Error("incorrect contents", name)
		}
	}
	if !bytes.Equal(f.items[b.prefix()+"remote-only.txt"], []byte("must remain")) ||
		f.denied != 0 || len(f.puts) != 2 || f.puts[b.prefix()+b.manifestKey()] != 0 {
		t.Error("changed extras, read object, or submitted manifest", f.puts)
	}
}

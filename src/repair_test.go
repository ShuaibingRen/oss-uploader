package main

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"slices"
	"testing"
)

func TestHistoricalRepairWithMultipartAndReappearingObject(t *testing.T) {
	ctx := context.Background()
	large := bytes.Repeat([]byte("multipart"), 1<<20)
	b, f := setup(t, map[string][]byte{
		"nested/缺失.txt": []byte("original"), "片段.bin": large,
		"reappeared.txt": []byte("original reappeared"),
	})
	if err := b.run(ctx); err != nil {
		t.Fatal(err)
	}
	b.CLI = smallParts{b.CLI}
	savedReceipt, err := os.ReadFile(b.path("verified.json"))
	if err != nil {
		t.Fatal(err)
	}
	missing := []string{"nested/缺失.txt", "reappeared.txt", "片段.bin"}
	f.Lock()
	for _, name := range missing {
		delete(f.items, b.prefix()+name)
	}
	f.putListOnly = true
	f.Unlock()
	plan, err := b.stageVerify(ctx, nil)
	if err == nil || plan == nil || !slices.Equal(plan.Missing, missing) {
		t.Fatalf("unexpected read-only review: %v %+v", err, plan)
	}

	var commits []string
	f.Lock()
	wrong := []byte("different existing size")
	f.items[b.prefix()+"reappeared.txt"] = wrong
	f.checkObjectWrite = func(w http.ResponseWriter, r *http.Request, key string) bool {
		if !r.URL.Query().Has("uploads") {
			commits = append(commits, key)
		}
		if _, exists := f.items[key]; exists {
			t.Errorf("attempted to overwrite %s", key)
			http.Error(w, "already exists", http.StatusConflict)
			return false
		}
		return true
	}
	f.Unlock()
	after, err := b.stageVerify(ctx, plan)
	if err == nil || after == nil || !slices.Equal(after.SizeMismatch, []string{"reappeared.txt"}) || len(after.Missing) != 0 {
		t.Fatalf("unexpected post-repair review: %v %+v", err, after)
	}
	if receipt, err := os.ReadFile(b.path("verified.json")); err != nil || !bytes.Equal(receipt, savedReceipt) {
		t.Fatal("failed verification changed the prior receipt", err)
	}
	f.Lock()
	defer f.Unlock()
	if !bytes.Equal(f.items[b.prefix()+"片段.bin"], large) || !bytes.Equal(f.items[b.prefix()+"reappeared.txt"], wrong) ||
		!bytes.Equal(f.items[b.prefix()+"nested/缺失.txt"], []byte("original")) || f.denied != 0 || len(commits) != 2 {
		t.Fatalf("unexpected historical repair: denied %d, commits %v", f.denied, commits)
	}
}

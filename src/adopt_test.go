package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestAdoptDirectory(t *testing.T) {
	for _, engine := range []string{"1.7.19", "2.4.1"} {
		t.Run(engine, func(t *testing.T) {
			files := map[string][]byte{"good.vsi": []byte("complete"), "nested/keep.ets": []byte("other complete"), "nested/broken.bin": []byte("expected bytes"), "nested/missing.vsi": []byte("new")}
			b, f := setup(t, files)
			if engine == "1.7.19" {
				testV1Engine(t, b)
			}
			f.Lock()
			f.putListOnly = true
			f.items[b.prefix()+"good.vsi"] = bytes.Clone(files["good.vsi"])
			f.items[b.prefix()+"nested/keep.ets"] = bytes.Clone(files["nested/keep.ets"])
			f.items[b.prefix()+"nested/broken.bin"] = []byte("x")
			f.items[b.prefix()+"remote-only.txt"] = []byte("must remain")
			f.items[b.prefix()+"old-large-file-not-in-source.ets"] = []byte("must also remain")
			f.items[b.prefix()+"../neighbor"] = []byte("untouched")
			f.Unlock()
			previews := 0
			b.Approve = func(ctx context.Context, d Diff) bool {
				previews++
				if d.Matched != 2 || len(d.Missing) != 1 || len(d.SizeMismatch) != 1 || len(d.RemoteOnly) != 3 {
					t.Errorf("wrong preview %+v", d)
				}
				f.Lock()
				defer f.Unlock()
				if len(f.puts) > 0 {
					t.Fatal("wrote before approval")
				}
				return true
			}
			if err := b.run(context.Background()); err == nil || len(b.LastDiff.SizeMismatch) != 1 || b.LastDiff.SizeMismatch[0] != "nested/broken.bin" {
				t.Fatalf("expected a size mismatch after automatic upload: %v, %+v", err, b.LastDiff)
			}
			if err := b.replaceSizeMismatches(context.Background(), func(context.Context, []sizeDifference) []string {
				return []string{"nested/broken.bin"}
			}); err != nil {
				t.Fatal(err)
			}
			f.Lock()
			for name, v := range files {
				key := b.prefix() + name
				n := 1
				if name == "good.vsi" || name == "nested/keep.ets" {
					n = 0
				}
				if f.puts[key] != n || !bytes.Equal(f.items[key], v) {
					t.Error("incorrect transfer", name, f.puts[key])
				}
			}
			writes := 0
			for k := range f.puts {
				if !strings.HasSuffix(k, "/") {
					writes++
				}
			}
			if !bytes.Equal(f.items[b.prefix()+"remote-only.txt"], []byte("must remain")) || f.denied != 0 || writes != 2 {
				t.Error("changed extras, read object, or submitted manifest")
			}
			f.Unlock()
			if previews != 1 {
				t.Fatal(previews)
			}
			b.Task = readTaskForTest(t, b.path("task.json"))
			if !b.Adopt {
				t.Fatal("did not persist adoption")
			}
			b.Approve = func(context.Context, Diff) bool { t.Fatal("unexpected new adoption"); return false }
			if err := b.run(context.Background()); err != nil {
				t.Fatal(err)
			}
		})
	}
}
func TestAdoptDecline(t *testing.T) {
	b, f := setup(t, map[string][]byte{"data.vsi": []byte("hello")})
	f.Lock()
	f.items[b.prefix()+"data.vsi"] = []byte("x")
	f.Unlock()
	b.Approve = func(context.Context, Diff) bool { return false }
	if b.run(context.Background()) == nil {
		t.Fatal("decline accepted")
	}
	f.Lock()
	defer f.Unlock()
	if len(f.puts) != 0 || !bytes.Equal(f.items[b.prefix()+"data.vsi"], []byte("x")) {
		t.Fatal("wrote after decline")
	}
	data, err := os.ReadFile(b.path("task.json"))
	if err != nil {
		t.Fatal(err)
	}
	var task Task
	if json.Unmarshal(data, &task) != nil || task.Adopt {
		t.Fatal("persisted unapproved adoption")
	}
}
func TestAdoptAlreadyComplete(t *testing.T) {
	b, f := setup(t, map[string][]byte{"one.vsi": []byte("all done")})
	f.Lock()
	f.items[b.prefix()+"one.vsi"] = []byte("all done")
	f.Unlock()
	b.Approve = func(_ context.Context, d Diff) bool {
		return d.Matched == 1 && len(d.Missing) == 0 && len(d.SizeMismatch) == 0
	}
	if err := b.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.Lock()
	defer f.Unlock()
	if len(f.puts) != 0 {
		t.Fatal("complete directory was retransmitted")
	}
}
func TestAdoptQueryFailure(t *testing.T) {
	b, f := setup(t, map[string][]byte{"one.vsi": []byte("abc")})
	f.Lock()
	f.failQuery = true
	f.Unlock()
	b.Approve = func(context.Context, Diff) bool { t.Fatal("cannot preview a failed query"); return true }
	if b.run(context.Background()) == nil {
		t.Fatal("query error accepted")
	}
	f.Lock()
	defer f.Unlock()
	if len(f.puts) > 0 {
		t.Fatal("wrote after failed query")
	}
}

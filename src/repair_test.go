package main

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"slices"
	"testing"
)

func TestRepairMissingVerifiedBatch(t *testing.T) {
	for _, engine := range []string{"1.7.19", "2.4.1"} {
		t.Run(engine, func(t *testing.T) {
			ctx := context.Background()
			large := bytes.Repeat([]byte("multipart"), 1<<20)
			files := map[string][]byte{
				"nested/缺失.txt":     []byte("small missing"),
				"片段.bin":            large,
				"changed.bin":       []byte("original"),
				"reappeared.txt":    []byte("original reappeared"),
				"after-preview.txt": []byte("exists initially"),
			}
			b, f := setup(t, files)
			if err := b.run(ctx); err != nil {
				t.Fatal(err)
			}
			if engine == "1.7.19" {
				testV1Engine(t, b)
				b.V1 = smallV1Parts{b.V1}
			} else {
				b.CLI = smallParts{b.CLI}
			}
			missing := []string{"nested/缺失.txt", "reappeared.txt", "片段.bin"}
			f.Lock()
			for _, name := range missing {
				delete(f.items, b.prefix()+name)
			}
			wrong := []byte("different existing size")
			f.items[b.prefix()+"changed.bin"] = wrong
			f.putListOnly = true
			f.Unlock()
			// The original action stays read-only even if data disappeared.
			if err := b.run(ctx); err == nil || !slices.Equal(b.LastDiff.Missing, missing) {
				t.Fatalf("incorrect read-only result: %v, %+v", err, b.LastDiff)
			}

			before, err := os.ReadFile(b.path("verified.json"))
			if err != nil {
				t.Fatal(err)
			}
			if err := b.repairMissing(ctx, func(context.Context, Diff) bool { return false }); err == nil {
				t.Fatal("cancelled repair succeeded")
			}
			f.Lock()
			for _, name := range missing {
				if _, exists := f.items[b.prefix()+name]; exists {
					t.Fatalf("wrote %s before approval", name)
				}
			}

			var commits []string
			f.checkObjectWrite = func(w http.ResponseWriter, r *http.Request, key string) bool {
				if !r.URL.Query().Has("uploads") {
					commits = append(commits, key)
				}
				if engine == "1.7.19" && !r.URL.Query().Has("uploadId") && r.Header.Get("x-oss-forbid-overwrite") != "true" {
					t.Errorf("missing overwrite protection for %s %s", r.Method, key)
				}
				if _, exists := f.items[key]; exists {
					t.Errorf("attempted to overwrite %s", key)
					http.Error(w, "already exists", http.StatusConflict)
					return false
				}
				return true
			}
			f.Unlock()
			err = b.repairMissing(ctx, func(_ context.Context, diff Diff) bool {
				if !slices.Equal(diff.Missing, missing) || !slices.Equal(diff.SizeMismatch, []string{"changed.bin"}) {
					t.Errorf("incorrect preview %+v", diff)
				}
				f.Lock()
				f.items[b.prefix()+"reappeared.txt"] = wrong
				delete(f.items, b.prefix()+"after-preview.txt")
				f.Unlock()
				return true
			})
			if err == nil {
				t.Fatal("remaining differences were not reported")
			}
			if !slices.Equal(b.LastDiff.Missing, []string{"after-preview.txt"}) ||
				!slices.Equal(b.LastDiff.SizeMismatch, []string{"changed.bin", "reappeared.txt"}) {
				t.Fatalf("wrong final verification %+v (%v)", b.LastDiff, err)
			}
			if after, err := os.ReadFile(b.path("verified.json")); err != nil || !bytes.Equal(before, after) {
				t.Fatal("failed verification modified the earlier receipt", err)
			}
			f.Lock()
			for _, name := range []string{"nested/缺失.txt", "片段.bin"} {
				if !bytes.Equal(f.items[b.prefix()+name], files[name]) {
					t.Error("missing file not repaired", name)
				}
			}
			for _, name := range []string{"changed.bin", "reappeared.txt"} {
				if !bytes.Equal(f.items[b.prefix()+name], wrong) {
					t.Error("existing content changed", name)
				}
			}
			if f.denied != 0 || len(commits) != 2 {
				t.Fatalf("unexpected operations: denied %d, commits %v", f.denied, commits)
			}
			f.items[b.prefix()+"changed.bin"] = files["changed.bin"]
			f.items[b.prefix()+"reappeared.txt"] = files["reappeared.txt"]
			f.Unlock()
			if err := b.repairMissing(ctx, func(_ context.Context, diff Diff) bool {
				return slices.Equal(diff.Missing, []string{"after-preview.txt"}) && len(diff.SizeMismatch) == 0
			}); err != nil {
				t.Fatal("repair did not transition back to verified", err)
			}
			if len(b.LastDiff.Missing)+len(b.LastDiff.SizeMismatch) != 0 {
				t.Fatalf("successful recheck still has differences: %+v", b.LastDiff)
			}
		})
	}
}

func TestReplaceOnlySelectedUnchangedMismatches(t *testing.T) {
	for _, engine := range []string{"1.7.19", "2.4.1"} {
		t.Run(engine, func(t *testing.T) {
			ctx := context.Background()
			original := []byte("original content")
			files := map[string][]byte{
				"keep.bin": original, "nested/选中.bin": original, "changed.bin": original,
				"missing.bin": original, "match.bin": original,
			}
			b, f := setup(t, files)
			if engine == "1.7.19" {
				testV1Engine(t, b)
			}
			if err := b.run(ctx); err != nil {
				t.Fatal(err)
			}
			f.Lock()
			f.putListOnly = true
			for _, file := range []string{"keep.bin", "nested/选中.bin", "changed.bin"} {
				f.items[b.prefix()+file] = []byte("x")
			}
			delete(f.items, b.prefix()+"missing.bin")
			f.Unlock()
			if err := b.replaceSizeMismatches(ctx, func(context.Context, []sizeDifference) []string { return nil }); err == nil {
				t.Fatal("cancelled replacement succeeded")
			}
			f.Lock()
			if f.puts[b.prefix()+"nested/选中.bin"] != 1 {
				t.Error("replacement ran without selection")
			}
			f.Unlock()
			err := b.replaceSizeMismatches(ctx, func(_ context.Context, choices []sizeDifference) []string {
				if len(choices) != 3 {
					t.Errorf("unexpected choices: %+v", choices)
				}
				for _, row := range choices {
					if row.LocalBytes != int64(len(original)) || row.RemoteBytes != 1 {
						t.Errorf("unexpected preview byte counts: %+v", row)
					}
				}
				f.Lock()
				f.items[b.prefix()+"changed.bin"] = []byte("xx")
				f.Unlock()
				return []string{"nested/选中.bin", "changed.bin", "match.bin", "missing.bin"}
			})
			if err == nil {
				t.Fatal("remaining differences were not reported")
			}
			f.Lock()
			defer f.Unlock()
			if f.denied != 0 || f.puts[b.prefix()+"nested/选中.bin"] != 2 ||
				!bytes.Equal(f.items[b.prefix()+"nested/选中.bin"], original) {
				t.Fatal("selected mismatch not repaired", f.denied, f.puts)
			}
			for _, file := range []string{"keep.bin", "changed.bin", "missing.bin", "match.bin"} {
				if f.puts[b.prefix()+file] != 1 {
					t.Errorf("wrote outside the confirmed and current mismatch set: %s", file)
				}
			}
		})
	}
}

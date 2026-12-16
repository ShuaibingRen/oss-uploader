package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The mock server interrupts part 2. Wait for the native tool to commit its
// checkpoint first; receiving part 1 on the server does not mean the client's
// background checkpoint writer has finished, especially on Windows runners.
func cancelAfterSavedCheckpoint(t *testing.T, b *Batch, cancel context.CancelFunc) context.CancelFunc {
	return func() {
		defer cancel()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			ready := false
			_ = filepath.WalkDir(b.path("checkpoints"), func(path string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return nil
				}
				data, err := os.ReadFile(path)
				if err != nil {
					return nil
				}
				var checkpoint struct {
					Parts []struct {
						Chunk       struct{ Number int }
						IsCompleted bool
					}
					Data struct{ UploadInfo struct{ UploadID string } }
				}
				if json.Unmarshal(data, &checkpoint) != nil {
					return nil
				}
				for _, p := range checkpoint.Parts {
					if p.Chunk.Number == 1 && p.IsCompleted {
						ready = true
					}
				}
				if len(checkpoint.Parts) == 0 && checkpoint.Data.UploadInfo.UploadID != "" {
					ready = true
				}
				return nil
			})
			if ready {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Error("native checkpoint was not persisted before simulated interruption")
	}
}

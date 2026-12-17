package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Repair only the named files the user confirmed. Inspect the destination
// again after the confirmation because other operators can write to it.
func (b *Batch) repairMissing(ctx context.Context, approve func(context.Context, Diff) bool) error {
	if len(b.Files) == 0 {
		return errors.New("请先核验任务")
	}
	want, err := b.prepareUpload(ctx)
	if err != nil {
		return err
	}
	_, pending, err := b.verifyRemote(ctx, want)
	if err != nil {
		return err
	}
	if len(pending) == 0 {
		return b.markVerified()
	}
	preview := b.LastDiff
	if len(preview.Missing) == 0 {
		return b.repairDifferences()
	}
	if !approve(ctx, preview) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("已取消补传")
	}

	got, _, err := b.verifyRemote(ctx, want)
	if err != nil {
		return err
	}
	missing := make(map[string]bool, len(b.LastDiff.Missing))
	for _, file := range b.LastDiff.Missing {
		missing[file] = true
	}
	var approved []string
	for _, file := range preview.Missing {
		if missing[file] {
			approved = append(approved, file)
		}
	}
	if len(approved) == 0 {
		return b.repairDifferences()
	}
	// Restore the task's control object if the entire original prefix is gone.
	// This uses the original manifest, including for tasks from old versions.
	if len(got) == 0 && !b.Adopt {
		_, err = b.CLI.Run(ctx, "api", "put-object", "--bucket", b.bucketName(),
			"--key", b.prefix()+b.manifestKey(), "--metadata", "huabio-task="+b.ID,
			"--body", "file://"+b.path("manifest.csv"), "--forbid-overwrite", "--retry-times", "3")
		if err != nil {
			return fmt.Errorf("无法恢复批次清单 %w", err)
		}
		if err = save(b.path("manifest.accepted"), []byte(b.ID)); err != nil {
			return err
		}
	}
	b.Show("补传缺失文件", fmt.Sprintf("准备上传 %d 个已确认且仍缺失的文件", len(approved)))
	b.Log.record(entry{Event: "transfer", Total: len(approved)})
	uploadErr := b.uploadMissingFiles(ctx, approved)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if uploadErr != nil {
		b.Log.note("传输进程异常", uploadErr.Error())
	}
	if _, _, err = b.verifyRemote(ctx, want); err != nil {
		return err
	}
	if err = b.repairDifferences(); err != nil && uploadErr != nil {
		return fmt.Errorf("%v。%w", err, uploadErr)
	}
	return err
}

func (b *Batch) repairDifferences() error {
	if len(b.LastDiff.Missing) == 0 && len(b.LastDiff.SizeMismatch) == 0 {
		return b.markVerified()
	}
	return fmt.Errorf("仍缺失 %d 个、大小不同 %d 个。详情见 diff.json", len(b.LastDiff.Missing), len(b.LastDiff.SizeMismatch))
}

// Query the exact key with ListObjectsV2 so restricted upload accounts do not
// need GetObject. A prefix match can include siblings, which we ignore.
func (b *Batch) cloudFileExists(ctx context.Context, key string) (bool, error) {
	objects, err := b.listObjects(ctx, key)
	_, exists := objects[""]
	return exists, err
}

func (b *Batch) uploadMissingFiles(ctx context.Context, approved []string) error {
	if err := save(b.path("pending.txt"), []byte(strings.Join(approved, "\n")+"\n")); err != nil {
		return err
	}
	selected := make(map[string]bool, len(approved))
	for _, file := range approved {
		selected[file] = true
	}
	var failed error
	for _, entry := range b.Files {
		file := entry.Path
		if !selected[file] {
			continue
		}
		local := filepath.Join(b.Source, filepath.FromSlash(file))
		info, err := os.Lstat(local)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() != entry.Size || info.ModTime().UnixNano() != entry.Mtime {
			return fmt.Errorf("源文件已变化，请新建批次 %s", file)
		}
		key := b.prefix() + b.dataPrefix() + file
		exists, err := b.cloudFileExists(ctx, key)
		if err != nil {
			return err
		}
		if exists {
			continue
		}
		if b.V1 != nil {
			err = b.uploadV1(ctx, []string{file}, true)
		} else if entry.Size <= 8<<20 {
			// Keep API request bodies small. Large transfers use resumable cp.
			_, err = b.CLI.Run(ctx, "api", "put-object", "--bucket", b.bucketName(), "--key", key,
				"--body", "file://"+local, "--forbid-overwrite", "--retry-times", "3")
		} else {
			_, err = b.CLI.Run(ctx, "cp", local, "oss://"+b.bucketName()+"/"+key,
				"--force", "--parallel=8", "--checkpoint-dir", b.path("checkpoints"),
				"--output-dir", b.path("reports"), "--retry-times", "3")
		}
		if err != nil {
			failed = fmt.Errorf("%s · %w", file, err)
		}
	}
	return failed
}

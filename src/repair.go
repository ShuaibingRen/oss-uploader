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
	return b.verifyAfterRepair(ctx, want, b.uploadSelectedFiles(ctx, approved, nil))
}

func (b *Batch) verifyAfterRepair(ctx context.Context, want Inventory, uploadErr error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if uploadErr != nil {
		b.Log.note("传输进程异常", uploadErr.Error())
	}
	if _, _, err := b.verifyRemote(ctx, want); err != nil {
		return err
	}
	err := b.repairDifferences()
	if err != nil && uploadErr != nil {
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

// Present the current byte counts and replace only selected objects that still
// have the size originally shown. A later change requires another selection.
func (b *Batch) replaceSizeMismatches(ctx context.Context, selectFiles func(context.Context, []sizeDifference) []string) error {
	if len(b.Files) == 0 {
		return errors.New("请先核验任务")
	}
	want, err := b.prepareUpload(ctx)
	if err != nil {
		return err
	}
	if _, _, err := b.verifyRemote(ctx, want); err != nil {
		return err
	}
	if len(b.LastDiff.SizeDetails) == 0 {
		return b.repairDifferences()
	}
	shown := make(map[string]int64, len(b.LastDiff.SizeDetails))
	for _, diff := range b.LastDiff.SizeDetails {
		shown[diff.Path] = diff.RemoteBytes
	}
	selection := selectFiles(ctx, b.LastDiff.SizeDetails)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	expected := make(map[string]int64, len(selection))
	for _, file := range selection {
		if size, ok := shown[file]; ok {
			expected[file] = size
		}
	}
	if len(expected) == 0 {
		return errors.New("已取消重传")
	}
	got, _, err := b.verifyRemote(ctx, want)
	if err != nil {
		return err
	}
	var approved []string
	for _, file := range b.LastDiff.SizeMismatch {
		size, selected := expected[file]
		if selected && got[b.dataPrefix()+file].Size == size {
			approved = append(approved, file)
		}
	}
	if len(approved) == 0 {
		return b.repairDifferences()
	}
	b.Show("重传选中文件", fmt.Sprintf("准备替换 %d 个已确认的大小异常文件", len(approved)))
	b.Log.record(entry{Event: "transfer", Total: len(approved)})
	return b.verifyAfterRepair(ctx, want, b.uploadSelectedFiles(ctx, approved, expected))
}

// Query each exact key with ListObjectsV2 to avoid requiring GetObject.
func (b *Batch) uploadSelectedFiles(ctx context.Context, approved []string, replace map[string]int64) error {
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
		objects, err := b.listObjects(ctx, key)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		obj, exists := objects[""]
		createOnly := replace == nil
		if createOnly && exists {
			continue
		}
		if !createOnly && (!exists || obj.Size != replace[file]) {
			b.Show("跳过已变化的对象", file)
			continue
		}
		dest := "oss://" + b.bucketName() + "/" + key
		if b.V1 != nil {
			err = b.copyV1(ctx, local, dest, false, createOnly)
		} else if createOnly && entry.Size <= 8<<20 {
			// Keep API request bodies small. Large transfers use resumable cp.
			_, err = b.CLI.Run(ctx, "api", "put-object", "--bucket", b.bucketName(), "--key", key,
				"--body", "file://"+local, "--forbid-overwrite", "--retry-times", "3")
		} else {
			_, err = b.CLI.Run(ctx, "cp", local, dest, "--force", "--parallel=8",
				"--checkpoint-dir", b.path("checkpoints"), "--output-dir", b.path("reports"), "--retry-times", "3")
		}
		if err != nil {
			failed = fmt.Errorf("%s · %w", file, err)
		}
	}
	return failed
}

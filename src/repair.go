package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type repairPlan struct {
	Diff
	// A nil value records an absent object. A replacement must still match
	// the exact object identity seen in the verification shown to the user.
	Files map[string]*Object
}

func (b *Batch) planRepair(got Inventory) repairPlan {
	plan := repairPlan{Diff: b.LastDiff, Files: make(map[string]*Object)}
	for _, path := range plan.Missing {
		plan.Files[path] = nil
	}
	for _, path := range plan.SizeMismatch {
		obj := got[b.dataPrefix()+path]
		plan.Files[path] = &obj
	}
	return plan
}

func unchangedRepair(current, approved map[string]*Object) map[string]*Object {
	selected := make(map[string]*Object)
	for name, before := range approved {
		now, exists := current[name]
		if exists && (before == nil && now == nil ||
			before != nil && now != nil && before.identified() && *before == *now) {
			selected[name] = now
		}
	}
	return selected
}

func (b *Batch) repairFiles(ctx context.Context, selected map[string]*Object) ([]string, error) {
	var written []string
	var failure error
	for _, file := range b.Files {
		before, approved := selected[file.Path]
		if !approved {
			continue
		}
		local := filepath.Join(b.Source, filepath.FromSlash(file.Path))
		info, err := os.Lstat(local)
		if err != nil {
			return written, err
		}
		if !info.Mode().IsRegular() || info.Size() != file.Size || info.ModTime().UnixNano() != file.Mtime {
			return written, fmt.Errorf("源文件已变化，请新建批次 %s", file.Path)
		}
		key := b.prefix() + b.dataPrefix() + file.Path
		objects, err := b.listObjects(ctx, key)
		if err != nil {
			return written, err
		}
		if err = ctx.Err(); err != nil {
			return written, err
		}
		now, exists := objects[""]
		if (before == nil && exists) || (before != nil && (!exists || *before != now)) {
			b.Show("跳过已变化的对象", file.Path)
			continue
		}
		dest := "oss://" + b.bucketName() + "/" + key
		err = b.copyData(ctx, local, dest, "--force", "--parallel=8", "--retry-times", "3")
		if errors.Is(err, errTransferCRC) {
			return written, fmt.Errorf("%s · %w", file.Path, err)
		}
		if err != nil {
			failure = fmt.Errorf("%s · %w", file.Path, err)
		} else {
			written = append(written, file.Path)
		}
	}
	return written, failure
}

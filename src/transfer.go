package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

type Diff struct {
	Missing, SizeMismatch, RemoteOnly []string
	Matched                           int
	SizeDetails                       []sizeDifference `json:",omitempty"`
}

type sizeDifference struct {
	Path                    string
	LocalBytes, RemoteBytes int64
}

func (b *Batch) compare(got, want Inventory) Diff {
	var report Diff
	for _, f := range b.Files {
		key := b.dataPrefix() + f.Path
		have, ok := got[key]
		switch {
		case !ok:
			report.Missing = append(report.Missing, f.Path)
		case have.Size != want[key].Size:
			report.SizeMismatch = append(report.SizeMismatch, f.Path)
			report.SizeDetails = append(report.SizeDetails, sizeDifference{Path: f.Path, LocalBytes: want[key].Size, RemoteBytes: have.Size})
		default:
			report.Matched++
		}
	}
	for key := range got {
		if _, ok := want[key]; !ok {
			report.RemoteOnly = append(report.RemoteOnly, key)
		}
	}
	sort.Strings(report.RemoteOnly)
	return report
}
func (b *Batch) pause(ctx context.Context, n int, reason string) error {
	d := b.Wait << n
	b.Show("等待重试", fmt.Sprintf("%s · %s 后重试", reason, d))
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (b *Batch) check(ctx context.Context, want Inventory) (Inventory, error) {
	return b.checkInventory(ctx, func(ctx context.Context) (Inventory, error) { return b.inspect(ctx, want) })
}

func (b *Batch) checkInventory(ctx context.Context, list func(context.Context) (Inventory, error)) (Inventory, error) {
	for n := 0; ; n++ {
		b.Show("核对 OSS 路径和字节数", b.uri())
		got, err := list(ctx)
		if err == nil || ctx.Err() != nil || n >= 3 {
			return got, err
		}
		if err = b.pause(ctx, n, err.Error()); err != nil {
			return nil, err
		}
	}
}

func (b *Batch) upload(ctx context.Context, pending []string) error {
	if len(pending) == 0 {
		return errors.New("空补传清单")
	}
	list := b.path("pending.txt")
	if err := save(list, []byte(strings.Join(pending, "\n")+"\n")); err != nil {
		return err
	}
	return b.copyData(ctx, b.Source, b.target(), "-r", "--force", "-j", "5",
		"--parallel=8", "--files-from-raw", list, "--retry-times", "5")
}

func (b *Batch) prepareUpload(ctx context.Context) (Inventory, error) {
	if err := b.prepare(ctx); err != nil {
		return nil, err
	}
	want, err := b.manifest(ctx)
	if err != nil {
		return nil, err
	}
	for _, dir := range []string{"checkpoints", "reports"} {
		if err = os.MkdirAll(b.path(dir), 0700); err != nil {
			return nil, err
		}
	}
	return want, nil
}

func (b *Batch) recordVerification(ctx context.Context, got, want Inventory) error {
	if err := b.stable(ctx); err != nil {
		return err
	}
	report := b.compare(got, want)
	b.Log.record(entry{Event: "diff", Matched: report.Matched, Total: len(b.Files), Missing: len(report.Missing), WrongSize: len(report.SizeMismatch)})
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if err = save(b.path("diff.json"), data); err != nil {
		return err
	}
	b.LastDiff = report
	return nil
}

func (b *Batch) markVerified() error {
	receipt, err := json.MarshalIndent(struct {
		VerifiedUTC  time.Time
		Destination  string
		Files        int
		Verification string
	}{time.Now().UTC(), b.target(), len(b.Files), "relative-path-and-byte-size"}, "", "  ")
	if err != nil {
		return err
	}
	if err = save(b.path("pending.txt"), nil); err != nil {
		return err
	}
	return save(b.path("verified.json"), receipt)
}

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

func (b *Batch) compare(got, want Inventory) (Diff, []string) {
	var report Diff
	var pending []string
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
			continue
		}
		pending = append(pending, f.Path)
	}
	for key := range got {
		if _, ok := want[key]; !ok {
			report.RemoteOnly = append(report.RemoteOnly, key)
		}
	}
	sort.Strings(report.RemoteOnly)
	return report, pending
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
	for n := 0; ; n++ {
		b.Show("核对 OSS 路径和字节数", b.uri())
		got, err := b.inspect(ctx, want)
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
	if b.V1 != nil {
		return b.uploadV1(ctx, pending)
	}
	args := []string{"cp", b.Source, b.target(), "-r", "--force", "-j", "5", "--parallel=8",
		"--files-from-raw", list, "--checkpoint-dir", b.path("checkpoints"),
		"--output-dir", b.path("reports"), "--retry-times", "5"}
	// The plan already excludes equal-size objects. Do not issue HEAD requests via -u.
	_, err := b.CLI.Run(ctx, args...)
	return err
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

func (b *Batch) verifyRemote(ctx context.Context, want Inventory) (Inventory, []string, error) {
	b.LastDiff = Diff{}
	got, err := b.check(ctx, want)
	if err != nil {
		return nil, nil, err
	}
	if err = b.stable(ctx); err != nil {
		return nil, nil, err
	}
	report, pending := b.compare(got, want)
	b.Log.record(entry{Event: "diff", Matched: report.Matched, Total: len(b.Files), Missing: len(report.Missing), WrongSize: len(report.SizeMismatch)})
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return nil, nil, err
	}
	if err = save(b.path("diff.json"), data); err != nil {
		return nil, nil, err
	}
	b.LastDiff = report
	return got, pending, nil
}

func (b *Batch) markVerified() error {
	receipt, err := json.MarshalIndent(struct {
		VerifiedUTC  time.Time
		Destination  string
		Files        int
		Verification string
	}{time.Now().UTC(), b.uri(), len(b.Files), "relative-path-and-byte-size"}, "", "  ")
	if err != nil {
		return err
	}
	if err = save(b.path("pending.txt"), nil); err != nil {
		return err
	}
	return save(b.path("verified.json"), receipt)
}

func (b *Batch) run(ctx context.Context) error {
	want, err := b.prepareUpload(ctx)
	if err != nil {
		return err
	}
	// A verified batch is read-only on subsequent checks.
	_, err = os.Stat(b.path("verified.json"))
	sealed := err == nil
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	_, err = os.Stat(b.path("manifest.accepted"))
	acknowledged := err == nil
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	// Before any remote write, inspect an existing manually uploaded directory.
	if !b.Adopt && !sealed {
		got, e := b.list(ctx)
		if e != nil {
			return fmt.Errorf("无法读取接收目录，请核实配置或稍后继续 %w", e)
		}
		foreign := false
		for key := range got {
			if _, ok := want[key]; !ok {
				foreign = true
				break
			}
		}
		_, ours := got[b.manifestKey()]
		if len(got) > 0 && (!ours || foreign) {
			report, _ := b.compare(got, want)
			data, _ := json.MarshalIndent(report, "", "  ")
			if e = save(b.path("diff.json"), data); e != nil {
				return e
			}
			if b.Approve == nil || !b.Approve(ctx, report) {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return errors.New("未确认接管已有目录，云端未写入")
			}
			if e = b.stable(ctx); e != nil {
				return e
			}
			b.Adopt = true
			data, e = json.Marshal(b.Task)
			if e != nil {
				return e
			}
			if e = save(b.path("task.json"), data); e != nil {
				return e
			}
		}
	}
	var lastError error
	attempts, manifests := 0, 0
	for {
		got, pending, err := b.verifyRemote(ctx, want)
		if err != nil {
			return err
		}
		report := b.LastDiff
		if len(pending) == 0 {
			return b.markVerified()
		}
		if sealed {
			return fmt.Errorf("只读复核发现缺失 %d 个、大小不同 %d 个。详情见 diff.json", len(report.Missing), len(report.SizeMismatch))
		}
		if len(got) == 0 && !b.Adopt {
			if acknowledged || attempts > 0 {
				return errors.New("已上传的清单消失，停止写入")
			}
			if manifests >= 4 {
				return fmt.Errorf("清单提交失败，请核查授权和连接 (%v)", lastError)
			}
			if manifests > 0 {
				if err = b.pause(ctx, manifests-1, "清单未到达"); err != nil {
					return err
				}
			}
			b.Show("提交批次清单", fmt.Sprintf("%d 个文件", len(b.Files)))
			_, lastError = b.CLI.Run(ctx, "api", "put-object", "--bucket", b.bucketName(), "--key", b.prefix()+b.manifestKey(), "--metadata", "huabio-task="+b.ID, "--body", "file://"+b.path("manifest.csv"), "--forbid-overwrite", "--retry-times", "5")
			if ctx.Err() != nil {
				return ctx.Err()
			}
			manifests++
			continue
		}
		if !acknowledged && !b.Adopt {
			if err = save(b.path("manifest.accepted"), []byte(b.ID)); err != nil {
				return err
			}
			acknowledged = true
		}
		if len(report.Missing) == 0 {
			return b.repairDifferences()
		}
		summary := fmt.Sprintf("已核对 %d / %d，缺失 %d，大小异常 %d", report.Matched, len(b.Files), len(report.Missing), len(report.SizeMismatch))
		if attempts >= 4 {
			if lastError != nil {
				return fmt.Errorf("%s，%w", summary, lastError)
			}
			return errors.New(summary + "，请检查报告并继续")
		}
		if attempts > 0 {
			if lastError != nil {
				summary += " · " + lastError.Error()
			}
			if err = b.pause(ctx, attempts-1, summary); err != nil {
				return err
			}
			if err = b.stable(ctx); err != nil {
				return err
			}
		}
		attempts++
		b.Show(fmt.Sprintf("传输第 %d / 4 轮", attempts), summary)
		b.Log.record(entry{Event: "transfer", Round: attempts, Total: len(report.Missing)})
		lastError = b.upload(ctx, report.Missing)
		if lastError != nil && ctx.Err() == nil {
			b.Log.note("传输进程异常", lastError.Error())
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Even a failed cp can have completed some files. Reconcile before every retry.
	}
}

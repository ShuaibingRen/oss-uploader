package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const automaticRepairs = 2
const uploadAttempts = 4

type uploadStage struct {
	Complete bool
	Existing bool
	// Record only size anomalies observed immediately after a successful
	// transfer into the reserved prefix. Do not claim preexisting objects.
	Written Inventory
}

func loadUploadStage(dir string) (uploadStage, error) {
	var stage uploadStage
	data, err := os.ReadFile(filepath.Join(dir, "upload-stage.json"))
	if os.IsNotExist(err) {
		return stage, nil
	}
	if err != nil {
		return stage, err
	}
	err = json.Unmarshal(data, &stage)
	return stage, err
}

func (b *Batch) saveUploadStage(stage uploadStage) error {
	data, err := json.Marshal(stage)
	if err != nil {
		return err
	}
	return save(b.path("upload-stage.json"), data)
}

func (b *Batch) verificationMode() (ready, readOnly bool, err error) {
	if !b.Workflow || b.Adopt {
		return len(b.Files) > 0, true, nil
	}
	if _, err := os.Stat(b.path("verified.json")); err == nil {
		return true, true, nil
	} else if !os.IsNotExist(err) {
		return false, false, err
	}
	stage, err := loadUploadStage(b.Dir)
	return stage.Complete, stage.Existing, err
}

func (b *Batch) reservePrefix(ctx context.Context, want, got Inventory) (Inventory, error) {
	if len(got) == 0 {
		b.Show("提交批次清单", fmt.Sprintf("%d 个文件", len(b.Files)))
		if err := b.putManifest(ctx); err != nil {
			return nil, err
		}
	}
	return b.check(ctx, want)
}

func (b *Batch) putManifest(ctx context.Context) error {
	_, err := b.CLI.Run(ctx, "api", "put-object", "--bucket", b.bucketName(),
		"--key", b.prefix()+b.manifestKey(), "--metadata", "huabio-task="+b.ID,
		"--body", "file://"+b.path("manifest.csv"), "--forbid-overwrite", "--retry-times", "5")
	return err
}

func (b *Batch) crcStatus() error {
	if _, err := os.Stat(b.path("crc-failed")); err == nil {
		return fmt.Errorf("%w。请检查报告，并使用新的目标后缀新建任务", errTransferCRC)
	} else if !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (b *Batch) stopOnCRC(err error) error {
	if errors.Is(err, errTransferCRC) {
		if saveErr := save(b.path("crc-failed"), []byte(err.Error())); saveErr != nil {
			return errors.Join(err, saveErr)
		}
	}
	return err
}

// Upload only missing files. An existing prefix that does not have this
// task's control object takes the read-only route before any repair.
func (b *Batch) stageUpload(ctx context.Context) error {
	if err := b.crcStatus(); err != nil {
		return err
	}
	want, err := b.prepareUpload(ctx)
	if err != nil {
		return err
	}
	stage, err := loadUploadStage(b.Dir)
	if err != nil || stage.Complete {
		return err
	}
	got, err := b.checkInventory(ctx, b.list)
	if err != nil {
		return err
	}
	if len(got) > 0 && !managedPrefix(b, want, got) {
		return b.saveUploadStage(uploadStage{Complete: true, Existing: true})
	}
	got, err = b.reservePrefix(ctx, want, got)
	if err != nil {
		return err
	}
	if !managedPrefix(b, want, got) {
		return errors.New("未找到本批次清单，请重试上传")
	}
	for attempt := 0; attempt < uploadAttempts; attempt++ {
		report := b.compare(got, want)
		if len(report.Missing) == 0 {
			break
		}
		if attempt > 0 {
			if err := b.pause(ctx, attempt-1, "继续上传仍缺失的文件"); err != nil {
				return err
			}
			got, err = b.check(ctx, want)
			if err != nil {
				return err
			}
			if !managedPrefix(b, want, got) {
				return errors.New("批次清单已变化，请复核目标目录")
			}
			report = b.compare(got, want)
			if len(report.Missing) == 0 {
				break
			}
		}
		if err := b.stable(ctx); err != nil {
			return err
		}
		b.Show("执行上传", fmt.Sprintf("第 %d 轮，上传 %d 个缺失文件，传输时校验 CRC64", attempt+1, len(report.Missing)))
		b.Log.record(entry{Event: "transfer", Round: attempt + 1, Total: len(report.Missing)})
		transferErr := b.stopOnCRC(b.upload(ctx, report.Missing))
		if errors.Is(transferErr, errTransferCRC) {
			return transferErr
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		got, err = b.check(ctx, want)
		if err != nil {
			return err
		}
		if transferErr == nil {
			stage.Written = make(Inventory)
			b.rememberAnomalies(stage.Written, got, want, report.Missing)
			break
		}
		b.Log.note("传输进程异常", transferErr.Error())
		if attempt+1 == uploadAttempts {
			latest := b.compare(got, want)
			if len(latest.Missing) > 0 {
				return fmt.Errorf("仍缺失 %d 个文件。%w", len(latest.Missing), transferErr)
			}
		}
	}
	stage.Complete = true
	return b.saveUploadStage(stage)
}

func managedPrefix(b *Batch, want, got Inventory) bool {
	control, found := got[b.manifestKey()]
	if !found || control.Size != want[b.manifestKey()].Size {
		return false
	}
	for key := range got {
		if _, ok := want[key]; !ok {
			return false
		}
	}
	return true
}

func (b *Batch) rememberAnomalies(written, got, want Inventory, names []string) {
	for _, name := range names {
		key := b.dataPrefix() + name
		delete(written, key)
		if obj := got[key]; obj.identified() && obj.Size != want[key].Size {
			written[key] = obj
		}
	}
}

func (obj Object) identified() bool { return obj.ETag != "" && obj.LastModified != "" }

func (b *Batch) workflowCheck(ctx context.Context, want Inventory) (Inventory, error) {
	b.LastDiff = Diff{}
	got, err := b.checkInventory(ctx, b.list)
	if err != nil {
		return nil, err
	}
	err = b.recordVerification(ctx, got, want)
	return got, err
}

// A repair plan is only offered after a fresh comparison. A supplied plan
// authorizes writes only to the objects described in that comparison.
func (b *Batch) stageVerify(ctx context.Context, approved *repairPlan) (approvable *repairPlan, err error) {
	if err = b.crcStatus(); err != nil {
		return nil, err
	}
	ready, readOnly, err := b.verificationMode()
	if err != nil {
		return nil, err
	}
	if !ready {
		return nil, errors.New("请先完成上传步骤")
	}
	want, err := b.prepareUpload(ctx)
	if err != nil {
		return nil, err
	}
	stage, err := loadUploadStage(b.Dir)
	if err != nil {
		return nil, err
	}
	got, err := b.workflowCheck(ctx, want)
	if err != nil {
		return nil, err
	}

	var transferErr error
	for round := 0; ; round++ {
		plan := b.planRepair(got)
		if len(plan.Files) == 0 {
			return nil, b.markVerified()
		}
		var selected map[string]*Object
		switch {
		case approved != nil && round == 0:
			selected = unchangedRepair(plan.Files, approved.Files)
		case approved == nil && !readOnly && round < automaticRepairs && managedPrefix(b, want, got):
			selected = make(map[string]*Object)
			for path, previous := range plan.Files {
				if previous == nil || previous.identified() && *previous == stage.Written[b.dataPrefix()+path] {
					selected[path] = previous
				}
			}
		}
		if len(selected) == 0 {
			err := fmt.Errorf("缺失 %d 个，大小异常 %d 个。请查看差异。", len(plan.Missing), len(plan.SizeMismatch))
			if transferErr != nil {
				err = fmt.Errorf("%v %w", err, transferErr)
			}
			return &plan, err
		}
		if approved != nil && !stage.Existing && !b.Adopt && len(got) == 0 {
			if err := b.putManifest(ctx); err != nil {
				return &plan, fmt.Errorf("无法恢复批次清单：%w", err)
			}
		}
		b.Show("补传 / 重传", fmt.Sprintf("修复 %d 个文件，完成后自动复核", len(selected)))
		b.Log.record(entry{Event: "transfer", Round: round + 1, Total: len(selected)})
		var written []string
		written, transferErr = b.repairFiles(ctx, selected)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(transferErr, errTransferCRC) {
			return nil, b.stopOnCRC(transferErr)
		}
		if transferErr != nil {
			b.Log.note("传输进程异常", transferErr.Error())
		}
		got, err = b.workflowCheck(ctx, want)
		if err != nil {
			return nil, err
		}
		if !readOnly && approved == nil && len(written) > 0 {
			if stage.Written == nil {
				stage.Written = make(Inventory)
			}
			b.rememberAnomalies(stage.Written, got, want, written)
			if err = b.saveUploadStage(stage); err != nil {
				return nil, err
			}
		}
	}
}

type acceptance struct {
	TaskID, Destination, Time string
	Files, RemoteOnly         int
}

func (a acceptance) text() string {
	lines := []string{"OSS 批次待验收", "任务编号  " + a.TaskID, "OSS 路径  " + a.Destination,
		fmt.Sprintf("复核结果  %d 个文件的相对路径和字节数一致", a.Files), "复核时间  " + a.Time}
	if a.RemoteOnly > 0 {
		lines = append(lines, fmt.Sprintf("仅云端存在  %d 个对象，已保留", a.RemoteOnly))
	}
	return strings.Join(lines, "\r\n")
}

func (b *Batch) acceptance() acceptance {
	return acceptance{b.ID, b.target(), time.Now().Format("2006-01-02 15:04:05 MST"), len(b.Files), len(b.LastDiff.RemoteOnly)}
}

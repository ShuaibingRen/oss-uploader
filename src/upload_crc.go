package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var errTransferCRC = errors.New("上传数据的 CRC64 校验失败，请查看任务目录中的报告")
var crcMismatch = regexp.MustCompile(`(?i)crc is inconsistent, client|crc64 mismatch`)

// ossutil 2.4.1 cp checks the CRC returned by OSS while streaming data.
// Batch failures can appear only in an error report, so use a fresh report
// folder for this invocation and inspect it before relying on size checks.
func (b *Batch) copyData(ctx context.Context, source, destination string, options ...string) error {
	reports := b.path("reports")
	if err := os.MkdirAll(reports, 0700); err != nil {
		return err
	}
	output, err := os.MkdirTemp(reports, "upload-")
	if err != nil {
		return err
	}
	defer os.Remove(output) // Retain the directory when ossutil wrote reports.
	args := []string{"cp", source, destination, "--checkpoint-dir", b.path("checkpoints"), "--output-dir", output}
	_, err = b.CLI.Run(ctx, append(args, options...)...)
	if err != nil && ctx.Err() == nil && reportContainsCRCFailure(output) {
		return fmt.Errorf("%w (%v)", errTransferCRC, err)
	}
	return err
}

func reportContainsCRCFailure(dir string) bool {
	files, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range files {
		if !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".report") {
			continue
		}
		in, err := os.Open(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		scan := bufio.NewScanner(in)
		for scan.Scan() {
			if crcMismatch.Match(scan.Bytes()) {
				in.Close()
				return true
			}
		}
		in.Close()
	}
	return false
}

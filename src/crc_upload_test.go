package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"
)

func TestUploadRejectsBadCRC(t *testing.T) {
	for _, multipart := range []bool{false, true} {
		name := "single request"
		if multipart {
			name = "multipart"
		}
		t.Run(name, func(t *testing.T) {
			b, f := setup(t, map[string][]byte{"probe.bin": bytes.Repeat([]byte("CRC check"), 1<<19)})
			if multipart {
				b.CLI = smallParts{b.CLI}
			}
			f.Lock()
			f.badCRC = true
			f.Unlock()
			if err := b.run(context.Background()); !errors.Is(err, errTransferCRC) {
				t.Fatalf("wrong OSS checksum must fail the upload: %v", err)
			}
			if _, err := os.Stat(b.path("verified.json")); !os.IsNotExist(err) {
				t.Fatal("batch was marked verified despite the CRC mismatch")
			}
		})
	}
}

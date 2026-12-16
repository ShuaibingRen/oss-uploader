package main

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiagnosticBundle(t *testing.T) {
	base := filepath.Join(t.TempDir(), "tasks")
	task, err := newTask(filepath.Join(t.TempDir(), "images"), "")
	if err != nil {
		t.Fatal(err)
	}
	j, err := openJournal(logPath(base, task.ID))
	if err != nil {
		t.Fatal(err)
	}
	j.note("传输进程异常", "AccessDenied for sample-a.vsi, RequestId=request-123")
	j.file.Close()
	native := ossutilLogDir(base, task.ID)
	reports := filepath.Join(base, task.ID, "reports")
	for _, path := range []string{native, reports} {
		if err = os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	text := "Authorization: OSS4-HMAC-SHA256 Credential=LTAIUNKNOWN,Signature=abcdef\n" +
		"x-oss-security-token: token-original\n" +
		"GET /sample-a.vsi?OSSAccessKeyId=LTAIUNKNOWN&Signature=abcdef&x-oss-security-token=token-original\n" +
		`{"AccessKeySecret":"old-secret","AccessKeyId":"LTAIUNKNOWN","RequestId":"request-123"}` + "\n" +
		"<AccessKeySecret>old-secret</AccessKeySecret><RequestId>request-123</RequestId>\n" +
		"exact-current-secret current%2Btoken%2Fencoded RequestId=request-123 status=403\n"
	if err = os.WriteFile(filepath.Join(native, "ossutil.log"), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(reports, "upload.report"), []byte("sample-a.vsi RequestId=request-123 AccessKeySecret=old-secret"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(reports, "account.dat"), []byte("must-not-upload"), 0600); err != nil {
		t.Fatal(err)
	}
	bundle := filepath.Join(t.TempDir(), "bundle.zip")
	if err = diagnosticBundle(context.Background(), bundle, base, task.ID, logRedactor{[]string{"exact-current-secret", "current+token/encoded"}}); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.OpenReader(bundle)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	var all []byte
	names := map[string]bool{}
	for _, file := range archive.File {
		reader, e := file.Open()
		if e != nil {
			t.Fatal(e)
		}
		data, e := io.ReadAll(reader)
		reader.Close()
		if e != nil {
			t.Fatal(e)
		}
		names[file.Name] = true
		all = append(all, data...)
	}
	for _, name := range []string{"gui/events.jsonl", "ossutil/ossutil.log", "reports/upload.report", "bundle.json"} {
		if !names[name] {
			t.Fatal("missing log", name)
		}
	}
	for _, secret := range []string{"LTAIUNKNOWN", "abcdef", "token-original", "old-secret", "exact-current-secret", "current%2Btoken%2Fencoded", "must-not-upload"} {
		if bytes.Contains(all, []byte(secret)) {
			t.Fatal("unredacted token", secret)
		}
	}
	if !bytes.Contains(all, []byte("request-123")) || !bytes.Contains(all, []byte("sample-a.vsi")) {
		t.Fatal("lost diagnostic context")
	}
}
func TestNativeOssutilLogging(t *testing.T) {
	for _, engine := range []string{"1.7.19", "2.4.1"} {
		for _, level := range []string{"info", "debug"} {
			t.Run(engine+"/"+level, func(t *testing.T) {
				b, _ := setup(t, map[string][]byte{"payload.ets": []byte("PRIVATE_EXPERIMENTAL_IMAGE_BYTES_0123456789")})
				base := filepath.Join(t.TempDir(), "tasks")
				b.Dir = filepath.Join(base, b.ID)
				root := ossutilLogDir(base, b.ID)
				c := b.CLI.(CLI)
				c.LogDir = root
				c.LogLevel = level
				b.CLI = c
				if engine == "1.7.19" {
					testV1Engine(t, b)
					c = b.V1.(CLI)
					c.LogDir = root
					c.LogLevel = level
					c.NativeV1 = true
					b.V1 = c
				}
				if err := b.run(context.Background()); err != nil {
					t.Fatal(err)
				}
				var natives, stdout, commands int
				var engineLogs int
				if err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
					if err != nil {
						return err
					}
					if d.IsDir() {
						return nil
					}
					data, err := os.ReadFile(path)
					if err != nil {
						return err
					}
					if filepath.Base(path) == "stdout.log" {
						stdout++
					}
					if filepath.Base(path) == "command.json" {
						commands++
						if bytes.Contains(data, []byte(engine)) {
							if native, e := os.ReadFile(filepath.Join(filepath.Dir(path), "ossutil.log")); e == nil && len(native) > 0 {
								engineLogs++
							}
						}
						if !bytes.Contains(data, []byte(level)) {
							t.Error("wrong log level")
						}
					}
					if strings.HasPrefix(filepath.Base(path), "ossutil.log") {
						natives++
						if bytes.Contains(data, []byte("PRIVATE_EXPERIMENTAL_IMAGE_BYTES_0123456789")) {
							t.Fatal("native log contains experiment payload")
						}
					}
					return nil
				}); err != nil {
					t.Fatal(err)
				}
				if natives == 0 || stdout == 0 || commands == 0 || engineLogs == 0 {
					t.Fatalf("missing logs %d %d %d", natives, stdout, commands)
				}
			})
		}
	}
}
func TestLogLevelDefaults(t *testing.T) {
	if (Account{}).loggingLevel() != "info" || (Account{LogLevel: "debug"}).loggingLevel() != "debug" {
		t.Fatal("invalid logging defaults")
	}
	a := Account{AccessKeyID: "fake", Secret: "fake", Region: "cn-shanghai", LogLevel: "off"}
	if a.validate() == nil {
		t.Fatal("unrecognized log level accepted")
	}
}

func TestLoggedCheckpointV1(t *testing.T) {
	b, f := setup(t, map[string][]byte{"video.ets": bytes.Repeat([]byte("test"), 1<<20)})
	testV1Engine(t, b)
	c := b.V1.(CLI)
	c.LogDir = filepath.Join(t.TempDir(), "ossutil")
	c.LogLevel = "debug"
	c.NativeV1 = true
	b.V1 = smallV1Parts{c}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.Lock()
	f.stop = cancelAfterSavedCheckpoint(t, b, cancel)
	f.Unlock()
	if err := b.run(ctx); err != context.Canceled {
		t.Fatal(err)
	}
	if err := b.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.Lock()
	defer f.Unlock()
	if f.counts[1] != 1 || f.counts[2] != 2 {
		t.Fatal("native logging broke checkpoint reuse", f.counts)
	}
}

func TestFailedUploadDiagnosticZip(t *testing.T) {
	b, f := setup(t, map[string][]byte{"denied.vsi": []byte("image")})
	base := filepath.Join(t.TempDir(), "tasks")
	b.Dir = filepath.Join(base, b.ID)
	j, err := openJournal(logPath(base, b.ID))
	if err != nil {
		t.Fatal(err)
	}
	b.Log = j
	b.Show = j.note
	c := b.CLI.(CLI)
	c.LogDir = ossutilLogDir(base, b.ID)
	c.LogLevel = "debug"
	b.CLI = c
	testV1Engine(t, b)
	v1 := b.V1.(CLI)
	v1.LogDir = c.LogDir
	v1.LogLevel = "debug"
	v1.NativeV1 = true
	b.V1 = v1
	f.Lock()
	f.failDataUploads = true
	f.Unlock()
	err = b.run(context.Background())
	if err == nil {
		t.Fatal("expected upload failure")
	}
	j.note("未通过核验", err.Error())
	j.file.Close()
	location, err := sendLog(context.Background(), c, base, b.ID, b.Task)
	if err != nil {
		t.Fatal(err)
	}
	f.Lock()
	data := f.items[strings.TrimPrefix(location, "oss://"+bucket+"/")]
	f.Unlock()
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var files, native int
	var all []byte
	for _, file := range archive.File {
		r, e := file.Open()
		if e != nil {
			t.Fatal(e)
		}
		body, e := io.ReadAll(r)
		r.Close()
		if e != nil {
			t.Fatal(e)
		}
		files++
		all = append(all, body...)
		if strings.HasPrefix(file.Name, "ossutil/") {
			native++
		}
	}
	if files < 4 || native == 0 || !bytes.Contains(all, []byte("mock-request-diagnostics")) || !bytes.Contains(all, []byte("AccessDenied")) {
		t.Fatal("lost upload failure details")
	}
	if bytes.Contains(all, []byte("Authorization: OSS")) {
		t.Fatal("authorization was not redacted")
	}
}

// Exercise copy/truncate with the actual native logger still holding its file.
func TestNativeLogRotationDuringUpload(t *testing.T) {
	for _, engine := range []string{"1.7.19", "2.4.1"} {
		t.Run(engine, func(t *testing.T) {
			b, f := setup(t, map[string][]byte{"video.ets": bytes.Repeat([]byte("test"), 1<<20)})
			root := filepath.Join(t.TempDir(), "logs")
			c := b.CLI.(CLI)
			c.LogDir = root
			c.LogLevel = "debug"
			b.CLI = smallParts{c}
			if engine == "1.7.19" {
				b.CLI = c
				testV1Engine(t, b)
				v := b.V1.(CLI)
				v.LogDir = root
				v.LogLevel = "debug"
				v.NativeV1 = true
				b.V1 = smallV1Parts{v}
			}
			var rotated string
			var rotateErr error
			f.Lock()
			f.logHook = func() {
				rotateErr = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
					if err != nil {
						return err
					}
					if d.Name() == "ossutil.log" {
						if err := rotateLog(path, 64); err != nil {
							return err
						}
						if _, err := os.Stat(path + ".1"); err == nil {
							rotated = path
						}
					}
					return nil
				})
			}
			f.Unlock()
			if err := b.run(context.Background()); err != nil {
				t.Fatal(err)
			}
			f.Lock()
			defer f.Unlock()
			if rotateErr != nil || rotated == "" {
				t.Fatal("native log did not rotate", rotateErr)
			}
			data, err := os.ReadFile(rotated)
			if err != nil || len(data) == 0 || bytes.IndexByte(data, 0) >= 0 {
				t.Fatal("native logger failed to append after rotation", err)
			}
		})
	}
}

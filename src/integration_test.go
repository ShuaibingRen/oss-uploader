package main

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"hash/crc64"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Loopback-only fixture. Simulate successful PUTs followed by loss or corruption.
type fixture struct {
	sync.Mutex
	items            map[string][]byte
	owner            string
	dataHeads        int
	puts             map[string]int
	parts            map[int][]byte
	counts           map[int]int
	stop             context.CancelFunc
	failQuery        bool
	putListOnly      bool
	failDataUploads  bool
	logHook          func()
	checkObjectWrite func(http.ResponseWriter, *http.Request, string) bool
	denied           int
	badCRC           bool
}

func (s *fixture) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.Lock()
	defer s.Unlock()
	key := strings.TrimPrefix(r.URL.Path, "/"+bucket+"/")
	q := r.URL.Query()
	w.Header().Set("x-oss-request-id", "mock-request-diagnostics")
	if s.failDataUploads && r.Method == "PUT" && strings.HasSuffix(key, ".vsi") {
		w.WriteHeader(403)
		fmt.Fprint(w, "<Error><Code>AccessDenied</Code><Message>Denied upload</Message><RequestId>mock-request-diagnostics</RequestId></Error>")
		return
	}
	if r.Method == "GET" && key == "" {
		if s.failQuery {
			http.Error(w, "AccessDenied", 403)
			return
		}
		var keys []string
		for k := range s.items {
			if strings.HasPrefix(k, q.Get("prefix")) {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		start, _ := strconv.Atoi(q.Get("continuation-token"))
		end := min(start+2, len(keys))
		fmt.Fprintf(w, "<ListBucketResult><Name>%s</Name><Prefix>%s</Prefix><KeyCount>%d</KeyCount><IsTruncated>%t</IsTruncated>", bucket, strings.ReplaceAll(q.Get("prefix"), "&", "&amp;"), end-start, end < len(keys))
		if q.Get("encoding-type") == "url" {
			fmt.Fprint(w, "<EncodingType>url</EncodingType>")
		}
		if end < len(keys) {
			fmt.Fprintf(w, "<NextContinuationToken>%d</NextContinuationToken>", end)
		}
		for _, k := range keys[start:end] {
			name := k
			if q.Get("encoding-type") == "url" {
				name = strings.ReplaceAll(url.QueryEscape(k), "+", "%20")
			}
			fmt.Fprint(w, "<Contents><Key>")
			xml.EscapeText(w, []byte(name))
			fmt.Fprintf(w, "</Key><Size>%d</Size><LastModified>2026-03-12T12:00:00.000Z</LastModified><ETag>\"%x\"</ETag><StorageClass>Standard</StorageClass></Contents>", len(s.items[k]), md5.Sum(s.items[k]))
		}
		fmt.Fprint(w, "</ListBucketResult>")
		return
	}
	if s.putListOnly && (r.Method == "HEAD" || r.Method == "GET" && key != "") {
		s.denied++
		http.Error(w, "AccessDenied", 403)
		return
	}
	if r.Method == "HEAD" || r.Method == "GET" && !q.Has("uploadId") {
		v, ok := s.items[key]
		if !ok {
			w.WriteHeader(404)
			return
		}
		if strings.HasSuffix(key, "/manifest.csv") {
			w.Header().Set("X-Oss-Meta-Huabio-Task", s.owner)
		} else if r.Method == "HEAD" {
			s.dataHeads++
		}
		w.Header().Set("Content-Length", fmt.Sprint(len(v)))
		w.Header().Set("ETag", fmt.Sprintf("\"%x\"", md5.Sum(v)))
		w.Header().Set("X-Oss-Hash-Crc64ecma", fmt.Sprint(crc64.Checksum(v, table)))
		w.Header().Set("Last-Modified", "Thu, 12 Mar 2026 12:00:00 GMT")
		if r.Method == "GET" {
			w.Write(v)
		}
		return
	}
	if r.Method == "POST" && q.Has("uploads") {
		if s.checkObjectWrite != nil && !s.checkObjectWrite(w, r, key) {
			return
		}
		fmt.Fprintf(w, "<InitiateMultipartUploadResult><Bucket>%s</Bucket><Key>%s</Key><UploadId>trial</UploadId></InitiateMultipartUploadResult>", bucket, key)
		return
	}
	if r.Method == "GET" && q.Has("uploadId") {
		fmt.Fprint(w, "<ListPartsResult><IsTruncated>false</IsTruncated>")
		for n, v := range s.parts {
			fmt.Fprintf(w, "<Part><PartNumber>%d</PartNumber><ETag>\"%x\"</ETag><Size>%d</Size><HashCrc64ecma>%d</HashCrc64ecma></Part>", n, md5.Sum(v), len(v), crc64.Checksum(v, table))
		}
		fmt.Fprint(w, "</ListPartsResult>")
		return
	}
	if r.Method == "POST" && q.Has("uploadId") {
		if s.checkObjectWrite != nil && !s.checkObjectWrite(w, r, key) {
			return
		}
		var data []byte
		for i := 1; i <= len(s.parts); i++ {
			data = append(data, s.parts[i]...)
		}
		s.items[key] = data
		w.Header().Set("X-Oss-Hash-Crc64ecma", fmt.Sprint(crc64.Checksum(data, table)))
		fmt.Fprintf(w, "<CompleteMultipartUploadResult><Bucket>%s</Bucket><Key>%s</Key><ETag>\"ok\"</ETag></CompleteMultipartUploadResult>", bucket, key)
		return
	}
	if r.Method != "PUT" {
		http.Error(w, "unexpected", 400)
		return
	}
	v, _ := io.ReadAll(r.Body)
	w.Header().Set("ETag", fmt.Sprintf("\"%x\"", md5.Sum(v)))
	crc := crc64.Checksum(v, table)
	if s.badCRC {
		crc ^= 1
	}
	w.Header().Set("X-Oss-Hash-Crc64ecma", fmt.Sprint(crc))
	if q.Has("partNumber") {
		n, _ := strconv.Atoi(q.Get("partNumber"))
		s.counts[n]++
		if n == 2 && s.logHook != nil {
			s.logHook()
			s.logHook = nil
		}
		if n == 2 && s.stop != nil {
			s.stop()
			s.stop = nil
			// Withhold the response until the cancelled native process disconnects.
			// Returning 200 here can acknowledge a part that was deliberately not
			// stored and let the process rewrite its checkpoint while being killed.
			<-r.Context().Done()
			return
		}
		s.parts[n] = v
		return
	}
	if s.checkObjectWrite != nil && !s.checkObjectWrite(w, r, key) {
		return
	}
	if strings.HasSuffix(key, "/manifest.csv") {
		s.owner = r.Header.Get("X-Oss-Meta-Huabio-Task")
	}
	s.puts[key]++
	if s.puts[key] == 1 {
		switch filepath.Base(key) {
		case "lost.vsi":
			return
		case "short.bin":
			v = v[:1]
		case "same.ets":
			v[0] ^= 1
		}
	}
	s.items[key] = v
}
func setup(t *testing.T, files map[string][]byte) (*Batch, *fixture) {
	t.Helper()
	exe, err := exec.LookPath("ossutil")
	if err != nil {
		t.Skip("ossutil 2.4.1 not installed")
	}
	f := &fixture{items: map[string][]byte{}, puts: map[string]int{}, parts: map[int][]byte{}, counts: map[int]int{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	src := filepath.Join(dir, "实验 数据")
	for k, v := range files {
		p := filepath.Join(src, k)
		if err = os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(p, v, 0600); err != nil {
			t.Fatal(err)
		}
	}
	task, err := newTask(src, "")
	if err != nil {
		t.Fatal(err)
	}
	show := func(phase, msg string) { t.Log(phase, msg) }
	c := CLI{Path: exe, Show: show, Flags: []string{"--mode", "Anonymous", "--ignore-env-var", "--region", "cn-hangzhou", "--addressing-style", "path", "--endpoint", srv.URL, "--config-file", os.DevNull, "--language", "en"}}
	return &Batch{Task: task, Dir: filepath.Join(dir, task.ID), CLI: c, Show: show}, f
}

// Exercise the same two operations exposed by the Windows window.
func (b *Batch) run(ctx context.Context) error {
	ready, _, err := b.verificationMode()
	if err != nil {
		return err
	}
	if !ready {
		if err := b.stageUpload(ctx); err != nil {
			return err
		}
	}
	_, err = b.stageVerify(ctx, nil)
	return err
}

func TestRepair(t *testing.T) {
	files := map[string][]byte{"已完成 + &.vsi": []byte("correct"), "_已完成 + &_/same.ets": []byte("bad"), "lost.vsi": []byte("lost"), "#标记/short.bin": []byte("size"), ";中文.txt": []byte("123456789")}
	b, f := setup(t, files)
	if err := b.run(context.Background()); err != nil {
		t.Fatalf("automatic upload and repair did not pass: %v, %+v", err, b.LastDiff)
	}
	f.Lock()
	for k, v := range files {
		key := b.prefix() + b.dataPrefix() + k
		n := 2
		if k != "lost.vsi" && k != "#标记/short.bin" {
			n = 1
		}
		if strings.HasSuffix(k, "same.ets") {
			v = bytes.Clone(v)
			v[0] ^= 1
		} // same size cannot be distinguished
		if f.puts[key] != n || !bytes.Equal(f.items[key], v) {
			t.Errorf("%s wrote %d times", k, f.puts[key])
		}
	}
	f.Unlock()
	if err := b.run(context.Background()); err != nil {
		t.Fatal(err)
	}
}

type smallParts struct{ Runner }

func (c smallParts) Run(ctx context.Context, args ...string) ([]byte, error) {
	if args[0] == "cp" {
		args = append(args, "--parallel", "1", "--part-size", "1Mi", "--bigfile-threshold", "1Mi")
	}
	return c.Runner.Run(ctx, args...)
}
func TestCheckpoint(t *testing.T) {
	b, f := setup(t, map[string][]byte{"video.ets": bytes.Repeat([]byte("test"), 1<<20)})
	b.CLI = smallParts{b.CLI}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	f.Lock()
	f.stop = cancelAfterSavedCheckpoint(t, b, cancel)
	f.Unlock()
	if err := b.run(ctx); err != context.Canceled {
		t.Fatalf("expected interrupt, got %v", err)
	}
	b.Task = readTaskForTest(t, b.path("task.json"))
	if err := b.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.Lock()
	defer f.Unlock()
	t.Log("part transmissions", f.counts)
	if f.counts[1] != 1 || f.counts[2] != 2 || f.counts[4] != 1 {
		t.Fatal("checkpoint not reused")
	}
}
func readTaskForTest(t *testing.T, path string) Task {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var task Task
	if err = json.Unmarshal(data, &task); err != nil {
		t.Fatal(err)
	}
	return task
}

func TestDenied(t *testing.T) {
	b, f := setup(t, map[string][]byte{"one.vsi": []byte("1")})
	f.Lock()
	f.failQuery = true
	f.Unlock()
	if b.run(context.Background()) == nil {
		t.Fatal("unreadable list treated as empty")
	}
	f.Lock()
	defer f.Unlock()
	if len(f.puts) != 0 {
		t.Fatal("blind retry after 403")
	}
}
func TestSnapshotChanged(t *testing.T) {
	b, f := setup(t, map[string][]byte{"one.vsi": []byte("1")})
	ctx := context.Background()
	if err := b.prepare(ctx); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(b.Source, "two.ets"), []byte("2"), 0600); err != nil {
		t.Fatal(err)
	}
	if b.run(ctx) == nil || len(f.puts) != 0 {
		t.Fatal("changed source must stop execution")
	}
}
func TestSealed(t *testing.T) {
	b, f := setup(t, map[string][]byte{"one.vsi": []byte("1")})
	if err := b.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.Lock()
	key := b.prefix() + b.dataPrefix() + "one.vsi"
	f.items[key] = []byte("22")
	f.Unlock()
	if err := b.run(context.Background()); err == nil {
		t.Fatal("verified a corrupt object")
	}
	f.Lock()
	defer f.Unlock()
	if f.puts[key] != 1 {
		t.Fatal("overwrote a sealed batch")
	}
}

type brokenList struct{ Runner }

func (c brokenList) Run(ctx context.Context, args ...string) ([]byte, error) {
	if args[0] == "api" && args[1] == "list-objects-v2" {
		return []byte("<ListBucketResult>"), nil
	}
	return c.Runner.Run(ctx, args...)
}
func TestIncompleteList(t *testing.T) {
	b, f := setup(t, map[string][]byte{"abc": []byte("123")})
	b.CLI = brokenList{b.CLI}
	if b.run(context.Background()) == nil || len(f.puts) > 0 {
		t.Fatal("incomplete result not detected")
	}
}

type failingTransfer struct {
	Runner
	count int
}

func (c *failingTransfer) Run(ctx context.Context, args ...string) ([]byte, error) {
	if args[0] == "cp" && strings.HasSuffix(args[2], "/") {
		c.count++
		return nil, fmt.Errorf("connection reset")
	}
	return c.Runner.Run(ctx, args...)
}
func TestRetryLimit(t *testing.T) {
	b, _ := setup(t, map[string][]byte{"abc": []byte("123")})
	r := &failingTransfer{Runner: b.CLI}
	b.CLI = r
	if b.run(context.Background()) == nil || r.count != 4 {
		t.Fatalf("attempts %d", r.count)
	}
	if _, err := os.Stat(b.path("verified.json")); !os.IsNotExist(err) {
		t.Fatal("false completion")
	}
}

// CRC in this test file is generated by the mock server only.
var table = crc64.MakeTable(crc64.ECMA)

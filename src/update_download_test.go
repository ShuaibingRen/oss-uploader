package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestUpdateDownloadRecovery(t *testing.T) {
	for _, mode := range []string{"range", "restart", "unavailable", "wrong-range", "oversize", "tampered", "exhausted"} {
		t.Run(mode, func(t *testing.T) {
			pub, key, _ := ed25519.GenerateKey(rand.Reader)
			payload := append([]byte("MZ"), bytes.Repeat([]byte("update payload "), 8192)...)
			r := release{Version: "1.9.0", SHA256: fmt.Sprintf("%x", sha256.Sum256(payload))}
			r.Signature = hex.EncodeToString(ed25519.Sign(key, r.message()))
			doc, _ := json.Marshal(r)
			var mu sync.Mutex
			requests := 0
			ranged := false
			var handlerErr error
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
				if q.URL.Path == "/latest.json" {
					w.Write(doc)
					return
				}
				mu.Lock()
				defer mu.Unlock()
				requests++
				if mode == "unavailable" && requests == 1 {
					w.WriteHeader(503)
					return
				}
				if mode == "oversize" {
					w.Header().Set("Content-Length", fmt.Sprint(updateBinaryLimit+1))
					return
				}
				if mode == "tampered" {
					w.Write([]byte("MZ tampered"))
					return
				}
				if requests == 1 || mode == "exhausted" {
					w.Header().Set("ETag", `"release-1"`)
					w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
					w.Write(payload[:len(payload)/2])
					return
				}
				if mode == "range" || mode == "wrong-range" {
					offset := len(payload) / 2
					if q.Header.Get("Range") != fmt.Sprintf("bytes=%d-", offset) || q.Header.Get("If-Range") != `"release-1"` {
						handlerErr = fmt.Errorf("incorrect range request: %s", q.Header.Get("Range"))
					}
					ranged = true
					start := offset
					if mode == "wrong-range" {
						start++
					}
					w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(payload)-1, len(payload)))
					w.WriteHeader(206)
					w.Write(payload[offset:])
					return
				}
				// A server ignoring Range returns a full 200 response. Restart safely.
				w.Write(payload)
			}))
			defer server.Close()
			dir := t.TempDir()
			previous := []byte("previous active manifest")
			if err := os.WriteFile(activePath(dir), previous, 0600); err != nil {
				t.Fatal(err)
			}
			phases := []string{}
			_, err := installHTTPSUsing(context.Background(), server.URL+"/", dir, hex.EncodeToString(pub), server.Client(), func(p, d string) { phases = append(phases, p) })
			failure := mode == "wrong-range" || mode == "oversize" || mode == "tampered" || mode == "exhausted"
			if failure {
				if err == nil {
					t.Fatal("invalid update accepted")
				}
				if active, e := os.ReadFile(activePath(dir)); e != nil || !bytes.Equal(active, previous) {
					t.Fatal("failed update changed active manifest", e)
				}
				if _, e := os.Stat(filepath.Join(dir, r.name())); !os.IsNotExist(e) {
					t.Fatal("invalid binary installed")
				}
				temporary, _ := filepath.Glob(filepath.Join(dir, "*.download"))
				if len(temporary) != 0 {
					t.Fatal("partial file leaked")
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				data, e := os.ReadFile(filepath.Join(dir, r.name()))
				if e != nil || !bytes.Equal(data, payload) {
					t.Fatal("resumed data corrupt", e)
				}
				if len(phases) == 0 {
					t.Fatal("no download progress")
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if handlerErr != nil {
				t.Fatal(handlerErr)
			}
			if mode == "range" && !ranged {
				t.Fatal("download restarted instead of resuming")
			}
			if mode == "exhausted" && requests != updateAttempts {
				t.Fatal(requests)
			}
		})
	}
}
func TestUpdateCancellationAndTimeoutDetails(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := waitUpdateRetry(ctx, 1, nil); err != context.Canceled {
		t.Fatal(err)
	}
	if err := updateNetworkError(ctx, context.DeadlineExceeded); err != context.Canceled {
		t.Fatal(err)
	}
	if err := updateNetworkError(context.Background(), context.DeadlineExceeded); !strings.Contains(err.Error(), "超时") {
		t.Fatal(err)
	}
	if err := updateNetworkError(context.Background(), fmt.Errorf("unexpected EOF")); !strings.Contains(err.Error(), "传输中断") {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer server.Close()
	ctx, cancel = context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	dir := t.TempDir()
	err := downloadUpdate(ctx, server.Client(), server.URL, filepath.Join(dir, "update"), nil)
	if err != context.DeadlineExceeded {
		t.Fatal("cancellation not respected", err)
	}
}

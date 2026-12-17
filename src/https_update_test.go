package main

import (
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
	"strings"
	"testing"
)

func TestHTTPSUpdate(t *testing.T) {
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	payload := []byte("MZ test payload")
	r := release{Version: "1.9.0", SHA256: fmt.Sprintf("%x", sha256.Sum256(payload))}
	r.Signature = hex.EncodeToString(ed25519.Sign(key, r.message()))
	doc, _ := json.Marshal(r)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "" {
			t.Error("OSS credentials sent to update server")
		}
		if req.URL.Path == "/latest.json" {
			w.Write(doc)
		} else if req.URL.Path == "/"+r.name() {
			w.Write(payload)
		} else {
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	if _, err := installHTTPSClient(context.Background(), server.URL+"/", dir, hex.EncodeToString(pub), server.Client()); err != nil {
		t.Fatal(err)
	}
	next, err := selectedVersion(dir, hex.EncodeToString(pub))
	if err != nil || next == "" {
		t.Fatal(err, next)
	}
	if _, err = os.Stat(activePath(dir)); err != nil {
		t.Fatal(err)
	}
	payload = []byte("MZ tampered")
	if _, err = installHTTPSClient(context.Background(), server.URL+"/", t.TempDir(), hex.EncodeToString(pub), server.Client()); err == nil {
		t.Fatal("tampered download accepted")
	}
	if _, err = updateURL("http://example.org/"); err == nil {
		t.Fatal("insecure source")
	}
	if _, err = updateURL("https://user:password@example.org/"); err == nil {
		t.Fatal("embedded password")
	}
}

// The publish workflow exercises the actual Go updater against live Pages,
// after checking both public aliases and the signed manifest independently.
func TestLiveHTTPSUpdate(t *testing.T) {
	source := os.Getenv("OSS_UPLOADER_LIVE_UPDATE_URL")
	if source == "" {
		t.Skip("live Pages verification runs after deployment")
	}
	// Simulate an installed client from before updates opened a download page.
	buildVersion := appVersion
	t.Cleanup(func() { appVersion = buildVersion })
	appVersion = "1.3.0"

	dir := t.TempDir()
	result, err := installHTTPS(context.Background(), source, dir, publicHex)
	if err != nil {
		t.Fatal(err)
	}
	next, err := selectedVersion(dir, publicHex)
	if err != nil || next == "" {
		t.Fatal("live updater did not install a verified binary", err, result)
	}
	expected := os.Getenv("OSS_UPLOADER_LIVE_VERSION")
	if expected != "" && !strings.HasSuffix(next, "HuabioUploader-"+expected+".exe") {
		t.Fatal("unexpected installed version", next)
	}
	t.Log(result)
}

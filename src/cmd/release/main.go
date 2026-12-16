// Offline release signer. This tool never connects to OSS.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const private = "admin-private/release.key"

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func main() {
	if len(os.Args) == 2 && os.Args[1] == "init" {
		if _, err := os.Stat("signing.pub"); !os.IsNotExist(err) {
			check(fmt.Errorf("public key already exists"))
		}
		check(os.MkdirAll("admin-private", 0700))
		pub, key, err := ed25519.GenerateKey(rand.Reader)
		check(err)
		f, err := os.OpenFile(private, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		check(err)
		_, err = f.Write(key.Seed())
		check(err)
		check(f.Close())
		check(os.WriteFile("signing.pub", []byte(hex.EncodeToString(pub)+"\n"), 0644))
		return
	}
	if len(os.Args) != 3 || !regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`).MatchString(os.Args[1]) {
		check(fmt.Errorf("usage: release init | release X.Y.Z HuabioUploader.exe"))
	}
	version := os.Args[1]
	var seed []byte
	var err error
	if encoded := os.Getenv("OSS_UPLOADER_SIGNING_KEY"); encoded != "" {
		seed, err = base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	} else {
		seed, err = os.ReadFile(private)
	}
	check(err)
	if len(seed) != ed25519.SeedSize {
		check(fmt.Errorf("invalid signing key"))
	}
	key := ed25519.NewKeyFromSeed(seed)
	pub, err := os.ReadFile("signing.pub")
	check(err)
	if strings.TrimSpace(string(pub)) != hex.EncodeToString(key.Public().(ed25519.PublicKey)) {
		check(fmt.Errorf("public key mismatch"))
	}
	data, err := os.ReadFile(os.Args[2])
	check(err)
	if len(data) < 2 || string(data[:2]) != "MZ" || len(data) > 32<<20 {
		check(fmt.Errorf("expected Windows executable <=32 MiB"))
	}
	sum := fmt.Sprintf("%x", sha256.Sum256(data))
	msg := []byte("HuabioUploader/windows-amd64\n" + version + "\n" + sum + "\n")
	doc, err := json.MarshalIndent(map[string]string{"version": version, "sha256": sum, "signature": hex.EncodeToString(ed25519.Sign(key, msg))}, "", "  ")
	check(err)
	dir := "admin-release"
	check(os.MkdirAll(dir, 0700))
	check(os.WriteFile(filepath.Join(dir, "HuabioUploader-"+version+".exe"), data, 0600))
	check(os.WriteFile(filepath.Join(dir, "OssUploader-"+version+".exe"), data, 0600))
	check(os.WriteFile(filepath.Join(dir, "latest.json"), doc, 0600))
}

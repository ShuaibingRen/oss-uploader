package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go/version"
	"os"
	"path/filepath"
	"strings"
)

var appVersion = "1.4.0"

const cliDigest = "400d8191e705edb4146ac7692f8398fc939c182b81943532c304bb7dcd577549"

//go:embed signing.pub
var publicHex string

type release struct {
	Version   string `json:"version"`
	SHA256    string `json:"sha256"`
	Signature string `json:"signature"`
}

func (r release) name() string { return "HuabioUploader-" + r.Version + ".exe" }
func (r release) message() []byte {
	return []byte("HuabioUploader/windows-amd64\n" + r.Version + "\n" + r.SHA256 + "\n")
}
func (r release) newer() bool { return version.Compare("go"+r.Version, "go"+appVersion) > 0 }
func parseRelease(raw []byte, key string) (release, error) {
	var r release
	if len(raw) > 16384 || json.Unmarshal(raw, &r) != nil || !releasePattern.MatchString(r.Version) || !version.IsValid("go"+r.Version) || len(r.Version) > 24 || len(r.SHA256) != 64 {
		return release{}, errors.New("更新清单格式无效")
	}
	pub, err := hex.DecodeString(strings.TrimSpace(key))
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return release{}, errors.New("无效的发布公钥")
	}
	sig, err := hex.DecodeString(r.Signature)
	if err != nil || !ed25519.Verify(pub, r.message(), sig) {
		return release{}, errors.New("更新签名不匹配，保留原版本")
	}
	return r, nil
}

func boundedRead(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("文件类型或大小不符合要求")
	}
	return os.ReadFile(path)
}
func verifiedBinary(path, digest string) ([]byte, error) {
	data, err := boundedRead(path, 32<<20)
	if err != nil {
		return nil, err
	}
	if len(data) < 2 || string(data[:2]) != "MZ" || fmt.Sprintf("%x", sha256.Sum256(data)) != digest {
		return nil, errors.New("程序 SHA-256 不匹配，已停止")
	}
	return data, nil
}

func activePath(dir string) string { return filepath.Join(dir, "HuabioUploader.active.json") }
func selectedVersion(dir, key string) (string, error) {
	data, err := boundedRead(activePath(dir), 16384)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	r, err := parseRelease(data, key)
	if err != nil || !r.newer() {
		return "", err
	}
	path := filepath.Join(dir, r.name())
	if _, err = verifiedBinary(path, r.SHA256); err != nil {
		return "", err
	}
	return path, nil
}
func rollback(dir string) error {
	return os.Rename(activePath(dir), filepath.Join(dir, "HuabioUploader.previous.json"))
}

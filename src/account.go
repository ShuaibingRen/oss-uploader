package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type Account struct{ AccessKeyID, Secret, Token, Region, Endpoint, UpdateURL, Bucket, Prefix, LogLevel string }

const defaultUpdateURL = "https://shuaibingren.github.io/oss-uploader/updates/"

func (a Account) loggingLevel() string { return logLevel(a.LogLevel) }

func (a Account) updateSource() string {
	if strings.TrimSpace(a.UpdateURL) == "" {
		return defaultUpdateURL
	}
	return a.UpdateURL
}

// Public software updates do not require an OSS account to be configured.
func resolveUpdateSource(a Account, loadErr error) (string, error) {
	if loadErr != nil && !os.IsNotExist(loadErr) {
		return "", loadErr
	}
	source := a.updateSource()
	_, err := updateURL(source)
	return source, err
}

var regionName = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)+$`)

var bucketNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$`)

func validDestination(bucketName, prefix string) error {
	if !bucketNamePattern.MatchString(bucketName) || prefix == "" || strings.HasPrefix(prefix, "/") || !strings.HasSuffix(prefix, "/") || strings.TrimSpace(prefix) != prefix || strings.ContainsAny(prefix, "\\\r\n\x00") {
		return errors.New("Bucket 或目录前缀格式不正确，前缀需以 / 结尾")
	}
	for _, part := range strings.Split(strings.TrimSuffix(prefix, "/"), "/") {
		if part == "" || part == "." || part == ".." {
			return errors.New("目录前缀不能包含空段或相对路径")
		}
	}
	return nil
}
func (a Account) bucketName() string {
	if a.Bucket != "" {
		return a.Bucket
	}
	return bucket
}
func (a Account) rootPrefix() string {
	if a.Prefix != "" {
		return a.Prefix
	}
	return root
}
func (a Account) validate() error {
	if a.LogLevel != "" && a.LogLevel != "info" && a.LogLevel != "debug" {
		return errors.New("日志级别仅支持 info 或 debug")
	}
	if err := validDestination(a.bucketName(), a.rootPrefix()); err != nil {
		return err
	}
	if a.AccessKeyID == "" || a.Secret == "" || !regionName.MatchString(a.Region) {
		return errors.New("请填写 AccessKey ID、Secret 和正确的地域 ID")
	}
	for _, s := range []string{a.AccessKeyID, a.Secret, a.Token, a.Region, a.Endpoint} {
		if strings.ContainsAny(s, "\r\n\x00") || strings.TrimSpace(s) != s {
			return errors.New("配置内容包含换行或多余空格")
		}
	}
	if a.Endpoint != "" {
		u, e := url.Parse(a.Endpoint)
		if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" && u.Path != "/" {
			return errors.New("Endpoint 应为 https://oss-地域.aliyuncs.com")
		}
	}
	if _, err := updateURL(a.updateSource()); err != nil {
		return err
	}
	return nil
}
func accountPath() string {
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "HuabioUploader", "account.dat")
}
func (a Account) temporaryConfig() (string, func(), error) {
	if err := a.validate(); err != nil {
		return "", func() {}, err
	}
	// ossutil 1.x requires a config file. Persistent storage uses DPAPI.
	dir, err := os.MkdirTemp(filepath.Dir(accountPath()), "session-")
	if err != nil {
		return "", func() {}, err
	}
	cleanup := func() { os.RemoveAll(dir) }
	path := filepath.Join(dir, "ossutil.config")
	endpoint := a.Endpoint
	if endpoint == "" {
		endpoint = "https://oss-" + a.Region + ".aliyuncs.com"
	}
	text := fmt.Sprintf("[Credentials]\nlanguage=EN\naccessKeyID=%s\naccessKeySecret=%s\nstsToken=%s\nregion=%s\nendpoint=%s\n", a.AccessKeyID, a.Secret, a.Token, a.Region, endpoint)
	if err = os.WriteFile(path, []byte(text), 0600); err != nil {
		cleanup()
		return "", func() {}, err
	}
	return path, cleanup, nil
}

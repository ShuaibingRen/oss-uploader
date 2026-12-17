package main

import (
	"bufio"
	"os"
	"regexp"
	"strings"
)

var regionEndpoint = regexp.MustCompile(`^(?:https?://)?oss-((?:[a-z]+-)+[a-z0-9]+)(?:-internal)?\.aliyuncs\.com/?$`)

// Read section names, endpoint and region only. Never copy a secret to argv or disk.
func legacyConfig(filename string) (bool, string) {
	f, err := os.Open(filename)
	if err != nil {
		return false, ""
	}
	defer f.Close()
	section, endpoint, region := "", "", ""
	found, modern := false, false
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(scan.Text(), "\ufeff"))
		if strings.HasPrefix(line, "[") {
			section = strings.ToLower(line)
			if section == "[credentials]" {
				found = true
			}
			if section == "[default]" {
				modern = true
			}
			continue
		}
		if section != "[credentials]" {
			continue
		}
		name, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "endpoint":
			endpoint = strings.TrimSpace(value)
		case "region":
			region = strings.TrimSpace(value)
		}
	}
	if modern || !found || scan.Err() != nil {
		return false, ""
	}
	if region == "" {
		if match := regionEndpoint.FindStringSubmatch(endpoint); len(match) > 1 {
			region = strings.TrimSuffix(match[1], "-internal")
		}
	}
	return true, region
}

// Read section names only. The profile field is useful only when there is
// a named ossutil 2.x profile to select.
func hasNamedCLIProfile(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(scanner.Text(), "\ufeff"))
		name, ok := strings.CutPrefix(line, "[profile ")
		if ok && strings.HasSuffix(name, "]") && strings.TrimSpace(strings.TrimSuffix(name, "]")) != "" {
			return true
		}
	}
	return false
}

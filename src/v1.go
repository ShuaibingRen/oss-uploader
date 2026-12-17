package main

import (
	"bufio"
	"context"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

const v1Digest = "a90ff4fdb7d282652a5b50d39a6c74640afd1a505bd925ccc58940373cb8d398"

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

// v1 lacks --files-from-raw. Collapse fully pending subtrees into one cp -r.
// Sparse repairs use exact paths. Never include a matched file in a repair.
func (b *Batch) uploadV1(ctx context.Context, pending []string) error {
	counts := map[string]int{}
	tally := func(name string, n int) {
		for dir := path.Dir(name); ; dir = path.Dir(dir) {
			counts[dir] += n
			if dir == "." {
				break
			}
		}
	}
	for _, f := range b.Files {
		tally(f.Path, 1)
	}
	for _, name := range pending {
		tally(name, -1)
	}
	done := map[string]bool{}
	for _, name := range pending {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		group := name
		for dir := path.Dir(name); counts[dir] == 0; dir = path.Dir(dir) {
			group = dir
			if dir == "." {
				break
			}
		}
		if done[group] {
			continue
		}
		done[group] = true
		local := filepath.Join(b.Source, filepath.FromSlash(group))
		dest := b.target()
		if group != "." {
			dest += group
		}
		recursive := group != name
		if recursive && group != "." {
			dest += "/"
		}
		if err := b.copyV1(ctx, local, dest, recursive, false); err != nil {
			return err
		}
	}
	return nil
}

func (b *Batch) copyV1(ctx context.Context, local, dest string, recursive, createOnly bool) error {
	args := []string{"cp", local, dest, "-f", "-j", "5", "--parallel=8", "--disable-crc64",
		"--disable-all-symlink", "--disable-dir-object", "--checkpoint-dir", b.path("checkpoints"),
		"--output-dir", b.path("reports"), "--retry-times", "5"}
	if recursive {
		args = append(args, "-r")
	}
	if createOnly {
		args = append(args, "--meta", "x-oss-forbid-overwrite:true")
	}
	_, err := b.V1.Run(ctx, args...)
	return err
}

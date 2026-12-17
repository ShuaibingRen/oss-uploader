package main

import (
	"context"
	"strings"
	"testing"
)

func TestDestinationFolderAddsExactlyOneTrailingSlash(t *testing.T) {
	for _, input := range []string{"批次 02", "批次 02/"} {
		folder, err := destinationFolder(input)
		task := Task{Bucket: "test-bucket", Prefix: "lab/project/", Folder: folder}
		if err != nil || task.target() != "oss://test-bucket/lab/project/批次 02/" {
			t.Errorf("destination from %q = %q, %v", input, task.target(), err)
		}
	}
	for _, input := range []string{"/", "批次//", "项目/批次/", "log/"} {
		if _, err := destinationFolder(input); err == nil {
			t.Errorf("accepted invalid destination folder %q", input)
		}
	}
}

func TestProjectDestination(t *testing.T) {
	b, f := setup(t, map[string][]byte{"one.vsi": []byte("file")})
	b.Prefix = "szlab/project-a/"
	b.Folder = "补交 r2"
	f.Lock()
	f.putListOnly = true
	f.Unlock()
	if err := b.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(b.target(), "/szlab/project-a/补交 r2/") {
		t.Fatal("target stayed lab-bound")
	}
	saved := readTaskForTest(t, b.path("task.json"))
	if saved.Source != b.Source || saved.target() != b.target() {
		t.Fatal("custom target was not preserved on reload")
	}
	f.Lock()
	defer f.Unlock()
	for key := range f.puts {
		if !strings.HasPrefix(key, "szlab/project-a/补交 r2/") {
			t.Fatal("wrong destination", key)
		}
	}
}
func TestLegacyDestination(t *testing.T) {
	old := Task{Folder: "sample"}
	if old.uri() != "oss://experimental-data-receiver/huabio/sample/" {
		t.Fatal(old.uri())
	}
	a := Account{AccessKeyID: "fake", Secret: "fake", Region: "cn-shanghai", Bucket: "another-bucket", Prefix: "lab/project/"}
	if err := a.validate(); err != nil {
		t.Fatal(err)
	}
	task := Task{Bucket: a.bucketName(), Prefix: a.rootPrefix(), Folder: "sample"}
	if task.uri() != "oss://another-bucket/lab/project/sample/" {
		t.Fatal(task.uri())
	}
	a.Prefix = "../escape/"
	if a.validate() == nil {
		t.Fatal("invalid destination accepted")
	}
}

package main

import (
	"context"
	"strings"
	"testing"
)

func TestProjectDestination(t *testing.T) {
	b, f := setup(t, map[string][]byte{"one.vsi": []byte("file")})
	b.Prefix = "szlab/project-a/"
	testV1Engine(t, b)
	f.Lock()
	f.putListOnly = true
	f.Unlock()
	if err := b.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.target(), "/szlab/project-a/") {
		t.Fatal("target stayed lab-bound")
	}
	f.Lock()
	defer f.Unlock()
	for key := range f.puts {
		if !strings.HasPrefix(key, "szlab/project-a/") {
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

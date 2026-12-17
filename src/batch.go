package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const bucket = "experimental-data-receiver"
const root = "huabio/"

var idPattern = regexp.MustCompile(`^HB-[0-9]{8}-[0-9]{6}-[a-f0-9]{16}$`)

type File struct {
	Path        string
	Size, Mtime int64
}
type Task struct {
	ID, Source, Profile string
	Bucket, Prefix      string `json:",omitempty"`
	Adopt               bool   `json:",omitempty"`
	Control             string `json:",omitempty"`
	Engine              string `json:",omitempty"`
	Folder              string `json:",omitempty"` // destination suffix, empty on legacy batch-ID tasks
	Workflow            bool   `json:",omitempty"` // created with explicit upload and verification stages
	Files               []File
}

func (t Task) bucketName() string {
	if t.Bucket != "" {
		return t.Bucket
	}
	return bucket
}
func (t Task) rootPrefix() string {
	if t.Prefix != "" {
		return t.Prefix
	}
	return root
}
func (t Task) prefix() string {
	if t.Folder != "" {
		return t.rootPrefix() + t.Folder + "/"
	}
	return t.rootPrefix() + t.ID + "/"
}
func (t Task) dataPrefix() string {
	if t.Folder != "" {
		return ""
	}
	return "data/"
}
func (t Task) manifestKey() string {
	if t.Control != "" {
		return t.Control
	}
	return "manifest.csv"
}
func (t Task) target() string { return t.uri() + t.dataPrefix() }

func destinationFolder(input string) (string, error) {
	name := strings.TrimSuffix(input, "/")
	return name, checkFolder(name)
}

func checkFolder(name string) error {
	if name == "" || name == "." || name == ".." || strings.TrimSpace(name) != name || strings.ContainsAny(name, "/\\\r\n\x00") || (strings.EqualFold(name, "log") || strings.EqualFold(name, "updates")) || idPattern.MatchString(name) {
		return errors.New("云存储文件夹须为单级目录名，log、updates 和旧批次 ID 为保留名称")
	}
	return nil
}
func (t Task) uri() string { return "oss://" + t.bucketName() + "/" + t.prefix() }
func newTask(src, profile string) (Task, error) {
	name := filepath.Base(src)
	if err := checkFolder(name); err != nil {
		return Task{}, err
	}
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return Task{}, err
	}
	task := Task{ID: fmt.Sprintf("HB-%s-%x", time.Now().Format("20060102-150405"), nonce), Source: src, Profile: profile, Folder: name, Workflow: true}
	task.Control = "manifest." + task.ID + ".csv"
	return task, nil
}
func save(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), "write-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func scan(ctx context.Context, src string) ([]File, error) {
	if !filepath.IsAbs(src) || filepath.Dir(src) == src {
		return nil, errors.New("请选具体的实验文件夹")
	}
	var files []File
	err := filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.Type()&os.ModeSymlink != 0 || d.Type()&os.ModeIrregular != 0 {
			return fmt.Errorf("请移除链接或特殊文件 %s", path)
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !info.Mode().IsRegular() || strings.ContainsAny(rel, "\r\n\\") || strings.TrimSpace(rel) != rel {
			return fmt.Errorf("不支持此路径 %q", rel)
		}
		ext := strings.ToLower(filepath.Ext(rel))
		if info.Size() == 0 && (ext == ".vsi" || ext == ".ets") {
			return fmt.Errorf("空图像文件 %s", rel)
		}
		files = append(files, File{rel, info.Size(), info.ModTime().UnixNano()})
		return nil
	})
	if err == nil && len(files) == 0 {
		err = errors.New("目录中没有文件")
	}
	return files, err
}
func (t Task) stable(ctx context.Context) error {
	now, err := scan(ctx, t.Source)
	if err != nil {
		return err
	}
	if len(now) != len(t.Files) {
		return errors.New("文件数量已变化，请检查源目录并新建批次")
	}
	for i, f := range now {
		if f != t.Files[i] {
			return fmt.Errorf("源文件已变化，请新建批次 %s", f.Path)
		}
	}
	return nil
}

type Status func(string, string) // phase, detail
type Batch struct {
	Task
	Dir      string
	CLI      Runner
	Show     Status
	Wait     time.Duration
	Log      *journal
	LastDiff Diff
}

func (b *Batch) path(name string) string { return filepath.Join(b.Dir, name) }
func (b *Batch) prepare(ctx context.Context) error {
	if err := validDestination(b.bucketName(), b.rootPrefix()); err != nil {
		return err
	}
	if !idPattern.MatchString(b.ID) || filepath.Base(b.Dir) != b.ID {
		return errors.New("批次编号无效")
	}
	if b.Control != "" && b.Control != "manifest."+b.ID+".csv" {
		return errors.New("任务清单编号无效")
	}
	if b.Folder != "" {
		if err := checkFolder(b.Folder); err != nil {
			return err
		}
	}
	if !filepath.IsAbs(b.Source) {
		return errors.New("源目录无效")
	}
	if rel, err := filepath.Rel(b.Source, b.Dir); err == nil && filepath.IsLocal(rel) {
		return errors.New("源目录不能包含上传任务目录")
	}
	b.Show("扫描源目录", b.Source)
	if len(b.Files) > 0 {
		return b.stable(ctx)
	}
	if err := os.MkdirAll(filepath.Dir(b.Dir), 0700); err != nil {
		return err
	}
	files, err := scan(ctx, b.Source)
	if err != nil {
		return err
	}
	for _, file := range files {
		if b.Folder != "" && strings.EqualFold(strings.SplitN(file.Path, "/", 2)[0], "manifest.csv") || strings.HasPrefix(strings.ToLower(strings.SplitN(file.Path, "/", 2)[0]), "manifest.hb-") {
			return errors.New("根目录 manifest.csv 为保留名称，请移出后再上传")
		}
	}
	if err = os.Mkdir(b.Dir, 0700); err != nil {
		return err
	}
	b.Files = files
	data, err := json.Marshal(b.Task)
	if err != nil {
		return err
	}
	return save(b.path("task.json"), data)
}

type Object struct {
	Size               int64
	ETag, LastModified string
}
type Inventory map[string]Object

// Metadata only. Never open a source image. Keep a V1 manifest byte-for-byte
// on resume, even when it contains checksums produced by the old program.
func (b *Batch) manifest(ctx context.Context) (Inventory, error) {
	inv := make(Inventory, len(b.Files)+1)
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.Write([]string{"RelativePath", "SizeBytes", "SourceFolder", "TaskID"})
	for _, f := range b.Files {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		inv[b.dataPrefix()+f.Path] = Object{Size: f.Size}
		w.Write([]string{f.Path, fmt.Sprint(f.Size), filepath.Base(b.Source), b.ID})
	}
	w.Flush()
	if w.Error() != nil {
		return nil, w.Error()
	}
	path := b.path("manifest.csv")
	data := buf.Bytes()
	if b.Folder == "" {
		if old, err := os.ReadFile(path); err == nil {
			data = old
		} else if !os.IsNotExist(err) {
			return nil, err
		}
	}
	inv[b.manifestKey()] = Object{Size: int64(len(data))}
	if err := save(path, data); err != nil {
		return nil, err
	}
	return inv, nil
}

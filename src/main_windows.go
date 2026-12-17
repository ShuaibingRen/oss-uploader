//go:build windows && amd64

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// Keep the distribution to a single, dependency-free Windows executable.
var user = syscall.NewLazyDLL("user32.dll")
var kernel = syscall.NewLazyDLL("kernel32.dll")
var shell = syscall.NewLazyDLL("shell32.dll")
var ole = syscall.NewLazyDLL("ole32.dll")

//go:uintptrescapes
func call(name string, args ...uintptr) uintptr {
	v, _, _ := user.NewProc(name).Call(args...)
	return v
}
func wide(s string) *uint16           { p, _ := syscall.UTF16PtrFromString(s); return p }
func ptr(p *uint16) uintptr           { return uintptr(unsafe.Pointer(p)) }
func send(h, m, w, l uintptr) uintptr { return call("SendMessageW", h, m, w, l) }
func set(h uintptr, s string)         { p := wide(s); call("SetWindowTextW", h, ptr(p)); runtime.KeepAlive(p) }
func get(h uintptr) string {
	var buf [1024]uint16
	call("GetWindowTextW", h, uintptr(unsafe.Pointer(&buf[0])), 1024)
	return syscall.UTF16ToString(buf[:])
}
func prompt(text string, style uintptr) uintptr {
	title, p := wide("Oss Uploader"), wide(text)
	v := call("MessageBoxW", win, ptr(p), ptr(title), style)
	runtime.KeepAlive(p)
	runtime.KeepAlive(title)
	return v
}
func browse() string {
	var buf [260]uint16
	info := struct {
		Owner, Root     uintptr
		Display, Title  *uint16
		Flags           uint32
		Callback, Param uintptr
		Image           int32
	}{
		Owner: win, Display: &buf[0], Title: wide("选择已停止写入的实验文件夹"), Flags: 0x51,
	}
	id, _, _ := shell.NewProc("SHBrowseForFolderW").Call(uintptr(unsafe.Pointer(&info)))
	if id == 0 {
		return ""
	}
	defer ole.NewProc("CoTaskMemFree").Call(id)
	ok, _, _ := shell.NewProc("SHGetPathFromIDListW").Call(id, ptr(&buf[0]))
	if ok == 0 {
		prompt("请选择可访问的本地或映射目录", 48)
		return ""
	}
	return syscall.UTF16ToString(buf[:])
}

var win, instance, font, heading, history, source, dest, suffix, profile, profileLabel, choose, start, pause, phase, detail, logBox, folder uintptr
var base, exe, installDir string
var logs, sendLogs, updateBtn, resetBtn, accountBtn, repairBtn, replaceBtn uintptr
var current Task
var ids []string
var cancel context.CancelFunc

type repairOptions struct {
	missing, sizeMismatch bool
}

var repairable = make(map[string]repairOptions)

type transferMode uint8

const (
	transferNormal transferMode = iota
	transferMissing
	transferMismatch
)

type update struct {
	phase, detail string
	done          bool
	diff          *Diff
}

var events = make(chan update, 128)

type previewRequest struct {
	ctx            context.Context
	source, target string
	report         Diff
	repair         bool
	replacements   []sizeDifference
	reply          chan previewDecision
}

var previews = make(chan previewRequest, 1)

type previewDecision struct {
	approved bool
	files    []string
}

func askTransfer(ctx context.Context, t Task, req previewRequest) previewDecision {
	req.ctx, req.source, req.target = ctx, t.Source, t.target()
	req.reply = make(chan previewDecision, 1)
	select {
	case previews <- req:
	case <-ctx.Done():
		return previewDecision{}
	}
	select {
	case decision := <-req.reply:
		return decision
	case <-ctx.Done():
		return previewDecision{}
	}
}

var lines []string
var quit bool

func control(class, text string, flags uintptr, x, y, w, h, id int) uintptr {
	c, t := wide(class), wide(text)
	handle := call("CreateWindowExW", 0, ptr(c), ptr(t), flags|0x50000000, uintptr(x), uintptr(y), uintptr(w), uintptr(h), win, uintptr(id), instance, 0)
	runtime.KeepAlive(c)
	runtime.KeepAlive(t)
	send(handle, 0x30, font, 1)
	return handle
}
func label(s string, x, y, w, h int) uintptr { return control("STATIC", s, 0x80, x, y, w, h, 0) }
func makeFont(height int32, weight int) uintptr {
	name := wide("Microsoft YaHei UI")
	h, _, _ := syscall.NewLazyDLL("gdi32.dll").NewProc("CreateFontW").Call(uintptr(height), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, ptr(name))
	runtime.KeepAlive(name)
	return h
}
func layout() {
	font = makeFont(-16, 400)
	heading = makeFont(-21, 600)
	title := label("Oss Uploader", 24, 17, 280, 33)
	send(title, 0x30, heading, 1)
	label("v"+appVersion+"    ·    按大小核验", 312, 23, 198, 24)
	updateBtn = control("BUTTON", "检查更新", 0x10000, 520, 13, 110, 34, 9)
	resetBtn = control("BUTTON", "回退", 0x10000, 640, 13, 96, 34, 10)
	label("历史任务", 24, 69, 94, 24)
	history = control("COMBOBOX", "", 0x210003, 118, 65, 430, 240, 1)
	choose = control("BUTTON", "选择目录并新建", 0x10000, 560, 61, 176, 34, 20)
	label("源文件夹", 24, 113, 94, 24)
	source = control("EDIT", "", 0x00800880, 118, 109, 618, 28, 0)
	label("上传到", 24, 151, 94, 24)
	dest = control("EDIT", "", 0x00800880, 118, 147, 618, 28, 0)
	label("目标后缀", 24, 189, 94, 24)
	suffix = control("EDIT", "", 0x00810080, 118, 185, 428, 28, 3)
	send(suffix, 0xc5, 255, 0)
	profileLabel = label("配置名", 332, 189, 66, 24)
	profile = control("EDIT", "", 0x00810080, 404, 185, 142, 28, 0)
	accountBtn = control("BUTTON", "账号配置 / AK", 0x10000, 560, 181, 176, 34, 21)
	control("STATIC", "", 0x10, 24, 230, 712, 2, 0)
	phase = label("等待选择文件夹", 24, 248, 710, 32)
	send(phase, 0x30, heading, 1)
	detail = label("新建批次或选择历史任务。按相对路径和字节数核验。", 24, 286, 710, 52)
	logBox = control("EDIT", "", 0x00a00844, 24, 342, 712, 138, 0)
	folder = control("BUTTON", "任务目录", 0x10000, 24, 499, 108, 40, 6)
	logs = control("BUTTON", "本机日志", 0x10000, 142, 499, 110, 40, 7)
	sendLogs = control("BUTTON", "上传日志", 0x10000, 262, 499, 126, 40, 8)
	pause = control("BUTTON", "暂停", 0x10000, 426, 499, 120, 40, 5)
	start = control("BUTTON", "开始上传", 0x10001, 560, 499, 176, 40, 4)
	repairBtn = control("BUTTON", "补传缺失文件", 0x10000, 382, 548, 168, 34, 11)
	replaceBtn = control("BUTTON", "重传大小异常文件", 0x10000, 560, 548, 176, 34, 12)
	label("暂停后可从历史任务继续。", 24, 552, 342, 28)
	showHistory("")
}
func enable(h uintptr, ok bool) {
	var n uintptr
	if ok {
		n = 1
	}
	call("EnableWindow", h, n)
}
func buttons() {
	free := cancel == nil
	enable(history, free)
	enable(choose, free)
	draft := current.ID != "" && len(current.Files) == 0
	enable(suffix, free && draft)
	useProfile := cliProfileAvailable()
	enable(profile, free && draft && useProfile)
	if useProfile {
		call("ShowWindow", profileLabel, 5)
		call("ShowWindow", profile, 5)
		call("SetWindowPos", suffix, 0, 0, 0, 202, 28, 0x16)
	} else {
		call("ShowWindow", profileLabel, 0)
		call("ShowWindow", profile, 0)
		call("SetWindowPos", suffix, 0, 0, 0, 428, 28, 0x16)
	}
	enable(start, free && current.ID != "")
	enable(repairBtn, free && repairable[current.ID].missing)
	enable(replaceBtn, free && repairable[current.ID].sizeMismatch)
	enable(pause, !free)
	enable(folder, current.ID != "")
	enable(logs, true)
	enable(sendLogs, free && current.ID != "")
	enable(updateBtn, free)
	enable(accountBtn, free)
	_, err := os.Stat(activePath(installDir))
	enable(resetBtn, free && err == nil)
}
func showHistory(selected string) {
	send(history, 0x14b, 0, 0)
	ids = nil
	entries, _ := os.ReadDir(base)
	for _, e := range entries {
		if e.IsDir() && idPattern.MatchString(e.Name()) {
			if _, err := os.Stat(filepath.Join(base, e.Name(), "task.json")); err == nil {
				ids = append(ids, e.Name())
			}
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(ids)))
	idx := 0
	for i, id := range ids {
		if id == selected {
			idx = i
		}
		p := wide(id)
		send(history, 0x143, 0, ptr(p))
		runtime.KeepAlive(p)
	}
	if len(ids) > 0 {
		send(history, 0x14e, uintptr(idx), 0)
		selectHistory(idx)
	}
	buttons()
}
func selectHistory(i int) {
	if i < 0 || i >= len(ids) {
		return
	}
	current = Task{}
	data, err := os.ReadFile(filepath.Join(base, ids[i], "task.json"))
	if err != nil || json.Unmarshal(data, &current) != nil || current.ID != ids[i] || len(current.Files) == 0 {
		current = Task{}
		buttons()
		prompt("历史任务读取失败", 48)
		return
	}
	display()
}
func cliProfileAvailable() bool {
	if _, err := os.Stat(accountPath()); !os.IsNotExist(err) {
		return false
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	return hasNamedCLIProfile(filepath.Join(home, ".ossutilconfig"))
}

func showTarget() {
	target := current.target()
	if current.ID == "" {
		target = ""
	} else if len(current.Files) == 0 && checkFolder(current.Folder) != nil {
		target = "oss://" + current.bucketName() + "/" + current.rootPrefix()
	}
	set(dest, target)
	send(dest, 0xb1, 0x7fffffff, 0x7fffffff)
	send(dest, 0xb7, 0, 0)
}

func display() {
	lines = nil
	set(logBox, "")
	set(source, current.Source)
	folderName := current.Folder
	if folderName == "" && len(current.Files) > 0 {
		folderName = current.ID + "/data/"
	}
	set(suffix, folderName)
	showTarget()
	set(profile, current.Profile)
	set(phase, "准备上传")
	set(detail, "核对目标地址后开始。可修改目标后缀，上传时请保持源文件不变。")
	set(start, "开始上传")
	if len(current.Files) > 0 {
		set(start, "继续并核验")
		set(phase, "已载入历史任务")
		if _, err := os.Stat(filepath.Join(base, current.ID, "verified.json")); err == nil {
			set(start, "只读复核")
			set(phase, "此前已通过核验")
		}
		set(detail, fmt.Sprintf("已登记 %d 个文件。继续时将先核对源目录和 OSS。", len(current.Files)))
	}
	buttons()
}
func checkedCLI(profileName string, show Status) (CLI, error) {
	c := CLI{Path: exe, Show: show, LogLevel: "info", Configure: func(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }}
	if _, err := verifiedBinary(exe, cliDigest); err != nil {
		return c, fmt.Errorf("请解压完整软件包，确保同目录有官方 ossutil.exe 2.4.1  %w", err)
	}
	c.Flags = []string{"--language", "en", "--ignore-env-var"}
	if profileName == "" {
		if home, err := os.UserHomeDir(); err == nil {
			if valid, region := legacyConfig(filepath.Join(home, ".ossutilconfig")); valid && region != "" {
				c.Flags = append(c.Flags, "--region", region)
			}
		}
	}
	if profileName != "" {
		c.Flags = append(c.Flags, "--profile", profileName)
	}
	return c, nil
}
func operationCLI(profileName string, show Status) (CLI, func(), error) {
	c, err := checkedCLI(profileName, show)
	cleanup := func() {}
	if err != nil {
		return c, cleanup, err
	}
	a, e := loadAccount()
	if os.IsNotExist(e) {
		return c, cleanup, nil
	}
	if e != nil {
		return c, cleanup, e
	}
	c.LogLevel = a.loggingLevel()
	path, cleanup, e := a.temporaryConfig()
	if e != nil {
		return c, cleanup, e
	}
	c.Flags = []string{"--language", "en", "--ignore-env-var", "--config-file", path, "--region", a.Region}
	return c, cleanup, nil
}
func worker(ctx context.Context, t Task, mode transferMode) {
	unpin := pinLogs(logPath(base, t.ID), logPath(base, t.ID)+".1", logPath(base, t.ID)+".2", filepath.Join(base, t.ID, "reports"))
	defer unpin()
	j, err := openJournal(logPath(base, t.ID))
	if err != nil {
		events <- update{phase: "无法写入本机日志", detail: err.Error(), done: true}
		return
	}
	show := func(s, d string) { j.note(s, d); events <- update{phase: s, detail: d} }
	b := Batch{Task: t, Dir: filepath.Join(base, t.ID), Show: show, Wait: 10 * time.Second, Log: j}
	b.Approve = func(ctx context.Context, report Diff) bool {
		return askTransfer(ctx, b.Task, previewRequest{report: report}).approved
	}
	show("检查 ossutil", "核对安装包内的 ossutil 2.4.1")
	c, cleanup, cliErr := operationCLI(t.Profile, show)
	defer cleanup()
	c.LogDir = ossutilLogDir(base, t.ID)
	b.CLI = c
	err = cliErr
	if err == nil {
		home, _ := os.UserHomeDir()
		legacy, region := legacyConfig(filepath.Join(home, ".ossutilconfig"))
		account, accountErr := loadAccount()
		guiAccount := accountErr == nil
		if guiAccount {
			legacy = true
			region = account.Region
		}
		if len(t.Files) == 0 {
			b.Engine = "2.4.1"
			if legacy && (t.Profile == "" || guiAccount) {
				b.Engine = "1.7.19"
			}
		}
		if b.Engine == "1.7.19" || mode != transferNormal && legacy && (t.Profile == "" || guiAccount) {
			v1 := filepath.Join(installDir, "ossutil-1.7.19", "ossutil.exe")
			if !legacy || t.Profile != "" && !guiAccount {
				err = fmt.Errorf("请恢复原始 1.7.19 默认配置再继续")
			} else if _, err = verifiedBinary(v1, v1Digest); err == nil {
				c := b.CLI.(CLI)
				c.Path = v1
				c.NativeV1 = true
				c.Flags = nil
				if region != "" {
					c.Flags = []string{"--region", region, "--sign-version", "v4"}
				}
				if guiAccount {
					for i, flag := range b.CLI.(CLI).Flags {
						if flag == "--config-file" {
							c.Flags = append(c.Flags, "--config-file", b.CLI.(CLI).Flags[i+1])
							break
						}
					}
				}
				b.V1 = c
				j.record(entry{Event: "engine_v1"})
				show("上传引擎", "ossutil 1.7.19 · 已关闭 CRC64")
			}
		} else {
			j.record(entry{Event: "engine_v2"})
			show("上传引擎", "ossutil 2.4.1 · 按文件大小核验")
		}
		if err == nil {
			switch mode {
			case transferMissing:
				err = b.repairMissing(ctx, func(ctx context.Context, report Diff) bool {
					return askTransfer(ctx, b.Task, previewRequest{report: report, repair: true}).approved
				})
			case transferMismatch:
				err = b.replaceSizeMismatches(ctx, func(ctx context.Context, choices []sizeDifference) []string {
					return askTransfer(ctx, b.Task, previewRequest{replacements: choices}).files
				})
			default:
				err = b.run(ctx)
			}
		}
	}
	e := update{phase: "传输核验通过", detail: fmt.Sprintf("%d 个文件的路径和大小一致。请保留源数据，等待接收方确认。", len(b.Files)), done: true}
	if ctx.Err() != nil {
		e = update{phase: "已暂停", detail: "继续时将重新核验，并尝试复用分片断点。", done: true}
	} else if err != nil {
		e = update{phase: "未通过核验", detail: err.Error(), done: true, diff: &b.LastDiff}
	}
	j.note(e.phase, e.detail)
	if closeErr := j.file.Close(); j.err != nil || closeErr != nil {
		e.detail += " 日志写入不完整。"
	}
	events <- e
}
func uploadLogs(ctx context.Context, t Task) {
	c, cleanup, err := operationCLI(t.Profile, nil)
	defer cleanup()
	result := ""
	if err == nil {
		c.LogDir = ossutilLogDir(base, t.ID)
		result, err = sendLog(ctx, c, base, t.ID, t)
	}
	if err != nil {
		events <- update{phase: "操作未完成", detail: err.Error(), done: true}
	} else {
		events <- update{phase: "日志已上传", detail: result, done: true}
	}
}
func refresh() {
	select {
	case req := <-previews:
		if req.ctx.Err() != nil {
			req.reply <- previewDecision{}
		} else if req.repair || len(req.replacements) > 0 {
			showRepairPreview(req)
		} else {
			report := req.report
			text := fmt.Sprintf("发现已有上传数据，将逐文件比对并接管。\n\n本地 %s\n目标 %s\n\n路径及大小一致 %d 个（跳过）\n缺失 %d 个（上传）\n大小不同 %d 个（等待勾选确认）\n仅远端存在 %d 个（保留）\n\n差异已保存至任务目录 diff.json。请先停止旧命令的上传。\n同大小的内容差异无法识别；未完成大文件将重新上传，未导入旧分片断点。\n\n是否继续？", req.source, req.target, report.Matched, len(report.Missing), len(report.SizeMismatch), len(report.RemoteOnly))
			req.reply <- previewDecision{approved: prompt(text, 0x124) == 6}
		}
	default:
	}

	for {
		select {
		case e := <-events:
			if e.done {
				cancel()
				cancel = nil
				if quit {
					call("DestroyWindow", win)
					return
				}
				if len(current.Files) == 0 && current.ID != "" {
					if _, err := os.Stat(filepath.Join(base, current.ID, "task.json")); err == nil {
						saved := lines
						showHistory(current.ID)
						lines = saved
					}
				}
				if e.diff != nil {
					repairable[current.ID] = repairOptions{
						missing:      len(current.Files) > 0 && len(e.diff.Missing) > 0,
						sizeMismatch: len(current.Files) > 0 && len(e.diff.SizeMismatch) > 0,
					}
				}
				if e.phase == "传输核验通过" {
					set(start, "只读复核")
				}
				buttons()
			}
			set(phase, e.phase)
			set(detail, e.detail)
			if e.phase != "ossutil 正在传输" {
				lines = append(lines, time.Now().Format("15:04:05")+"    "+e.phase+"    "+e.detail)
				if len(lines) > 60 {
					lines = lines[1:]
				}
				set(logBox, strings.Join(lines, "\r\n"))
				send(logBox, 0xb1, 0x7fffffff, 0x7fffffff)
				send(logBox, 0xb7, 0, 0)
			}
		default:
			return
		}
	}
}
func action(id, notify uintptr) {
	if cancel != nil && id != 5 && id != 6 && id != 7 {
		return
	}
	switch id {
	case 1:
		if notify == 1 {
			selectHistory(int(send(history, 0x147, 0, 0)))
		}
	case 3:
		if notify == 0x300 && current.ID != "" && len(current.Files) == 0 {
			current.Folder = get(suffix)
			showTarget()
		}
	case 21:
		showAccount()
	case 20:
		dir := browse()
		if dir == "" {
			return
		}
		profileName := ""
		if cliProfileAvailable() {
			profileName = strings.TrimSpace(get(profile))
		}
		t, err := newTask(dir, profileName)
		if err != nil {
			prompt(err.Error(), 48)
			return
		}
		if a, e := loadAccount(); e == nil {
			t.Bucket = a.bucketName()
			t.Prefix = a.rootPrefix()
		}
		current = t
		send(history, 0x14e, ^uintptr(0), 0)
		display()
	case 4, 11, 12:
		mode := transferNormal
		options := repairable[current.ID]
		if id == 11 {
			if !options.missing {
				return
			}
			mode = transferMissing
		}
		if id == 12 {
			if !options.sizeMismatch {
				return
			}
			mode = transferMismatch
		}
		if _, err := os.Stat(accountPath()); os.IsNotExist(err) {
			home, _ := os.UserHomeDir()
			if _, err = os.Stat(filepath.Join(home, ".ossutilconfig")); os.IsNotExist(err) {
				showAccount()
				return
			}
		}
		if current.ID == "" {
			return
		}
		if len(current.Files) == 0 {
			if err := checkFolder(current.Folder); err != nil {
				prompt(err.Error(), 48)
				call("SetFocus", suffix)
				return
			}
			if cliProfileAvailable() {
				current.Profile = strings.TrimSpace(get(profile))
			}
			if prompt("将上传此文件夹中的全部文件。请确认是已完成采集的目录。\n\n"+current.Source+"\n\n"+current.target()+"\n\n是否开始？", 0x124) != 6 {
				return
			}
		}
		ctx, stop := context.WithCancel(context.Background())
		cancel = stop
		delete(repairable, current.ID)
		buttons()
		go worker(ctx, current, mode)
	case 5:
		if cancel != nil {
			cancel()
			enable(pause, false)
			set(phase, "正在停止 ossutil")
		}
	case 9:
		ok, _, _ := shell.NewProc("ShellExecuteW").Call(win, 0, uintptr(unsafe.Pointer(wide(defaultDownloadPageURL))), 0, 0, 1)
		if ok <= 32 {
			prompt("无法打开浏览器，请访问下载页：\n"+defaultDownloadPageURL, 48)
			return
		}
		set(phase, "已打开下载页")
		set(detail, "下载后关闭软件，替换原目录中的 OssUploader.exe，再打开新版。")
	case 8:
		if current.ID == "" {
			return
		}
		if _, err := os.Stat(logPath(base, current.ID)); err != nil {
			prompt("此任务尚无日志", 64)
			return
		}
		set(phase, "正在打包并上传诊断日志")
		set(detail, current.ID)
		t := current
		if len(t.Files) == 0 && cliProfileAvailable() {
			t.Profile = strings.TrimSpace(get(profile))
		}
		ctx, stop := context.WithCancel(context.Background())
		cancel = stop
		buttons()
		go uploadLogs(ctx, t)
	case 10:
		if prompt("下次启动时使用软件包原版？现有任务和断点保留。", 0x124) == 6 {
			if err := rollback(installDir); err != nil {
				prompt(err.Error(), 48)
			} else {
				set(phase, "已选择原版")
				set(detail, "请重新打开 OssUploader.exe 或原启动程序")
				buttons()
			}
		}
	case 6, 7:
		path := filepath.Join(base, current.ID)
		if id == 7 {
			path = filepath.Dir(logPath(base, current.ID))
			if _, err := os.Stat(path); err != nil {
				prompt("首次开始后会创建日志目录", 64)
				return
			}
		}
		if _, err := os.Stat(path); err != nil {
			prompt("任务尚未创建。首次扫描完成后可查看。", 64)
			return
		}
		ok, _, _ := shell.NewProc("ShellExecuteW").Call(win, 0, uintptr(unsafe.Pointer(wide(path))), 0, 0, 1)
		if ok <= 32 {
			prompt("无法打开 "+path, 48)
		}
	}
}
func windowProc(h, msg, w, l uintptr) uintptr {
	switch msg {
	case 0x111:
		action(w&65535, w>>16)
	case 0x113:
		refresh()
	case 0x10:
		if cancel != nil {
			quit = true
			cancel()
		} else {
			call("DestroyWindow", h)
		}
	case 2:
		call("PostQuitMessage", 0)
	default:
		return call("DefWindowProcW", h, msg, w, l)
	}
	return 0
}
func bindJob() bool {
	job, _, _ := kernel.NewProc("CreateJobObjectW").Call(0, 0)
	if job == 0 {
		return false
	}
	// JOBOBJECT_EXTENDED_LIMIT_INFORMATION, x64. JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE.
	var limits struct {
		PerProcess, PerJob int64
		Flags              uint32
		Rest               [124]byte
	}
	limits.Flags = 0x2000
	ok, _, _ := kernel.NewProc("SetInformationJobObject").Call(job, 9, uintptr(unsafe.Pointer(&limits)), unsafe.Sizeof(limits))
	if ok == 0 {
		return false
	}
	ok, _, _ = kernel.NewProc("AssignProcessToJobObject").Call(job, ^uintptr(0))
	return ok != 0
}
func main() {
	runtime.LockOSThread()
	exePath, err := os.Executable()
	if err != nil || os.Getenv("LOCALAPPDATA") == "" {
		prompt("无法定位本机程序或用户数据目录", 48)
		return
	}
	base = filepath.Join(dataDirectory(), "tasks")
	installDir = filepath.Dir(exePath)
	exe = filepath.Join(installDir, "ossutil.exe")
	if strings.EqualFold(filepath.Base(exePath), "HuabioUploader.exe") || strings.EqualFold(filepath.Base(exePath), "OssUploader.exe") {
		next, err := selectedVersion(installDir, publicHex)
		if err == nil && next != "" {
			err = exec.Command(next).Start()
			if err == nil {
				return
			}
		}
		if err != nil {
			prompt("无法加载已安装更新，将打开原版。\n"+err.Error(), 48)
		}
	}
	mutex, _, e := kernel.NewProc("CreateMutexW").Call(0, 1, uintptr(unsafe.Pointer(wide("Local\\HuabioUploader-v1"))))
	if mutex == 0 || e == syscall.Errno(183) {
		prompt("请使用已打开的上传窗口", 64)
		return
	}
	if err := removeLegacyLauncher(installDir, exePath); err != nil {
		prompt("无法删除旧启动文件，请关闭其他上传窗口后删除 HuabioUploader.exe。\n"+err.Error(), 48)
	}
	if err := migrateDataDirectory(os.Getenv("LOCALAPPDATA")); err != nil {
		prompt("无法迁移到 OssUploader 数据目录。原文件已保留。\n"+err.Error(), 48)
		return
	}
	if err := migrateLegacyLog(base, installDir); err != nil {
		fmt.Fprintln(os.Stderr, "迁移旧日志:", err)
	}
	go maintainLogs(context.Background(), base)
	// Clear transient plaintext configs left by a prior forced shutdown.
	if entries, err := os.ReadDir(filepath.Dir(accountPath())); err == nil {
		for _, entry := range entries {
			if entry.IsDir() && strings.HasPrefix(entry.Name(), "session-") {
				os.RemoveAll(filepath.Join(filepath.Dir(accountPath()), entry.Name()))
			}
		}
	}
	// Child ossutil processes must stop even if the GUI is terminated unexpectedly.
	if !bindJob() {
		prompt("无法建立 Windows 进程组，已停止以避免后台残留上传。", 48)
		return
	}
	ole.NewProc("OleInitialize").Call(0)
	defer ole.NewProc("OleUninitialize").Call()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	cls := struct {
		Style                              uint32
		Proc                               uintptr
		ClsExtra, WinExtra                 int32
		Instance, Icon, Cursor, Background uintptr
		Menu, Name                         *uint16
	}{
		Proc: syscall.NewCallback(windowProc), Instance: instance, Cursor: call("LoadCursorW", 0, 32512), Background: 16, Name: wide("OssUploader"),
	}
	if call("RegisterClassW", uintptr(unsafe.Pointer(&cls))) == 0 {
		prompt("窗口类注册失败", 48)
		return
	}
	title := wide("Oss Uploader")
	win = call("CreateWindowExW", 0, ptr(cls.Name), ptr(title), 0xca0000, 0x80000000, 0x80000000, 778, 630, 0, 0, instance, 0)
	runtime.KeepAlive(cls)
	runtime.KeepAlive(title)
	if win == 0 {
		prompt("无法初始化窗口", 48)
		return
	}
	layout()
	call("SetTimer", win, 1, 150, 0)
	call("ShowWindow", win, 5)
	var msg [64]byte
	for {
		v := call("GetMessageW", uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0)
		if int32(v) <= 0 {
			break
		}
		if accountWindow != 0 && call("IsDialogMessageW", accountWindow, uintptr(unsafe.Pointer(&msg[0]))) != 0 {
			continue
		}
		if call("IsDialogMessageW", win, uintptr(unsafe.Pointer(&msg[0]))) == 0 {
			call("TranslateMessage", uintptr(unsafe.Pointer(&msg[0])))
			call("DispatchMessageW", uintptr(unsafe.Pointer(&msg[0])))
		}
	}
}

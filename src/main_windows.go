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
var gdi = syscall.NewLazyDLL("gdi32.dll")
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

var win, instance, font, heading, history, source, dest, suffix, suffixLabel, choose uintptr
var start, pause, phase, detail, logBox, folder, logs, sendLogs uintptr
var verifyBtn, repairBtn, receiptBtn, copyBtn uintptr
var stageLabels [3]uintptr
var stagePassed [2]bool
var base, exe, installDir, newTaskProfile string
var current Task
var ids []string
var cancel context.CancelFunc
var activeTransfer transferMode
var uploadReady, readOnlyBatch, receiptShown bool
var receipt *acceptance
var approvedPlan *repairPlan

const passedStatus = "已通过，请执行下一步"

type transferMode uint8

const (
	transferNone transferMode = iota
	transferUpload
	transferVerify
	transferRepair
)

type update struct {
	phase, detail string
	done          bool
	mode          transferMode
	uploadReady   bool
	readOnly      bool
	plan          *repairPlan
	receipt       *acceptance
}

var events = make(chan update, 128)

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
	h, _, _ := gdi.NewProc("CreateFontW").Call(uintptr(height), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, ptr(name))
	runtime.KeepAlive(name)
	return h
}
func layout() {
	font = makeFont(-16, 400)
	heading = makeFont(-21, 600)
	title := label("Oss Uploader", 24, 15, 260, 30)
	send(title, 0x30, heading, 1)
	label("v"+appVersion, 644, 20, 90, 22)
	setupMenu()

	label("上传数据", 24, 57, 110, 24)
	label("任务", 24, 96, 90, 22)
	history = control("COMBOBOX", "", 0x210003, 118, 91, 618, 220, 1)
	label("源文件夹", 24, 135, 90, 22)
	source = control("EDIT", "", 0x00810880, 118, 130, 430, 28, 0)
	choose = control("BUTTON", "选择目录并新建", 0x10000, 560, 127, 176, 34, 20)
	label("上传到", 24, 190, 90, 22)
	label("云存储根目录（固定）", 118, 164, 274, 22)
	suffixLabel = label("云存储文件夹", 404, 164, 332, 22)
	dest = control("EDIT", "", 0x00810880, 118, 186, 274, 28, 0)
	send(dest, 0x30, makeFont(-13, 400), 1)
	suffix = control("EDIT", "", 0x00810080, 404, 186, 332, 28, 3)
	send(suffix, 0xc5, 255, 0)
	control("STATIC", "", 0x10, 24, 229, 712, 2, 0)

	label("上传工作流", 24, 244, 200, 22)
	stepNames := []string{"1  上传", "2  复核", "3  通知验收人"}
	stepDetails := []string{"上传时请勿修改源文件", "检查云端文件是否齐全", "生成摘要，转发给客户"}
	for i, name := range stepNames {
		x := 24 + 241*i
		control("BUTTON", name, 7, x, 271, 230, 112, 0)
		stageLabels[i] = label("", x+12, 322, 208, 22)
		label(stepDetails[i], x+12, 295, 208, 22)
	}
	start = control("BUTTON", "开始上传", 0x10000, 36, 347, 206, 28, 4)
	verifyBtn = control("BUTTON", "开始复核", 0x10000, 277, 347, 206, 28, 12)
	receiptBtn = control("BUTTON", "生成验收摘要", 0x10000, 518, 347, 206, 28, 13)

	label("消息与输出", 24, 401, 150, 24)
	pause = control("BUTTON", "暂停", 0x10000, 644, 394, 92, 30, 5)
	phase = label("", 24, 433, 534, 26)
	send(phase, 0x30, heading, 1)
	repairBtn = control("BUTTON", "补传 / 重传…", 0x10000, 566, 428, 170, 33, 11)
	copyBtn = control("BUTTON", "复制摘要", 0x10000, 566, 428, 170, 33, 14)
	detail = label("", 24, 465, 712, 46)
	logBox = control("EDIT", "", 0x00a10844, 24, 506, 712, 103, 0)
	send(logBox, 0xc5, 0x7ffffffe, 0)

	control("STATIC", "", 0x10, 24, 621, 712, 2, 0)
	label("诊断与日志", 24, 645, 120, 24)
	folder = control("BUTTON", "任务目录", 0x10000, 148, 637, 112, 36, 6)
	logs = control("BUTTON", "本机日志", 0x10000, 270, 637, 112, 36, 7)
	sendLogs = control("BUTTON", "上传日志", 0x10000, 392, 637, 112, 36, 8)
	showHistory("")
}

func setupMenu() {
	menu := call("CreateMenu")
	addMenuItem(menu, 0, 21, "账号配置")
	addMenuItem(menu, 0, 9, "检查更新")
	call("SetMenu", win, menu)
}

func addMenuItem(menu, flags, id uintptr, text string) {
	name := wide(text)
	call("AppendMenuW", menu, flags, id, ptr(name))
	runtime.KeepAlive(name)
}

func enable(h uintptr, ok bool) {
	var n uintptr
	if ok {
		n = 1
	}
	call("EnableWindow", h, n)
}

func visible(h uintptr, ok bool) {
	var state uintptr
	if ok {
		state = 5
	}
	call("ShowWindow", h, state)
}

func buttons() {
	free := cancel == nil
	hasTask := current.ID != ""
	draft := hasTask && len(current.Files) == 0
	for _, h := range []uintptr{history, choose} {
		enable(h, free)
	}
	readOnly := uintptr(1)
	if free && draft {
		readOnly = 0
	}
	send(suffix, 0xcf, readOnly, 0) // EM_SETREADONLY
	switch {
	case free && draft:
		set(suffixLabel, "云存储文件夹（可编辑）")
	case hasTask:
		set(suffixLabel, "云存储文件夹（固定）")
	default:
		set(suffixLabel, "云存储文件夹")
	}
	enable(start, free && hasTask && !uploadReady)
	enable(verifyBtn, free && uploadReady)
	enable(receiptBtn, free && receipt != nil && !receiptShown)
	enable(pause, !free)
	enable(folder, hasTask)
	enable(sendLogs, free && hasTask)
	visible(repairBtn, free && approvedPlan != nil)
	visible(copyBtn, free && receipt != nil && receiptShown)
	menu := call("GetMenu", win)
	var menuFlags uintptr
	if !free {
		menuFlags = 1 // MF_GRAYED
	}
	for _, id := range []uintptr{9, 21} {
		call("EnableMenuItem", menu, id, menuFlags)
	}
	call("DrawMenuBar", win)

	uploadStatus, verifyStatus, notifyStatus := "待开始", "等待", "等待"
	uploadButton, verifyButton := "开始上传", "开始复核"
	if !draft && hasTask {
		uploadButton = "继续上传"
	}
	if uploadReady {
		uploadStatus, uploadButton, verifyStatus = passedStatus, "上传完成", "待开始"
	}
	if readOnlyBatch {
		uploadButton, verifyButton = "已载入", "只读复核"
	}
	switch activeTransfer {
	case transferUpload:
		uploadStatus = "上传中"
	case transferVerify:
		verifyStatus = "复核中"
	case transferRepair:
		verifyStatus = "修复并复核中"
	}
	if approvedPlan != nil {
		verifyStatus = "有差异"
	}
	if receipt != nil {
		verifyStatus, verifyButton, notifyStatus = passedStatus, "再次只读复核", "可生成摘要"
		if receiptShown {
			notifyStatus = "待发送"
		}
	}
	stagePassed = [2]bool{uploadStatus == passedStatus, verifyStatus == passedStatus}
	set(stageLabels[0], uploadStatus)
	set(stageLabels[1], verifyStatus)
	set(stageLabels[2], notifyStatus)
	set(start, uploadButton)
	set(verifyBtn, verifyButton)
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
	if len(ids) == 0 {
		display()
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

func display() {
	lines = nil
	set(logBox, "")
	set(source, current.Source)
	folderName := current.Folder
	if folderName == "" && len(current.Files) > 0 {
		folderName = current.ID + "/data"
	}
	if folderName != "" && !strings.HasSuffix(folderName, "/") {
		folderName += "/"
	}
	set(suffix, folderName)
	prefix := ""
	if current.ID != "" {
		prefix = "oss://" + current.bucketName() + "/" + current.rootPrefix()
	}
	set(dest, prefix)
	send(dest, 0xb1, 0, 0)
	set(phase, "等待选择文件夹")
	set(detail, "选择源文件夹并新建，或从任务列表继续。")
	uploadReady, readOnlyBatch = false, false
	receipt, receiptShown, approvedPlan = nil, false, nil
	if current.ID != "" {
		set(phase, "准备上传")
		set(detail, "核对目标地址后开始。上传期间请保持源文件不变。")
	}
	if len(current.Files) > 0 {
		b := Batch{Task: current, Dir: filepath.Join(base, current.ID)}
		var err error
		uploadReady, readOnlyBatch, err = b.verificationMode()
		set(phase, "已载入任务")
		switch {
		case err != nil:
			set(detail, err.Error())
		case readOnlyBatch:
			set(detail, fmt.Sprintf("已登记 %d 个文件。先执行只读复核；发现差异后可确认修复。", len(current.Files)))
		case uploadReady:
			set(detail, fmt.Sprintf("已登记 %d 个文件。请开始复核。", len(current.Files)))
		default:
			set(detail, fmt.Sprintf("已登记 %d 个文件。继续上传时跳过云端已有文件。", len(current.Files)))
		}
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
func worker(ctx context.Context, t Task, mode transferMode, plan *repairPlan) {
	unpin := pinLogs(logPath(base, t.ID), logPath(base, t.ID)+".1", logPath(base, t.ID)+".2", filepath.Join(base, t.ID, "reports"))
	defer unpin()
	j, err := openJournal(logPath(base, t.ID))
	if err != nil {
		events <- update{phase: "无法写入本机日志", detail: err.Error(), done: true, mode: mode}
		return
	}
	show := func(s, d string) {
		j.note(s, d)
		switch s {
		case "检查 ossutil":
			s, d = "正在准备", "检查上传工具。"
		case "上传引擎":
			return
		case "核对 OSS 路径和字节数":
			s = "正在检查云端文件"
		}
		events <- update{phase: s, detail: d}
	}
	b := Batch{Task: t, Dir: filepath.Join(base, t.ID), Show: show, Wait: 10 * time.Second, Log: j}
	e := update{done: true, mode: mode}
	show("检查 ossutil", "核对安装包内的 ossutil 2.4.1")
	c, cleanup, err := operationCLI(t.Profile, show)
	defer cleanup()
	c.LogDir = ossutilLogDir(base, t.ID)
	b.CLI = c
	if err == nil {
		j.record(entry{Event: "engine_v2"})
		show("上传引擎", "ossutil 2.4.1 · 传输 CRC64 校验")
		switch mode {
		case transferUpload:
			err = b.stageUpload(ctx)
		case transferVerify, transferRepair:
			e.plan, err = b.stageVerify(ctx, plan)
		}
	}
	if state, readOnly, statusErr := b.verificationMode(); statusErr == nil {
		e.uploadReady, e.readOnly = state, readOnly
	}
	switch {
	case ctx.Err() != nil:
		e.phase, e.detail = "已暂停", "可以继续当前任务。权限不足时，未完成的文件会从头重传。"
		e.plan = nil
	case err != nil:
		e.phase, e.detail = "未通过核验", err.Error()
		if mode == transferUpload {
			e.phase = "上传未完成"
		}
		if e.plan != nil && len(b.LastDiff.RemoteOnly) > 0 {
			e.detail += fmt.Sprintf(" 仅云端存在 %d 个对象，已保留。", len(b.LastDiff.RemoteOnly))
		}
	case mode == transferUpload && e.readOnly:
		e.phase, e.detail = "发现已有云端目录", "请先只读复核，再确认需要补传或替换的文件。"
	case mode == transferUpload:
		e.phase, e.detail = "上传阶段完成", "请开始复核，确认云端文件是否齐全。"
	default:
		summary := b.acceptance()
		e.receipt = &summary
		e.phase = "传输核验通过"
		e.detail = fmt.Sprintf("%d 个文件已通过复核。可以生成验收摘要并转发给客户。", summary.Files)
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
	for {
		select {
		case e := <-events:
			if e.done {
				cancel()
				cancel, activeTransfer = nil, transferNone
				if quit {
					call("DestroyWindow", win)
					return
				}
				if e.mode != transferNone {
					if len(current.Files) == 0 && current.ID != "" {
						if _, err := os.Stat(filepath.Join(base, current.ID, "task.json")); err == nil {
							saved := lines
							showHistory(current.ID)
							lines = saved
						}
					}
					uploadReady, readOnlyBatch = e.uploadReady, e.readOnly
					approvedPlan, receipt, receiptShown = e.plan, e.receipt, false
				}
				buttons()
			}
			set(phase, e.phase)
			set(detail, e.detail)
			if e.phase != "ossutil 正在传输" && !receiptShown {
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

func startTransfer(mode transferMode, plan *repairPlan) {
	ctx, stop := context.WithCancel(context.Background())
	cancel, activeTransfer = stop, mode
	receipt, receiptShown, approvedPlan = nil, false, nil
	set(logBox, strings.Join(lines, "\r\n"))
	buttons()
	go worker(ctx, current, mode, plan)
}

func ensureAccount() bool {
	if _, err := os.Stat(accountPath()); os.IsNotExist(err) {
		home, _ := os.UserHomeDir()
		if _, err = os.Stat(filepath.Join(home, ".ossutilconfig")); os.IsNotExist(err) {
			showAccount()
			return false
		}
	}
	return true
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
		}
	case 21:
		showAccount()
	case 20:
		dir := browse()
		if dir == "" {
			return
		}
		t, err := newTask(dir, newTaskProfile)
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
	case 4:
		if current.ID == "" || uploadReady || !ensureAccount() {
			return
		}
		if len(current.Files) == 0 {
			name, err := destinationFolder(get(suffix))
			if err != nil {
				prompt(err.Error(), 48)
				call("SetFocus", suffix)
				return
			}
			set(suffix, name+"/")
			current.Folder = name
			current.Profile = newTaskProfile
		}
		startTransfer(transferUpload, nil)
	case 12:
		if uploadReady && ensureAccount() {
			startTransfer(transferVerify, nil)
		}
	case 11:
		if approvedPlan != nil && ensureAccount() {
			showRepairPreview(current, approvedPlan)
		}
	case 13:
		if receipt != nil && !receiptShown {
			receiptShown = true
			set(phase, "验收摘要已生成")
			set(detail, "复制摘要后，通过平时使用的沟通渠道转发给客户。")
			set(logBox, receipt.text())
			send(logBox, 0xb1, 0, 0)
			buttons()
			call("SetFocus", copyBtn)
		}
	case 14:
		if receipt != nil && receiptShown {
			if err := copyText(receipt.text()); err != nil {
				set(detail, "无法访问剪贴板。可在下方选择摘要并按 Ctrl+C。")
				call("SetFocus", logBox)
				send(logBox, 0xb1, 0, ^uintptr(0))
			} else {
				set(detail, "已复制 · 待发送")
			}
		}
	case 5:
		if cancel != nil {
			cancel()
			enable(pause, false)
			set(phase, "正在停止 ossutil")
		}
	case 9:
		if !openShell(defaultDownloadPageURL) {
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
		ctx, stop := context.WithCancel(context.Background())
		cancel = stop
		buttons()
		go uploadLogs(ctx, current)
	case 6, 7:
		path := filepath.Join(base, current.ID)
		if id == 7 {
			path = filepath.Dir(logPath(base, current.ID))
		}
		if _, err := os.Stat(path); err != nil {
			prompt("该目录首次运行后创建。", 64)
			return
		}
		if !openShell(path) {
			prompt("无法打开 "+path, 48)
		}
	}
}

func openShell(target string) bool {
	path := wide(target)
	ok, _, _ := shell.NewProc("ShellExecuteW").Call(win, 0, ptr(path), 0, 0, 1)
	runtime.KeepAlive(path)
	return ok > 32
}

func copyText(text string) error {
	units, err := syscall.UTF16FromString(text)
	if err != nil {
		return err
	}
	handle, _, err := kernel.NewProc("GlobalAlloc").Call(2, uintptr(len(units))*2) // GMEM_MOVEABLE
	if handle == 0 {
		return err
	}
	defer func() {
		if handle != 0 {
			kernel.NewProc("GlobalFree").Call(handle)
		}
	}()
	buffer, _, err := kernel.NewProc("GlobalLock").Call(handle)
	if buffer == 0 {
		return err
	}
	kernel.NewProc("RtlMoveMemory").Call(buffer, ptr(&units[0]), uintptr(len(units))*2)
	runtime.KeepAlive(units)
	kernel.NewProc("GlobalUnlock").Call(handle)
	if call("OpenClipboard", win) == 0 {
		return fmt.Errorf("无法打开剪贴板")
	}
	defer call("CloseClipboard")
	if call("EmptyClipboard") == 0 || call("SetClipboardData", 13, handle) == 0 { // CF_UNICODETEXT
		return fmt.Errorf("无法写入剪贴板")
	}
	handle = 0 // The clipboard now owns the memory.
	return nil
}

func windowProc(h, msg, w, l uintptr) uintptr {
	switch msg {
	case 0x111:
		action(w&65535, w>>16)
	case 0x113:
		refresh()
	case 0x138: // WM_CTLCOLORSTATIC
		for i, passed := range stagePassed {
			if passed && l == stageLabels[i] {
				const buttonFace = 15 // COLOR_BTNFACE
				background := call("GetSysColor", buttonFace)
				green := uintptr(0x3d7413) // COLORREF for #13743D
				r, g, b := background&255, background>>8&255, background>>16&255
				if 299*r+587*g+114*b < 128000 {
					green = 0x9ddf89 // #89DF9D on a dark system background
				}
				gdi.NewProc("SetTextColor").Call(w, green)
				gdi.NewProc("SetBkColor").Call(w, background)
				return call("GetSysColorBrush", buttonFace)
			}
		}
		return call("DefWindowProcW", h, msg, w, l)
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
	win = call("CreateWindowExW", 0, ptr(cls.Name), ptr(title), 0xca0000, 0x80000000, 0x80000000, 778, 748, 0, 0, instance, 0)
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
		if repairWindow != 0 && call("IsDialogMessageW", repairWindow, uintptr(unsafe.Pointer(&msg[0]))) != 0 {
			continue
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

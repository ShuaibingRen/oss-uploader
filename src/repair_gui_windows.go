//go:build windows && amd64

package main

import (
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var repairPreviewReply chan bool
var repairPreviewCallback = syscall.NewCallback(repairPreviewProc)

func repairPreviewProc(window, message, w, l uintptr) uintptr {
	switch message {
	case 0x111: // WM_COMMAND
		switch w & 0xffff {
		case 1:
			repairPreviewReply <- true
			repairPreviewReply = nil
			call("DestroyWindow", window)
			return 0
		case 2:
			call("DestroyWindow", window)
			return 0
		}
	case 0x10: // WM_CLOSE
		call("DestroyWindow", window)
		return 0
	case 2: // WM_DESTROY
		if repairPreviewReply != nil {
			repairPreviewReply <- false
			repairPreviewReply = nil
		}
		enable(win, true)
		call("SetActiveWindow", win)
		return 0
	}
	return call("DefWindowProcW", window, message, w, l)
}

func showRepairPreview(req previewRequest) {
	name := wide("OssUploaderRepairPreview")
	class := struct {
		Style                              uint32
		Proc                               uintptr
		ClsExtra, WinExtra                 int32
		Instance, Icon, Cursor, Background uintptr
		Menu, Name                         *uint16
	}{Proc: repairPreviewCallback, Instance: instance, Cursor: call("LoadCursorW", 0, 32512), Background: 16, Name: name}
	call("RegisterClassW", uintptr(unsafe.Pointer(&class)))
	title := wide("确认补传缺失文件")
	window := call("CreateWindowExW", 1, ptr(name), ptr(title), 0xca0000,
		0x80000000, 0x80000000, 750, 533, win, 0, instance, 0)
	runtime.KeepAlive(name)
	runtime.KeepAlive(title)
	if window == 0 {
		req.reply <- false
		prompt("无法打开补传确认窗口", 48)
		return
	}
	repairPreviewReply = req.reply
	add := func(className, text string, style uintptr, x, y, width, height, id int) uintptr {
		classNameW, textW := wide(className), wide(text)
		h := call("CreateWindowExW", 0, ptr(classNameW), ptr(textW), style|0x50000000,
			uintptr(x), uintptr(y), uintptr(width), uintptr(height), window, uintptr(id), instance, 0)
		runtime.KeepAlive(classNameW)
		runtime.KeepAlive(textW)
		send(h, 0x30, font, 1)
		return h
	}
	text := fmt.Sprintf("源目录  %s\r\n目标  %s\r\n确认批次仍需保留在此目录，并暂停向该目录写入的其他上传。", req.source, req.target)
	add("STATIC", text, 0x80, 20, 16, 690, 78, 0)
	var preview strings.Builder
	fmt.Fprintf(&preview, "将补传的缺失文件（%d）\r\n", len(req.report.Missing))
	preview.WriteString(strings.Join(req.report.Missing, "\r\n"))
	fmt.Fprintf(&preview, "\r\n\r\n大小不同，仅提示（%d）\r\n", len(req.report.SizeMismatch))
	preview.WriteString(strings.Join(req.report.SizeMismatch, "\r\n"))
	list := add("EDIT", "", 0x00a10844, 20, 100, 690, 320, 0)
	if list == 0 {
		call("DestroyWindow", window)
		prompt("无法显示补传清单", 48)
		return
	}
	send(list, 0xc5, 0x7ffffffe, 0)
	set(list, preview.String())
	send(list, 0xb1, 0, 0)
	add("BUTTON", "确认补传", 0x10000, 450, 437, 120, 36, 1)
	back := add("BUTTON", "取消", 0x10000, 590, 437, 120, 36, 2)
	enable(win, false)
	call("ShowWindow", window, 5)
	call("SetFocus", back)
}

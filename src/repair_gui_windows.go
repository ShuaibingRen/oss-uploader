//go:build windows && amd64

package main

import (
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var repairWindow uintptr
var pendingRepair *repairPlan
var repairPreviewCallback = syscall.NewCallback(repairPreviewProc)

func repairPreviewProc(window, message, w, l uintptr) uintptr {
	switch message {
	case 0x111: // WM_COMMAND
		switch w & 0xffff {
		case 1:
			plan := pendingRepair
			call("DestroyWindow", window)
			startTransfer(transferRepair, plan)
			return 0
		case 2:
			call("DestroyWindow", window)
			return 0
		}
	case 0x10: // WM_CLOSE
		call("DestroyWindow", window)
		return 0
	case 2: // WM_DESTROY
		repairWindow, pendingRepair = 0, nil
		enable(win, true)
		call("SetActiveWindow", win)
		return 0
	}
	return call("DefWindowProcW", window, message, w, l)
}

func repairPreviewText(plan *repairPlan) string {
	var text strings.Builder
	fmt.Fprintf(&text, "将补传的缺失文件（%d）\r\n", len(plan.Missing))
	text.WriteString(strings.Join(plan.Missing, "\r\n"))
	fmt.Fprintf(&text, "\r\n\r\n将用本地文件替换的云端对象（%d）\r\n", len(plan.SizeDetails))
	for _, row := range plan.SizeDetails {
		fmt.Fprintf(&text, "%s\r\n    本地 %d 字节    云端 %d 字节\r\n", row.Path, row.LocalBytes, row.RemoteBytes)
	}
	if len(plan.RemoteOnly) > 0 {
		fmt.Fprintf(&text, "\r\n仅云端存在 %d 个对象，将保留。", len(plan.RemoteOnly))
	}
	return text.String()
}

func showRepairPreview(task Task, plan *repairPlan) {
	name, title := wide("OssUploaderRepairPreview"), wide("确认补传 / 重传")
	class := struct {
		Style                              uint32
		Proc                               uintptr
		ClsExtra, WinExtra                 int32
		Instance, Icon, Cursor, Background uintptr
		Menu, Name                         *uint16
	}{Proc: repairPreviewCallback, Instance: instance, Cursor: call("LoadCursorW", 0, 32512), Background: 16, Name: name}
	call("RegisterClassW", uintptr(unsafe.Pointer(&class)))
	repairWindow = call("CreateWindowExW", 1, ptr(name), ptr(title), 0xca0000,
		0x80000000, 0x80000000, 750, 515, win, 0, instance, 0)
	runtime.KeepAlive(name)
	runtime.KeepAlive(title)
	if repairWindow == 0 {
		prompt("无法打开确认窗口", 48)
		return
	}
	pendingRepair = plan
	add := func(className, text string, style uintptr, x, y, width, height, id int) uintptr {
		classNameW, textW := wide(className), wide(text)
		h := call("CreateWindowExW", 0, ptr(classNameW), ptr(textW), style|0x50000000,
			uintptr(x), uintptr(y), uintptr(width), uintptr(height), repairWindow, uintptr(id), instance, 0)
		runtime.KeepAlive(classNameW)
		runtime.KeepAlive(textW)
		send(h, 0x30, font, 1)
		return h
	}
	add("STATIC", "目标  "+task.target()+"\r\n确认该目录仍需接收这批数据。请先暂停向同一目录写入的其他工具。",
		0x80, 20, 16, 690, 65, 0)
	list := add("EDIT", "", 0x00a10844, 20, 87, 690, 309, 0)
	if list == 0 {
		call("DestroyWindow", repairWindow)
		prompt("无法显示差异清单", 48)
		return
	}
	send(list, 0xc5, 0x7ffffffe, 0)
	set(list, repairPreviewText(plan))
	send(list, 0xb1, 0, 0)
	add("BUTTON", "确认补传 / 重传", 0x10000, 416, 412, 158, 36, 1)
	back := add("BUTTON", "取消", 0x10001, 590, 412, 120, 36, 2)
	enable(win, false)
	call("ShowWindow", repairWindow, 5)
	call("SetFocus", back)
}

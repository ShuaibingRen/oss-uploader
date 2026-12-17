//go:build windows && amd64

package main

import (
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

type repairPreview struct {
	request previewRequest
	list    uintptr
}

var openRepairPreview *repairPreview
var repairPreviewCallback = syscall.NewCallback(repairPreviewProc)

func repairPreviewProc(window, message, w, l uintptr) uintptr {
	switch message {
	case 0x111: // WM_COMMAND
		switch w & 0xffff {
		case 1:
			preview := openRepairPreview
			if preview == nil {
				return 0
			}
			decision := previewDecision{approved: true}
			if len(preview.request.replacements) > 0 {
				decision.files = selectedReplacementFiles(preview.list, preview.request.replacements)
				if len(decision.files) == 0 {
					title, text := wide("重传大小异常文件"), wide("请先勾选要替换的文件。")
					call("MessageBoxW", window, ptr(text), ptr(title), 64)
					runtime.KeepAlive(title)
					runtime.KeepAlive(text)
					return 0
				}
			}
			preview.request.reply <- decision
			preview.request.reply = nil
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
		if openRepairPreview != nil && openRepairPreview.request.reply != nil {
			openRepairPreview.request.reply <- previewDecision{}
		}
		openRepairPreview = nil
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
	replacing := len(req.replacements) > 0
	windowTitle := "确认补传缺失文件"
	if replacing {
		windowTitle = "勾选要重传的大小异常文件"
	}
	title := wide(windowTitle)
	window := call("CreateWindowExW", 1, ptr(name), ptr(title), 0xca0000,
		0x80000000, 0x80000000, 750, 533, win, 0, instance, 0)
	runtime.KeepAlive(name)
	runtime.KeepAlive(title)
	if window == 0 {
		req.reply <- previewDecision{}
		prompt("无法打开文件确认窗口", 48)
		return
	}
	openRepairPreview = &repairPreview{request: req}
	add := func(className, text string, style uintptr, x, y, width, height, id int) uintptr {
		classNameW, textW := wide(className), wide(text)
		h := call("CreateWindowExW", 0, ptr(classNameW), ptr(textW), style|0x50000000,
			uintptr(x), uintptr(y), uintptr(width), uintptr(height), window, uintptr(id), instance, 0)
		runtime.KeepAlive(classNameW)
		runtime.KeepAlive(textW)
		send(h, 0x30, font, 1)
		return h
	}
	instruction := "确认批次仍需保留在此目录，并暂停向该目录写入的其他上传。"
	if replacing {
		instruction = "用本地原文件替换所选对象前，请先暂停向该目录写入的其他上传。"
	}
	text := fmt.Sprintf("源目录  %s\r\n目标  %s\r\n%s", req.source, req.target, instruction)
	add("STATIC", text, 0x80, 20, 16, 690, 78, 0)
	button := "确认补传"
	if replacing {
		button = "替换所选文件"
		if !initializeListView() {
			call("DestroyWindow", window)
			prompt("无法加载重传清单控件", 48)
			return
		}
		list := add("SysListView32", "", 0x00818009, 20, 100, 690, 320, 0)
		if list == 0 || !fillReplacementList(list, req.replacements) {
			call("DestroyWindow", window)
			prompt("无法显示重传清单", 48)
			return
		}
		openRepairPreview.list = list
	} else {
		var preview strings.Builder
		fmt.Fprintf(&preview, "将补传的缺失文件（%d）\r\n", len(req.report.Missing))
		preview.WriteString(strings.Join(req.report.Missing, "\r\n"))
		fmt.Fprintf(&preview, "\r\n\r\n大小不同（%d）\r\n", len(req.report.SizeMismatch))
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
	}
	add("BUTTON", button, 0x10000, 428, 437, 142, 36, 1)
	back := add("BUTTON", "取消", 0x10000, 590, 437, 120, 36, 2)
	enable(win, false)
	call("ShowWindow", window, 5)
	call("SetFocus", back)
}

func initializeListView() bool {
	commonControls := struct{ Size, Classes uint32 }{8, 1}
	result, _, _ := syscall.NewLazyDLL("comctl32.dll").NewProc("InitCommonControlsEx").Call(uintptr(unsafe.Pointer(&commonControls)))
	runtime.KeepAlive(&commonControls)
	return result != 0
}

func selectedReplacementFiles(list uintptr, rows []sizeDifference) []string {
	const getItemState, imageMask, checked = 0x102c, 0xf000, 0x2000
	var paths []string
	for i, row := range rows {
		if send(list, getItemState, uintptr(i), imageMask) == checked {
			paths = append(paths, row.Path)
		}
	}
	return paths
}

type replacementListItem struct {
	Mask                   uint32
	Item, Subitem          int32
	State, StateMask       uint32
	Text                   *uint16
	TextMax, Image         int32
	Param                  uintptr
	Indent, GroupID        int32
	ColumnCount            uint32
	Columns, ColumnFormats uintptr
	Group                  int32
}

func fillReplacementList(list uintptr, rows []sizeDifference) bool {
	const (
		setExtendedStyle = 0x1036
		insertColumnW    = 0x1061
		insertItemW      = 0x104d
		setItemTextW     = 0x1074
	)
	// LVS_EX_CHECKBOXES | LVS_EX_FULLROWSELECT | LVS_EX_LABELTIP.
	send(list, setExtendedStyle, 0, 0x4024)
	for i, column := range []struct {
		title        string
		width, align int32
	}{
		{"相对路径", 374, 0}, {"本地（字节）", 147, 1}, {"云端（字节）", 147, 1},
	} {
		data := struct {
			Mask                                                               uint32
			Format, Width                                                      int32
			Text                                                               *uint16
			TextMax, Subitem, Image, Order, MinWidth, DefaultWidth, IdealWidth int32
		}{Mask: 7, Format: column.align, Width: column.width, Text: wide(column.title)}
		result := send(list, insertColumnW, uintptr(i), uintptr(unsafe.Pointer(&data)))
		runtime.KeepAlive(&data)
		if int32(result) != int32(i) {
			return false
		}
	}

	for i, row := range rows {
		data := replacementListItem{Mask: 1, Item: int32(i), Text: wide(row.Path)}
		result := send(list, insertItemW, 0, uintptr(unsafe.Pointer(&data)))
		runtime.KeepAlive(&data)
		if int32(result) != int32(i) {
			return false
		}
		for col, size := range []int64{row.LocalBytes, row.RemoteBytes} {
			data.Subitem = int32(col + 1)
			data.Text = wide(fmt.Sprint(size))
			result = send(list, setItemTextW, uintptr(i), uintptr(unsafe.Pointer(&data)))
			runtime.KeepAlive(&data)
			if result == 0 {
				return false
			}
		}
	}
	return true
}

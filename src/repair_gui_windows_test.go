//go:build windows && amd64

package main

import (
	"runtime"
	"strings"
	"testing"
	"unsafe"
)

func TestRepairPreviewShowsBothActions(t *testing.T) {
	plan := &repairPlan{Diff: Diff{
		Missing:     []string{"实验/缺失.vsi"},
		SizeDetails: []sizeDifference{{"实验/异常.vsi", 800, 200}},
		RemoteOnly:  []string{"other.vsi"},
	}}
	preview := repairPreviewText(plan)
	for _, want := range []string{"实验/缺失.vsi", "实验/异常.vsi", "本地 800 字节", "云端 200 字节", "仅云端存在 1 个"} {
		if !strings.Contains(preview, want) {
			t.Errorf("preview omitted %q: %s", want, preview)
		}
	}
}

func TestWorkflowButtonsFollowCompletedSteps(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	class := wide("STATIC")
	win = call("CreateWindowExW", 0, ptr(class), 0, 0xca0000, 0, 0, 778, 748, 0, 0, 0, 0)
	runtime.KeepAlive(class)
	if win == 0 {
		t.Fatal("could not create a hidden test window")
	}
	defer call("DestroyWindow", win)
	base = t.TempDir()
	layout()
	enabled := func(h uintptr) bool { return call("IsWindowEnabled", h) != 0 }
	shown := func(h uintptr) bool {
		return call("GetWindowLongW", h, ^uintptr(15))&0x10000000 != 0 // GWL_STYLE, WS_VISIBLE
	}

	current = Task{ID: "HB-20260101-000000-0000000000000001", Folder: "test"}
	display()
	if get(suffix) != "test/" || get(suffixLabel) != "云存储文件夹（可编辑）" {
		t.Fatal("destination field did not include the trailing slash")
	}
	send(suffix, 0xb1, 4, 5) // Select only the trailing slash.
	empty := wide("")
	send(suffix, 0xc2, 1, ptr(empty)) // Replace the selection as an edit.
	runtime.KeepAlive(empty)
	if get(suffix) != "test" {
		t.Fatal("trailing slash could not be edited")
	}
	type windowRect struct{ Left, Top, Right, Bottom int32 }
	rect := func(h uintptr) windowRect {
		var result windowRect
		if call("GetWindowRect", h, uintptr(unsafe.Pointer(&result))) == 0 {
			t.Fatal("could not read control bounds")
		}
		return result
	}
	sourceRect, chooseRect := rect(source), rect(choose)
	if sourceRect.Top+sourceRect.Bottom != chooseRect.Top+chooseRect.Bottom || chooseRect.Left <= sourceRect.Right {
		t.Fatal("the choose button should sit beside the source folder")
	}
	destRect, suffixRect := rect(dest), rect(suffix)
	if suffixRect.Right-suffixRect.Left <= destRect.Right-destRect.Left {
		t.Fatal("the editable cloud folder should be wider than the fixed root")
	}
	if !enabled(start) || enabled(verifyBtn) || enabled(receiptBtn) || shown(repairBtn) || shown(copyBtn) {
		t.Fatal("incorrect action gates before uploading")
	}

	uploadReady = true
	buttons()
	if get(stageLabels[0]) != "已通过，请执行下一步" || stagePassed != [2]bool{true, false} {
		t.Fatal("the completed upload did not show the next step as a passed status")
	}
	if enabled(start) || !enabled(verifyBtn) || enabled(receiptBtn) || shown(repairBtn) || shown(copyBtn) {
		t.Fatal("incorrect action gates after uploading")
	}

	approvedPlan = &repairPlan{Diff: Diff{Missing: []string{"test.bin"}}}
	buttons()
	if !shown(repairBtn) || enabled(receiptBtn) || shown(copyBtn) {
		t.Fatal("verification differences should only unlock repair")
	}
	approvedPlan = nil
	receipt = &acceptance{TaskID: current.ID, Destination: current.target(), Files: 1}
	buttons()
	if get(stageLabels[1]) != "已通过，请执行下一步" || stagePassed != [2]bool{true, true} {
		t.Fatal("the completed verification did not show the next step as a passed status")
	}
	dc := call("GetDC", win)
	if dc == 0 {
		t.Fatal("could not get the test window device context")
	}
	defer call("ReleaseDC", win, dc)
	if windowProc(win, 0x138, dc, stageLabels[1]) == 0 {
		t.Fatal("the passed status did not supply a background brush")
	}
	color, _, _ := gdi.NewProc("GetTextColor").Call(dc)
	if r, g, b := color&255, color>>8&255, color>>16&255; g <= r || g <= b {
		t.Fatalf("passed status text should be green, got COLORREF %#x", color)
	}
	if !enabled(receiptBtn) || shown(copyBtn) {
		t.Fatal("copy must wait for summary generation")
	}
	action(13, 0)
	if enabled(receiptBtn) || !shown(copyBtn) || !strings.Contains(get(logBox), current.target()) {
		t.Fatal("generated summary was not presented and available for copying")
	}
}

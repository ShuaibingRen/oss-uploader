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
	if !shown(suffixSlash) || get(suffixSlash) != "/" || get(suffix) != "test" || get(suffixLabel) != "云存储文件夹（可编辑）" {
		t.Fatal("destination field did not show the folder and its fixed trailing slash")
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
	if !enabled(receiptBtn) || shown(copyBtn) {
		t.Fatal("copy must wait for summary generation")
	}
	action(13, 0)
	if enabled(receiptBtn) || !shown(copyBtn) || !strings.Contains(get(logBox), current.target()) {
		t.Fatal("generated summary was not presented and available for copying")
	}
}

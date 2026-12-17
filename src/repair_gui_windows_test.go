//go:build windows && amd64

package main

import (
	"runtime"
	"slices"
	"testing"
	"unsafe"
)

func TestReplacementCheckboxes(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if !initializeListView() {
		t.Fatal("could not initialize Windows list-view controls")
	}
	parentClass := wide("STATIC")
	host := call("CreateWindowExW", 0, ptr(parentClass), 0, 0x80000000, 0, 0, 700, 400, 0, 0, 0, 0)
	runtime.KeepAlive(parentClass)
	if host == 0 {
		t.Fatal("could not create test window")
	}
	defer call("DestroyWindow", host)
	listClass := wide("SysListView32")
	list := call("CreateWindowExW", 0, ptr(listClass), 0, 0x40000001, 0, 0, 690, 320, host, 0, 0, 0)
	runtime.KeepAlive(listClass)
	rows := []sizeDifference{{"keep.bin", 4, 1}, {"实验/替换.bin", 8, 2}}
	if list == 0 || !fillReplacementList(list, rows) {
		t.Fatal("could not load replacement rows in the Windows list view")
	}
	if len(selectedReplacementFiles(list, rows)) != 0 {
		t.Fatal("replacement rows checked by default")
	}
	const setItemState, imageMask, checked = 0x102b, 0xf000, 0x2000
	item := replacementListItem{StateMask: imageMask, State: checked}
	send(list, setItemState, 1, uintptr(unsafe.Pointer(&item)))
	runtime.KeepAlive(&item)
	if selected := selectedReplacementFiles(list, rows); !slices.Equal(selected, []string{"实验/替换.bin"}) {
		t.Fatalf("checkbox selection returned %v", selected)
	}
}

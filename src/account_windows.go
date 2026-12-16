//go:build windows && amd64

package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

type blob struct {
	Size uint32
	Data *byte
}

func protect(data []byte, decrypt bool) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("凭证为空")
	}
	input := blob{Size: uint32(len(data)), Data: &data[0]}
	var output blob
	name := "CryptProtectData"
	if decrypt {
		name = "CryptUnprotectData"
	}
	ok, _, err := syscall.NewLazyDLL("crypt32.dll").NewProc(name).Call(uintptr(unsafe.Pointer(&input)), 0, 0, 0, 0, 1, uintptr(unsafe.Pointer(&output)))
	runtime.KeepAlive(data)
	if ok == 0 {
		return nil, err
	}
	defer kernel.NewProc("LocalFree").Call(uintptr(unsafe.Pointer(output.Data)))
	return append([]byte(nil), unsafe.Slice(output.Data, output.Size)...), nil
}
func loadAccount() (Account, error) {
	var a Account
	data, err := os.ReadFile(accountPath())
	if err != nil {
		return a, err
	}
	data, err = protect(data, true)
	if err != nil {
		return a, errors.New("无法解密本机凭证，请在当前 Windows 用户下重新配置")
	}
	if err = json.Unmarshal(data, &a); err != nil {
		return Account{}, errors.New("凭证格式无效")
	}
	return a, a.validate()
}
func saveAccount(a Account) error {
	if err := a.validate(); err != nil {
		return err
	}
	data, err := json.Marshal(a)
	if err != nil {
		return err
	}
	data, err = protect(data, false)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(accountPath()), 0700); err != nil {
		return err
	}
	return save(accountPath(), data)
}

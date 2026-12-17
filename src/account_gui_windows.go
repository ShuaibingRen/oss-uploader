//go:build windows && amd64

package main

import (
	"context"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

var accountWindow uintptr
var accountFields [7]uintptr
var accountLegacyUpdateURL string
var accountLogLevel, accountCLIProfile uintptr

func accountControl(class, text string, style uintptr, x, y, w, h, id int) uintptr {
	return call("CreateWindowExW", 0, uintptr(unsafe.Pointer(wide(class))), uintptr(unsafe.Pointer(wide(text))), style|0x50000000, uintptr(x), uintptr(y), uintptr(w), uintptr(h), accountWindow, uintptr(id), instance, 0)
}
func accountProc(h, msg, w, l uintptr) uintptr {
	switch msg {
	case 0x111:
		id := w & 65535
		if id == 2 {
			call("DestroyWindow", h)
			return 0
		}
		if id == 4 && accountCLIProfile != 0 {
			newTaskProfile = strings.TrimSpace(get(accountCLIProfile))
			if current.ID != "" && len(current.Files) == 0 {
				current.Profile = newTaskProfile
			}
			call("DestroyWindow", h)
			set(phase, "已选择 ossutil 配置")
			set(detail, "此配置用于本次打开软件期间新建的任务。")
			return 0
		}
		if id == 1 || id == 3 {
			a := Account{AccessKeyID: get(accountFields[0]), Secret: get(accountFields[1]), Token: get(accountFields[2]), Region: get(accountFields[3]), Endpoint: get(accountFields[4]), Bucket: get(accountFields[5]), Prefix: get(accountFields[6]), UpdateURL: accountLegacyUpdateURL}
			a.LogLevel = "info"
			if send(accountLogLevel, 0x147, 0, 0) == 1 {
				a.LogLevel = "debug"
			}
			if err := saveAccount(a); err != nil {
				prompt(err.Error(), 48)
				return 0
			}
			newTaskProfile = ""
			if current.ID != "" && len(current.Files) == 0 {
				current.Profile = ""
				current.Bucket = a.bucketName()
				current.Prefix = a.rootPrefix()
				display()
			}
			call("DestroyWindow", h)
			if id == 3 {
				ctx, stop := context.WithCancel(context.Background())
				cancel = stop
				buttons()
				go func() {
					c, cleanup, err := operationCLI("", nil)
					if cleanup != nil {
						defer cleanup()
					}
					if err == nil {
						_, err = c.Run(ctx, "api", "list-objects-v2", "--bucket", a.bucketName(), "--prefix", a.rootPrefix(), "--max-keys", "1", "--output-format", "xml")
					}
					if err != nil {
						events <- update{phase: "连接测试失败", detail: err.Error(), done: true}
					} else {
						events <- update{phase: "连接测试通过", detail: "可列举授权目录。上传时按文件大小核验。", done: true}
					}
				}()
			} else {
				set(phase, "账号配置已保存")
				set(detail, "凭证由当前 Windows 用户加密保存。可选择目录开始上传。")
				buttons()
			}
		}
	case 0x10:
		call("DestroyWindow", h)
	case 2:
		accountWindow, accountCLIProfile = 0, 0
		enable(win, true)
		call("SetForegroundWindow", win)
	default:
		return call("DefWindowProcW", h, msg, w, l)
	}
	return 0
}
func showAccount() {
	if accountWindow != 0 {
		return
	}
	cls := struct {
		Style                              uint32
		Proc                               uintptr
		ClsExtra, WinExtra                 int32
		Instance, Icon, Cursor, Background uintptr
		Menu, Name                         *uint16
	}{Proc: syscall.NewCallback(accountProc), Instance: instance, Cursor: call("LoadCursorW", 0, 32512), Background: 16, Name: wide("HuabioAccount")}
	call("RegisterClassW", uintptr(unsafe.Pointer(&cls)))
	namedProfile := cliProfileAvailable()
	height, buttonY := uintptr(553), 448
	if namedProfile {
		height, buttonY = 601, 496
	}
	accountWindow = call("CreateWindowExW", 1, uintptr(unsafe.Pointer(cls.Name)), uintptr(unsafe.Pointer(wide("Oss Uploader 账号配置"))), 0xca0000, 0x80000000, 0x80000000, 718, height, win, 0, instance, 0)
	if accountWindow == 0 {
		prompt("无法打开配置窗口", 48)
		return
	}
	a, err := loadAccount()
	if err != nil && !os.IsNotExist(err) {
		prompt(err.Error(), 48)
	}
	accountLegacyUpdateURL = a.UpdateURL
	labels := []string{"AccessKey ID", "AccessKey Secret", "STS Token（可选）", "地域 ID", "Endpoint（可选）", "Bucket 名称", "目录前缀"}
	values := []string{a.AccessKeyID, a.Secret, a.Token, a.Region, a.Endpoint, a.bucketName(), a.rootPrefix()}
	for i, label := range labels {
		y := 24 + i*45
		h := accountControl("STATIC", label, 0, 20, y+4, 185, 28, 0)
		send(h, 0x30, font, 1)
		style := uintptr(0x00810080)
		if i == 1 || i == 2 {
			style |= 0x20
		}
		accountFields[i] = accountControl("EDIT", values[i], style, 210, y, 465, 28, 10+i)
		send(accountFields[i], 0x30, font, 1)
		send(accountFields[i], 0xc5, 1023, 0)
	}
	h := accountControl("STATIC", "ossutil 日志级别", 0, 20, 344, 185, 28, 0)
	send(h, 0x30, font, 1)
	accountLogLevel = accountControl("COMBOBOX", "", 0x210003, 210, 340, 465, 120, 30)
	send(accountLogLevel, 0x30, font, 1)
	for _, value := range []string{"info（默认）", "debug（详细 HTTP 日志）"} {
		send(accountLogLevel, 0x143, 0, uintptr(unsafe.Pointer(wide(value))))
	}
	selected := uintptr(0)
	if a.loggingLevel() == "debug" {
		selected = 1
	}
	send(accountLogLevel, 0x14e, selected, 0)
	h = accountControl("STATIC", "上传诊断包保留文件路径，凭证和签名会脱敏。", 0, 20, 392, 650, 30, 0)
	send(h, 0x30, font, 1)
	if namedProfile {
		h = accountControl("STATIC", "ossutil 配置名称", 0, 20, 441, 185, 28, 0)
		send(h, 0x30, font, 1)
		accountCLIProfile = accountControl("EDIT", newTaskProfile, 0x00810080, 210, 436, 310, 28, 31)
		send(accountCLIProfile, 0x30, font, 1)
		h = accountControl("BUTTON", "使用 CLI 配置", 0x10000, 535, 432, 140, 36, 4)
		send(h, 0x30, font, 1)
	}
	for i, label := range []string{"保存", "保存并测试", "取消"} {
		ids := []int{1, 3, 2}
		h := accountControl("BUTTON", label, 0x10000, 290+i*130, buttonY, 120, 36, ids[i])
		send(h, 0x30, font, 1)
	}
	enable(win, false)
	call("ShowWindow", accountWindow, 5)
	call("SetFocus", accountFields[0])
}

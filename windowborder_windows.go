//go:build windows

package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	dwmapiDLL             = windows.NewLazySystemDLL("dwmapi.dll")
	dwmSetWindowAttribute = dwmapiDLL.NewProc("DwmSetWindowAttribute")
)

// removeWindowBorder 去掉 Win11 窗口的 1px 描边，保留 DWM 阴影与圆角。
func removeWindowBorder(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	const (
		dwmwaBorderColor = 34
		dwmColorNone     = 0xFFFFFFFE
	)
	color := uint32(dwmColorNone)
	_, _, _ = dwmSetWindowAttribute.Call(hwnd, dwmwaBorderColor, uintptr(unsafe.Pointer(&color)), unsafe.Sizeof(color))
}

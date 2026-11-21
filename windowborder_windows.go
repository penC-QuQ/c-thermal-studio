//go:build windows

package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	dwmapiDLL             = windows.NewLazySystemDLL("dwmapi.dll")
	dwmSetWindowAttribute = dwmapiDLL.NewProc("DwmSetWindowAttribute")
	ntdllDLL              = windows.NewLazySystemDLL("ntdll.dll")
	rtlGetVersion         = ntdllDLL.NewProc("RtlGetVersion")
)

type osVersionInfoExW struct {
	OSVersionInfoSize uint32
	MajorVersion      uint32
	MinorVersion      uint32
	BuildNumber       uint32
	PlatformID        uint32
	CSDVersion        [128]uint16
	ServicePackMajor  uint16
	ServicePackMinor  uint16
	SuiteMask         uint16
	ProductType       byte
	Reserved          byte
}

// windowsBuild 返回真实系统 build 号，绕过兼容性清单对 GetVersionEx 的改写。
func windowsBuild() (uint32, bool) {
	info := osVersionInfoExW{OSVersionInfoSize: uint32(unsafe.Sizeof(osVersionInfoExW{}))}
	status, _, _ := rtlGetVersion.Call(uintptr(unsafe.Pointer(&info)))
	if status != 0 {
		return 0, false
	}
	return info.BuildNumber, true
}

// removeWindowBorder 去掉 Win11 窗口的 1px 描边，保留 DWM 阴影与圆角。
// DWMWA_BORDER_COLOR 从 Windows 11 (build 22000) 起才生效；Win10 上该属性无效，
// 保持系统默认描边，不引入 SetWindowRgn 等会破坏 DWM 阴影的 hack。
func removeWindowBorder(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	build, ok := windowsBuild()
	if !ok || build < 22000 {
		return
	}
	const (
		dwmwaBorderColor = 34
		dwmColorNone     = 0xFFFFFFFE
	)
	color := uint32(dwmColorNone)
	_, _, _ = dwmSetWindowAttribute.Call(hwnd, dwmwaBorderColor, uintptr(unsafe.Pointer(&color)), unsafe.Sizeof(color))
}

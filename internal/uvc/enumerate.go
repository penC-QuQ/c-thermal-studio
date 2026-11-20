//go:build windows

package uvc

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Enumerate 通过 Media Foundation 枚举系统视频采集设备。
func Enumerate() ([]Device, error) {
	type result struct {
		devices []Device
		err     error
	}
	ch := make(chan result, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		devices, err := enumerateLocked()
		ch <- result{devices: devices, err: err}
	}()
	select {
	case r := <-ch:
		return r.devices, r.err
	case <-time.After(10 * time.Second):
		return nil, errors.New("枚举 UVC 摄像头超时，Media Foundation 未响应")
	}
}

// OpenDefault 打开 FriendlyName 含 C-thermal 的 UVC 摄像头。
func OpenDefault() (*Camera, error) {
	devices, err := Enumerate()
	if err != nil {
		return nil, err
	}
	for _, d := range devices {
		name := strings.ToLower(d.Name)
		path := strings.ToLower(d.Path)
		if strings.Contains(name, "c-thermal") || strings.Contains(path, "vid_ffe7&pid_0721") {
			return Open(d)
		}
	}
	return nil, fmt.Errorf("未找到 C-thermal UVC 摄像头（已枚举 %d 个视频设备），请检查设备连接", len(devices))
}

func enumerateLocked() ([]Device, error) {
	coInit, err := coInitialize()
	if err != nil {
		return nil, err
	}
	defer func() {
		if coInit {
			coUninitialize()
		}
	}()
	if err := mfStartup(); err != nil {
		return nil, err
	}
	defer mfShutdown()
	return enumerateRaw()
}

func enumerateRaw() ([]Device, error) {
	attrs, err := mfCreateAttributes(4)
	if err != nil {
		return nil, err
	}
	defer comRelease(attrs)
	if hr := attrsSetGUID(attrs, &guidDeviceSourceType, &guidDeviceSourceTypeVidcap); hr.failed() {
		return nil, hresultError("IMFAttributes.SetGUID(MF_DEVSOURCE_ATTRIBUTE_SOURCE_TYPE)", hr)
	}

	arr, count, err := enumDeviceSources(attrs)
	if err != nil {
		return nil, err
	}
	if count == 0 || arr == nil {
		return nil, nil
	}
	defer coTaskMemFree(uintptr(arr))

	activates := unsafe.Slice((*unsafe.Pointer)(arr), int(count))
	devices := make([]Device, 0, count)
	for _, activate := range activates {
		if activate == nil {
			continue
		}
		name := deviceAttributeString(activate, &guidDeviceSourceFriendlyName)
		path := deviceAttributeString(activate, &guidDeviceSourceVidcapSymbolicLink)
		comRelease(activate)
		devices = append(devices, Device{Name: name, Path: path})
	}
	return devices, nil
}

func deviceAttributeString(obj unsafe.Pointer, key *guid) string {
	var value *uint16
	var length uint32
	hr := comCall(obj, mfAttrGetAllocatedString,
		uintptr(unsafe.Pointer(key)),
		uintptr(unsafe.Pointer(&value)),
		uintptr(unsafe.Pointer(&length)))
	runtime.KeepAlive(&value)
	runtime.KeepAlive(&length)
	if hr.failed() || value == nil {
		return ""
	}
	s := windows.UTF16PtrToString(value)
	coTaskMemFree(uintptr(unsafe.Pointer(value)))
	return s
}

func mfCreateAttributes(initial uint32) (unsafe.Pointer, error) {
	var attrs unsafe.Pointer
	if _, err := callHR(fnMFCreateAttributes, "MFCreateAttributes",
		uintptr(unsafe.Pointer(&attrs)), uintptr(initial)); err != nil {
		return nil, err
	}
	runtime.KeepAlive(&attrs)
	if attrs == nil {
		return nil, errors.New("MFCreateAttributes 返回空属性对象")
	}
	return attrs, nil
}

func attrsSetGUID(obj unsafe.Pointer, key, value *guid) hresult {
	hr := comCall(obj, mfAttrSetGUID,
		uintptr(unsafe.Pointer(key)),
		uintptr(unsafe.Pointer(value)))
	runtime.KeepAlive(key)
	runtime.KeepAlive(value)
	return hr
}

func attrsSetUINT64(obj unsafe.Pointer, key *guid, value uint64) hresult {
	hr := comCall(obj, mfAttrSetUINT64,
		uintptr(unsafe.Pointer(key)),
		uintptr(value))
	runtime.KeepAlive(key)
	return hr
}

func attrsGetUINT64(obj unsafe.Pointer, key *guid) (uint64, hresult) {
	var value uint64
	hr := comCall(obj, mfAttrGetUINT64,
		uintptr(unsafe.Pointer(key)),
		uintptr(unsafe.Pointer(&value)))
	runtime.KeepAlive(&value)
	return value, hr
}

func attrsGetGUID(obj unsafe.Pointer, key *guid) (guid, hresult) {
	var value guid
	hr := comCall(obj, mfAttrGetGUID,
		uintptr(unsafe.Pointer(key)),
		uintptr(unsafe.Pointer(&value)))
	runtime.KeepAlive(&value)
	return value, hr
}

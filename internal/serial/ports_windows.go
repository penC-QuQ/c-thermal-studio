//go:build windows

package serial

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	digcfPresent          = 0x00000002
	digcfDeviceInterface  = 0x00000010
	dicsFlagGlobal        = 0x00000001
	diregDev              = 0x00000001
	keyRead               = 0x00020019
	regMultiSZ            = 7
	comPortInterfaceGUID  = "{86E0D1E0-8089-11D0-9CE4-08003E301F73}"
	devicePropertyBufSize = 512
)

var (
	setupapiDLL = windows.NewLazySystemDLL("setupapi.dll")

	procSetupDiGetClassDevsW              = setupapiDLL.NewProc("SetupDiGetClassDevsW")
	procSetupDiEnumDeviceInfo             = setupapiDLL.NewProc("SetupDiEnumDeviceInfo")
	procSetupDiOpenDevRegKey              = setupapiDLL.NewProc("SetupDiOpenDevRegKey")
	procSetupDiGetDeviceRegistryPropertyW = setupapiDLL.NewProc("SetupDiGetDeviceRegistryPropertyW")
	procSetupDiDestroyDeviceInfoList      = setupapiDLL.NewProc("SetupDiDestroyDeviceInfoList")
	guidDevInterfaceComPort               = mustGUID(comPortInterfaceGUID)
)

type spDevInfoData struct {
	cbSize    uint32
	classGUID windows.GUID
	devInst   uint32
	reserved  uintptr
}

// ListPorts 枚举当前存在的串口设备，按设备名排序并去重。
func ListPorts() ([]PortInfo, error) {
	if err := setupapiDLL.Load(); err != nil {
		return nil, fmt.Errorf("加载 setupapi.dll 失败: %w", err)
	}

	handle, _, callErr := procSetupDiGetClassDevsW.Call(
		uintptr(unsafe.Pointer(&guidDevInterfaceComPort)),
		0,
		0,
		uintptr(digcfPresent|digcfDeviceInterface),
	)
	if windows.Handle(handle) == windows.InvalidHandle {
		return nil, fmt.Errorf("SetupDiGetClassDevsW 失败: %w", winErrorOr(callErr))
	}
	infoSet := windows.Handle(handle)
	defer procSetupDiDestroyDeviceInfoList.Call(handle)

	var ports []PortInfo
	seen := make(map[string]bool)

	for index := uint32(0); ; index++ {
		var devInfo spDevInfoData
		devInfo.cbSize = uint32(unsafe.Sizeof(devInfo))

		r, _, enumErr := procSetupDiEnumDeviceInfo.Call(
			handle,
			uintptr(index),
			uintptr(unsafe.Pointer(&devInfo)),
		)
		if r == 0 {
			err := winCallError(enumErr)
			if err == nil || errors.Is(err, windows.ERROR_NO_MORE_ITEMS) {
				break
			}
			return nil, fmt.Errorf("SetupDiEnumDeviceInfo 失败: %w", err)
		}

		device, err := devicePortName(infoSet, &devInfo)
		if err != nil || device == "" {
			continue
		}
		device = strings.TrimSpace(device)
		key := strings.ToUpper(device)
		if seen[key] {
			continue
		}

		description, _ := devicePropertyString(infoSet, &devInfo, windows.SPDRP_FRIENDLYNAME)
		if description == "" {
			description, _ = devicePropertyString(infoSet, &devInfo, windows.SPDRP_DEVICEDESC)
		}
		hwid, _ := devicePropertyString(infoSet, &devInfo, windows.SPDRP_HARDWAREID)

		seen[key] = true
		ports = append(ports, PortInfo{
			Device:      device,
			Description: description,
			HWID:        hwid,
		})
	}

	sort.Slice(ports, func(i, j int) bool { return ports[i].Device < ports[j].Device })
	return ports, nil
}

func mustGUID(raw string) windows.GUID {
	guid, err := windows.GUIDFromString(raw)
	if err != nil {
		panic(err)
	}
	return guid
}

func devicePortName(infoSet windows.Handle, devInfo *spDevInfoData) (string, error) {
	key, _, callErr := procSetupDiOpenDevRegKey.Call(
		uintptr(infoSet),
		uintptr(unsafe.Pointer(devInfo)),
		dicsFlagGlobal,
		0,
		diregDev,
		keyRead,
	)
	if windows.Handle(key) == windows.InvalidHandle {
		return "", winErrorOr(callErr)
	}
	regKey := windows.Handle(key)
	defer windows.RegCloseKey(regKey)

	name, err := windows.UTF16PtrFromString("PortName")
	if err != nil {
		return "", err
	}

	var regType, size uint32
	if err := windows.RegQueryValueEx(regKey, name, nil, &regType, nil, &size); err != nil {
		return "", err
	}
	if size < 2 {
		return "", nil
	}

	buf := make([]uint16, size/2)
	if err := windows.RegQueryValueEx(regKey, name, nil, &regType, (*byte)(unsafe.Pointer(&buf[0])), &size); err != nil {
		return "", err
	}
	return strings.TrimRight(windows.UTF16ToString(buf), "\x00"), nil
}

func devicePropertyString(infoSet windows.Handle, devInfo *spDevInfoData, property windows.SPDRP) (string, error) {
	size := uint32(devicePropertyBufSize)
	for {
		buf := make([]uint16, size/2)
		var regType, required uint32

		r, _, callErr := procSetupDiGetDeviceRegistryPropertyW.Call(
			uintptr(infoSet),
			uintptr(unsafe.Pointer(devInfo)),
			uintptr(property),
			uintptr(unsafe.Pointer(&regType)),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(size),
			uintptr(unsafe.Pointer(&required)),
		)
		if r != 0 {
			return decodeDeviceProperty(buf, regType), nil
		}

		err := winCallError(callErr)
		if errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) && required > size {
			size = required
			continue
		}
		return "", err
	}
}

func decodeDeviceProperty(buf []uint16, regType uint32) string {
	if regType != regMultiSZ {
		return windows.UTF16ToString(buf)
	}

	var parts []string
	for i := 0; i < len(buf); {
		if buf[i] == 0 {
			break
		}
		end := i
		for end < len(buf) && buf[end] != 0 {
			end++
		}
		parts = append(parts, windows.UTF16ToString(buf[i:end]))
		i = end + 1
	}
	return strings.Join(parts, " ")
}

func winCallError(err error) error {
	if err == nil {
		return nil
	}
	var errno syscall.Errno
	if errors.As(err, &errno) && errno == 0 {
		return nil
	}
	return err
}

func winErrorOr(err error) error {
	if e := winCallError(err); e != nil {
		return e
	}
	return windows.ERROR_GEN_FAILURE
}

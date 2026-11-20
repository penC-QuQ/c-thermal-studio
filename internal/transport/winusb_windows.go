//go:build windows

package transport

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	digcfPresent           = 0x00000002
	digcfDeviceInterface   = 0x00000010
	vendorRequestDeviceOut = 0x40
	pipeTransferTimeout    = 0x03
	sessionPipeTimeoutLen  = 4
)

var (
	setupapiDLL = windows.NewLazySystemDLL("setupapi.dll")
	winusbDLL   = windows.NewLazySystemDLL("winusb.dll")

	procSetupDiGetClassDevsW            = setupapiDLL.NewProc("SetupDiGetClassDevsW")
	procSetupDiEnumDeviceInterfaces     = setupapiDLL.NewProc("SetupDiEnumDeviceInterfaces")
	procSetupDiGetDeviceInterfaceDetail = setupapiDLL.NewProc("SetupDiGetDeviceInterfaceDetailW")
	procSetupDiDestroyDeviceInfoList    = setupapiDLL.NewProc("SetupDiDestroyDeviceInfoList")

	procWinUsbInitialize          = winusbDLL.NewProc("WinUsb_Initialize")
	procWinUsbFree                = winusbDLL.NewProc("WinUsb_Free")
	procWinUsbWritePipe           = winusbDLL.NewProc("WinUsb_WritePipe")
	procWinUsbReadPipe            = winusbDLL.NewProc("WinUsb_ReadPipe")
	procWinUsbFlushPipe           = winusbDLL.NewProc("WinUsb_FlushPipe")
	procWinUsbAbortPipe           = winusbDLL.NewProc("WinUsb_AbortPipe")
	procWinUsbSetPipePolicy       = winusbDLL.NewProc("WinUsb_SetPipePolicy")
	procWinUsbControlTransfer     = winusbDLL.NewProc("WinUsb_ControlTransfer")
	procWinUsbGetOverlappedResult = winusbDLL.NewProc("WinUsb_GetOverlappedResult")
)

type winusbSetupPacket struct {
	RequestType byte
	Request     byte
	Value       uint16
	Index       uint16
	Length      uint16
}

type spDeviceInterfaceData struct {
	cbSize             uint32
	interfaceClassGUID windows.GUID
	flags              uint32
	reserved           uintptr
}

// WinUSBTransport 是基于 SetupAPI 与 WinUSB 的纯 Go 设备传输实现。
type WinUSBTransport struct {
	vid           uint16
	pid           uint16
	attachSession bool
	timeoutMS     uint32

	lifecycleMu sync.Mutex
	mu          sync.RWMutex
	file        windows.Handle
	usb         windows.Handle
	opened      bool
	session     *sessionKeeper
}

// NewWinUSB 创建传输实例，零值字段回落到默认 VID/PID、会话与超时配置。
func NewWinUSB(opts Options) *WinUSBTransport {
	t := &WinUSBTransport{
		vid:           opts.VID,
		pid:           opts.PID,
		attachSession: true,
		timeoutMS:     opts.TimeoutMS,
	}
	if t.vid == 0 {
		t.vid = DefaultVID
	}
	if t.pid == 0 {
		t.pid = DefaultPID
	}
	if opts.AttachSession != nil {
		t.attachSession = *opts.AttachSession
	}
	if t.timeoutMS == 0 {
		t.timeoutMS = DefaultPipeTimeoutMS
	}
	return t
}

// FindDevicePath 枚举 WinUSB 与 USB 设备接口，返回匹配 VID/PID 的设备路径。
func (t *WinUSBTransport) FindDevicePath() (string, error) {
	if err := setupapiDLL.Load(); err != nil {
		return "", fmt.Errorf("加载 setupapi.dll 失败: %w", err)
	}

	vidTag := fmt.Sprintf("vid_%04x", t.vid)
	pidTag := fmt.Sprintf("pid_%04x", t.pid)
	var errs []error

	for _, raw := range []string{ThermalWinUSBGUID, USBDeviceGUID} {
		guid, err := windows.GUIDFromString(raw)
		if err != nil {
			errs = append(errs, fmt.Errorf("解析 GUID %s 失败: %w", raw, err))
			continue
		}
		path, err := findDevicePath(guid, vidTag, pidTag)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if path != "" {
			return path, nil
		}
	}

	errs = append([]error{fmt.Errorf("未找到 VID 0x%04X / PID 0x%04X 设备", t.vid, t.pid)}, errs...)
	return "", errors.Join(errs...)
}

// Open 打开设备、配置管道并启动会话心跳，重复调用直接返回 nil。
func (t *WinUSBTransport) Open() error {
	t.lifecycleMu.Lock()
	defer t.lifecycleMu.Unlock()

	t.mu.RLock()
	opened := t.opened
	t.mu.RUnlock()
	if opened {
		return nil
	}

	if err := winusbDLL.Load(); err != nil {
		return fmt.Errorf("加载 winusb.dll 失败: %w", err)
	}

	file, usb, err := t.connect()
	if err != nil {
		return err
	}

	var keeper *sessionKeeper
	if t.attachSession {
		keeper = newSessionKeeper(SessionHeartbeatInterval, t.sendSession)
	}

	t.mu.Lock()
	t.file = file
	t.usb = usb
	t.opened = true
	t.session = keeper
	t.mu.Unlock()

	if keeper != nil {
		keeper.start(context.Background())
	}
	return nil
}

// Close 停心跳、发送会话 DETACH，并释放 WinUSB 与文件句柄。
func (t *WinUSBTransport) Close() error {
	t.lifecycleMu.Lock()
	defer t.lifecycleMu.Unlock()

	t.mu.Lock()
	keeper := t.session
	t.session = nil
	t.mu.Unlock()

	var errs []error
	if keeper != nil {
		if err := keeper.stop(); err != nil {
			errs = append(errs, fmt.Errorf("发送会话 DETACH 失败: %w", err))
		}
	}

	t.mu.Lock()
	if !t.opened {
		t.mu.Unlock()
		return errors.Join(errs...)
	}
	t.opened = false
	usb := t.usb
	file := t.file
	t.usb = 0
	t.file = windows.InvalidHandle
	t.mu.Unlock()

	if usb != 0 {
		if r, _, callErr := procWinUsbFree.Call(uintptr(usb)); r == 0 {
			if err := winErrorOr(callErr); err != nil {
				errs = append(errs, fmt.Errorf("WinUsb_Free 失败: %w", err))
			}
		}
	}
	if file != 0 && file != windows.InvalidHandle {
		if err := windows.CloseHandle(file); err != nil {
			errs = append(errs, fmt.Errorf("关闭设备文件句柄失败: %w", err))
		}
	}
	return errors.Join(errs...)
}

// WritePipe 向指定 bulk OUT 端点写入完整数据。
func (t *WinUSBTransport) WritePipe(ep byte, data []byte) error {
	if len(data) == 0 {
		return fmt.Errorf("写管道 0x%02X 的数据为空", ep)
	}

	t.mu.RLock()
	defer t.mu.RUnlock()
	if !t.opened {
		return fmt.Errorf("写管道 0x%02X 失败: 设备未打开", ep)
	}

	n, err := winUsbWrite(t.usb, ep, data)
	if err != nil {
		return fmt.Errorf("写管道 0x%02X 失败: %w", ep, err)
	}
	if n != len(data) {
		return fmt.Errorf("写管道 0x%02X 数据不完整: 期望 %d 字节, 实际 %d 字节", ep, len(data), n)
	}
	return nil
}

// ReadPipe 从指定 bulk IN 端点读取数据，短包按实际长度返回。
func (t *WinUSBTransport) ReadPipe(ep byte, maxLen int) ([]byte, error) {
	if maxLen <= 0 {
		return nil, fmt.Errorf("读管道 0x%02X 的长度无效: %d", ep, maxLen)
	}

	t.mu.RLock()
	defer t.mu.RUnlock()
	if !t.opened {
		return nil, fmt.Errorf("读管道 0x%02X 失败: 设备未打开", ep)
	}

	buf := make([]byte, maxLen)
	n, err := winUsbRead(t.usb, ep, buf)
	if err != nil {
		return nil, fmt.Errorf("读管道 0x%02X 失败: %w", ep, err)
	}
	return buf[:n], nil
}

// FlushPipes 中止并清空指定端点，不传参数时清空 0x85 与 0x86。
func (t *WinUSBTransport) FlushPipes(eps ...byte) error {
	if len(eps) == 0 {
		eps = []byte{0x85, 0x86}
	}

	t.mu.RLock()
	defer t.mu.RUnlock()
	if !t.opened {
		return fmt.Errorf("刷新管道失败: 设备未打开")
	}

	var errs []error
	for _, ep := range eps {
		if r, _, callErr := procWinUsbAbortPipe.Call(uintptr(t.usb), uintptr(ep)); r == 0 {
			if err := winErrorOr(callErr); err != nil {
				errs = append(errs, fmt.Errorf("WinUsb_AbortPipe 0x%02X 失败: %w", ep, err))
			}
		}
		if r, _, callErr := procWinUsbFlushPipe.Call(uintptr(t.usb), uintptr(ep)); r == 0 {
			if err := winErrorOr(callErr); err != nil {
				errs = append(errs, fmt.Errorf("WinUsb_FlushPipe 0x%02X 失败: %w", ep, err))
			}
		}
	}
	return errors.Join(errs...)
}

// ControlWrite 发送无数据的 EP0 厂商控制请求。
func (t *WinUSBTransport) ControlWrite(request byte, value, index uint16) error {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if !t.opened {
		return fmt.Errorf("EP0 厂商请求 0x%02X 失败: 设备未打开", request)
	}
	return t.controlWriteLocked(request, value, index)
}

func (t *WinUSBTransport) controlWriteLocked(request byte, value, index uint16) error {
	packet := winusbSetupPacket{
		RequestType: vendorRequestDeviceOut,
		Request:     request,
		Value:       value,
		Index:       index,
	}
	var transferred uint32
	if err := winUsbControl(t.usb, packet, nil, 0, &transferred); err != nil {
		return fmt.Errorf("EP0 厂商请求 0x%02X 失败: %w", request, err)
	}
	return nil
}

func (t *WinUSBTransport) sendSession(op uint16) error {
	return t.ControlWrite(SessionRequestCode, op, 0)
}

func (t *WinUSBTransport) connect() (windows.Handle, windows.Handle, error) {
	var lastErr error

	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			time.Sleep(200 * time.Millisecond)
		}

		path, err := t.FindDevicePath()
		if err != nil {
			lastErr = err
			continue
		}

		file, err := openDeviceFile(path)
		if err != nil {
			lastErr = err
			continue
		}

		var usb windows.Handle
		if r, _, callErr := procWinUsbInitialize.Call(uintptr(file), uintptr(unsafe.Pointer(&usb))); r == 0 {
			windows.CloseHandle(file)
			lastErr = fmt.Errorf("WinUsb_Initialize 失败: %w", winErrorOr(callErr))
			continue
		}

		if err := t.preparePipes(usb); err != nil {
			procWinUsbFree.Call(uintptr(usb))
			windows.CloseHandle(file)
			lastErr = err
			continue
		}
		return file, usb, nil
	}

	if lastErr == nil {
		lastErr = errors.New("未知错误")
	}
	return 0, 0, fmt.Errorf("打开 C-thermal 设备失败: %w", lastErr)
}

func (t *WinUSBTransport) preparePipes(usb windows.Handle) error {
	for _, ep := range []byte{0x05, 0x85, 0x86} {
		if r, _, callErr := procWinUsbFlushPipe.Call(uintptr(usb), uintptr(ep)); r == 0 {
			if err := winErrorOr(callErr); err != nil {
				slog.Debug("WinUsb_FlushPipe 失败", "端点", ep, "错误", err)
			}
		}
	}

	timeout := t.timeoutMS
	for _, ep := range []byte{0x05, 0x85, 0x86} {
		r, _, callErr := procWinUsbSetPipePolicy.Call(
			uintptr(usb),
			uintptr(ep),
			pipeTransferTimeout,
			sessionPipeTimeoutLen,
			uintptr(unsafe.Pointer(&timeout)),
		)
		if r == 0 {
			return fmt.Errorf("WinUsb_SetPipePolicy 设置端点 0x%02X 超时失败: %w", ep, winErrorOr(callErr))
		}
	}
	return nil
}

func openDeviceFile(path string) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, fmt.Errorf("转换设备路径失败: %w", err)
	}
	h, err := windows.CreateFile(
		p,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_OVERLAPPED,
		0,
	)
	if err != nil {
		return 0, fmt.Errorf("CreateFileW 打开设备失败: %w", err)
	}
	return h, nil
}

func findDevicePath(guid windows.GUID, vidTag, pidTag string) (string, error) {
	h, _, callErr := procSetupDiGetClassDevsW.Call(
		uintptr(unsafe.Pointer(&guid)),
		0,
		0,
		uintptr(digcfPresent|digcfDeviceInterface),
	)
	if windows.Handle(h) == windows.InvalidHandle {
		return "", fmt.Errorf("SetupDiGetClassDevsW 失败: %w", winErrorOr(callErr))
	}
	defer procSetupDiDestroyDeviceInfoList.Call(h)

	for i := uint32(0); ; i++ {
		iface := spDeviceInterfaceData{cbSize: uint32(unsafe.Sizeof(spDeviceInterfaceData{}))}
		r, _, enumErr := procSetupDiEnumDeviceInterfaces.Call(
			h,
			0,
			uintptr(unsafe.Pointer(&guid)),
			uintptr(i),
			uintptr(unsafe.Pointer(&iface)),
		)
		if r == 0 {
			err := winCallError(enumErr)
			if errors.Is(err, windows.ERROR_NO_MORE_ITEMS) {
				return "", nil
			}
			if err == nil {
				err = windows.ERROR_GEN_FAILURE
			}
			return "", fmt.Errorf("SetupDiEnumDeviceInterfaces 失败: %w", err)
		}

		path, err := deviceInterfacePath(windows.Handle(h), &iface)
		if err != nil {
			slog.Debug("读取设备接口路径失败", "序号", i, "错误", err)
			continue
		}

		lower := strings.ToLower(path)
		if strings.Contains(lower, vidTag) && strings.Contains(lower, pidTag) {
			return path, nil
		}
	}
}

func deviceInterfacePath(devInfo windows.Handle, iface *spDeviceInterfaceData) (string, error) {
	var required uint32
	procSetupDiGetDeviceInterfaceDetail.Call(
		uintptr(devInfo),
		uintptr(unsafe.Pointer(iface)),
		0,
		0,
		uintptr(unsafe.Pointer(&required)),
		0,
	)
	if required < 8 {
		return "", fmt.Errorf("设备接口路径长度无效: %d", required)
	}

	buf := make([]byte, required)
	// DevicePath 实际从偏移 4 开始，cbSize 仅按 Windows 要求填 8/6。
	*(*uint32)(unsafe.Pointer(&buf[0])) = deviceInterfaceDetailCBSize()

	r, _, callErr := procSetupDiGetDeviceInterfaceDetail.Call(
		uintptr(devInfo),
		uintptr(unsafe.Pointer(iface)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(required),
		0,
		0,
	)
	if r == 0 {
		return "", fmt.Errorf("SetupDiGetDeviceInterfaceDetailW 失败: %w", winErrorOr(callErr))
	}

	path := decodeDevicePath(buf)
	if path == "" {
		return "", errors.New("设备接口路径为空")
	}
	return path, nil
}

func deviceInterfaceDetailCBSize() uint32 {
	if unsafe.Sizeof(uintptr(0)) == 8 {
		return 8
	}
	return 6
}

func decodeDevicePath(buf []byte) string {
	const offset = 4
	if len(buf) <= offset+1 {
		return ""
	}
	u := unsafe.Slice((*uint16)(unsafe.Pointer(&buf[offset])), (len(buf)-offset)/2)
	for i, v := range u {
		if v == 0 {
			return windows.UTF16ToString(u[:i])
		}
	}
	return windows.UTF16ToString(u)
}

func winUsbRead(handle windows.Handle, ep byte, buf []byte) (int, error) {
	overlapped, err := newOverlapped()
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(overlapped.HEvent)
	defer runtime.KeepAlive(buf)

	var transferred uint32
	r, _, callErr := procWinUsbReadPipe.Call(
		uintptr(handle),
		uintptr(ep),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
		uintptr(unsafe.Pointer(&transferred)),
		uintptr(unsafe.Pointer(overlapped)),
	)
	if err := finishOverlapped(handle, overlapped, &transferred, r, callErr); err != nil {
		return 0, err
	}
	return int(transferred), nil
}

func winUsbWrite(handle windows.Handle, ep byte, data []byte) (int, error) {
	overlapped, err := newOverlapped()
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(overlapped.HEvent)
	defer runtime.KeepAlive(data)

	var transferred uint32
	r, _, callErr := procWinUsbWritePipe.Call(
		uintptr(handle),
		uintptr(ep),
		uintptr(unsafe.Pointer(&data[0])),
		uintptr(len(data)),
		uintptr(unsafe.Pointer(&transferred)),
		uintptr(unsafe.Pointer(overlapped)),
	)
	if err := finishOverlapped(handle, overlapped, &transferred, r, callErr); err != nil {
		return 0, err
	}
	return int(transferred), nil
}

func winUsbControl(handle windows.Handle, packet winusbSetupPacket, buf *byte, length uint32, transferred *uint32) error {
	overlapped, err := newOverlapped()
	if err != nil {
		return err
	}
	defer windows.CloseHandle(overlapped.HEvent)
	defer runtime.KeepAlive(buf)

	packed := uint64(packet.RequestType) |
		uint64(packet.Request)<<8 |
		uint64(packet.Value)<<16 |
		uint64(packet.Index)<<32 |
		uint64(packet.Length)<<48

	var r uintptr
	var callErr error
	if unsafe.Sizeof(uintptr(0)) == 8 {
		r, _, callErr = procWinUsbControlTransfer.Call(
			uintptr(handle),
			uintptr(packed),
			uintptr(unsafe.Pointer(buf)),
			uintptr(length),
			uintptr(unsafe.Pointer(transferred)),
			uintptr(unsafe.Pointer(overlapped)),
		)
	} else {
		// 32 位下 8 字节 SetupPacket 按值拆成两个栈参数传递。
		r, _, callErr = procWinUsbControlTransfer.Call(
			uintptr(handle),
			uintptr(uint32(packed)),
			uintptr(uint32(packed>>32)),
			uintptr(unsafe.Pointer(buf)),
			uintptr(length),
			uintptr(unsafe.Pointer(transferred)),
			uintptr(unsafe.Pointer(overlapped)),
		)
	}
	return finishOverlapped(handle, overlapped, transferred, r, callErr)
}

func newOverlapped() (*windows.Overlapped, error) {
	event, err := windows.CreateEvent(nil, 0, 0, nil)
	if err != nil {
		return nil, fmt.Errorf("创建 OVERLAPPED 事件失败: %w", err)
	}
	// 心跳与控制请求可能和 bulk 读并发，每次操作独立事件才能等到正确结果。
	return &windows.Overlapped{HEvent: event}, nil
}

func finishOverlapped(handle windows.Handle, overlapped *windows.Overlapped, transferred *uint32, r uintptr, callErr error) error {
	defer runtime.KeepAlive(overlapped)

	if r != 0 {
		if *transferred == 0 {
			// 重叠句柄可能同步返回 TRUE 但字节数仍记录在 OVERLAPPED 中。
			procWinUsbGetOverlappedResult.Call(
				uintptr(handle),
				uintptr(unsafe.Pointer(overlapped)),
				uintptr(unsafe.Pointer(transferred)),
				0,
			)
		}
		return nil
	}

	err := winCallError(callErr)
	if err == nil {
		return windows.ERROR_GEN_FAILURE
	}
	if !errors.Is(err, windows.ERROR_IO_PENDING) {
		return err
	}

	result, _, waitErr := procWinUsbGetOverlappedResult.Call(
		uintptr(handle),
		uintptr(unsafe.Pointer(overlapped)),
		uintptr(unsafe.Pointer(transferred)),
		1,
	)
	if result == 0 {
		return winErrorOr(waitErr)
	}
	return nil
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

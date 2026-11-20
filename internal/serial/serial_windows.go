//go:build windows

package serial

import (
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	defaultBaud = 115200

	setDTRFunc = 5
	clrDTRFunc = 6

	dcbFBinary          = 0x0001
	dcbFParity          = 0x0002
	dcbFOutxCtsFlow     = 0x0004
	dcbFOutxDsrFlow     = 0x0008
	dcbDTRControlMask   = 0x0030
	dcbDTRControlEnable = 0x0010
	dcbFDsrSensitivity  = 0x0040
	dcbFOutX            = 0x0100
	dcbFInX             = 0x0200
	dcbRTSControlMask   = 0x3000
	dcbRTSControlEnable = 0x1000
	dcbFAbortOnError    = 0x4000

	maxDWORD           = 0xFFFFFFFF
	readTotalTimeoutMS = 50
)

var (
	kernel32DLL = windows.NewLazySystemDLL("kernel32.dll")

	procGetCommState       = kernel32DLL.NewProc("GetCommState")
	procSetCommState       = kernel32DLL.NewProc("SetCommState")
	procSetCommTimeouts    = kernel32DLL.NewProc("SetCommTimeouts")
	procEscapeCommFunction = kernel32DLL.NewProc("EscapeCommFunction")
)

type dcb struct {
	DCBlength  uint32
	BaudRate   uint32
	Flags      uint32
	wReserved  uint16
	XonLim     uint16
	XoffLim    uint16
	ByteSize   byte
	Parity     byte
	StopBits   byte
	XonChar    byte
	XoffChar   byte
	ErrorChar  byte
	EofChar    byte
	EvtChar    byte
	wReserved1 uint16
}

type commTimeouts struct {
	ReadIntervalTimeout         uint32
	ReadTotalTimeoutMultiplier  uint32
	ReadTotalTimeoutConstant    uint32
	WriteTotalTimeoutMultiplier uint32
	WriteTotalTimeoutConstant   uint32
}

// Port 是 Windows 串口句柄的读写封装。
type Port struct {
	mu     sync.Mutex
	handle windows.Handle
	device string
}

// Open 以指定波特率打开 8N1 串口，并置位 DTR。
func Open(device string, baud int) (*Port, error) {
	if baud <= 0 {
		baud = defaultBaud
	}
	if !strings.HasPrefix(device, `\\.\`) {
		device = `\\.\` + device
	}

	path, err := windows.UTF16PtrFromString(device)
	if err != nil {
		return nil, fmt.Errorf("转换串口路径失败: %w", err)
	}

	handle, err := windows.CreateFile(
		path,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		0,
		nil,
		windows.OPEN_EXISTING,
		0,
		0,
	)
	if err != nil {
		return nil, fmt.Errorf("CreateFileW 打开串口 %s 失败: %w", device, err)
	}

	fail := func(step string, cause error) (*Port, error) {
		windows.CloseHandle(handle)
		return nil, fmt.Errorf("%s %s 失败: %w", step, device, cause)
	}

	var state dcb
	state.DCBlength = uint32(unsafe.Sizeof(state))
	if r, _, callErr := procGetCommState.Call(uintptr(handle), uintptr(unsafe.Pointer(&state))); r == 0 {
		return fail("GetCommState", winErrorOr(callErr))
	}

	state.BaudRate = uint32(baud)
	state.ByteSize = 8
	state.Parity = 0
	state.StopBits = 0
	state.Flags &^= dcbFParity | dcbFOutxCtsFlow | dcbFOutxDsrFlow |
		dcbFDsrSensitivity | dcbFOutX | dcbFInX | dcbFAbortOnError
	state.Flags |= dcbFBinary
	state.Flags &^= dcbDTRControlMask | dcbRTSControlMask
	state.Flags |= dcbDTRControlEnable | dcbRTSControlEnable

	if r, _, callErr := procSetCommState.Call(uintptr(handle), uintptr(unsafe.Pointer(&state))); r == 0 {
		return fail("SetCommState", winErrorOr(callErr))
	}

	timeouts := commTimeouts{
		ReadIntervalTimeout:         maxDWORD,
		ReadTotalTimeoutMultiplier:  maxDWORD,
		ReadTotalTimeoutConstant:    readTotalTimeoutMS,
		WriteTotalTimeoutMultiplier: 0,
		WriteTotalTimeoutConstant:   0,
	}
	if r, _, callErr := procSetCommTimeouts.Call(uintptr(handle), uintptr(unsafe.Pointer(&timeouts))); r == 0 {
		return fail("SetCommTimeouts", winErrorOr(callErr))
	}

	// DCB 的 DTR_CONTROL_ENABLE 在打开时可能不立即生效，显式 SETDTR 才能让固件看到 DTR 置位。
	if r, _, callErr := procEscapeCommFunction.Call(uintptr(handle), setDTRFunc); r == 0 {
		return fail("EscapeCommFunction(SETDTR)", winErrorOr(callErr))
	}

	return &Port{handle: handle, device: device}, nil
}

func (p *Port) Read(buf []byte) (int, error) {
	if len(buf) == 0 {
		return 0, nil
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.handle == 0 || p.handle == windows.InvalidHandle {
		return 0, io.ErrClosedPipe
	}

	var n uint32
	if err := windows.ReadFile(p.handle, buf, &n, nil); err != nil {
		return int(n), fmt.Errorf("读取串口 %s 失败: %w", p.device, err)
	}
	return int(n), nil
}

func (p *Port) Write(buf []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.handle == 0 || p.handle == windows.InvalidHandle {
		return 0, io.ErrClosedPipe
	}

	written := 0
	for written < len(buf) {
		var n uint32
		if err := windows.WriteFile(p.handle, buf[written:], &n, nil); err != nil {
			return written, fmt.Errorf("写入串口 %s 失败: %w", p.device, err)
		}
		if n == 0 {
			return written, io.ErrShortWrite
		}
		written += int(n)
	}
	return written, nil
}

func (p *Port) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.handle == 0 || p.handle == windows.InvalidHandle {
		return nil
	}

	handle := p.handle
	p.handle = windows.InvalidHandle
	if err := windows.CloseHandle(handle); err != nil {
		return fmt.Errorf("关闭串口 %s 失败: %w", p.device, err)
	}
	return nil
}

// SetDTR 设置串口 DTR 线电平。
func (p *Port) SetDTR(on bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.handle == 0 || p.handle == windows.InvalidHandle {
		return io.ErrClosedPipe
	}

	function := uintptr(clrDTRFunc)
	if on {
		function = setDTRFunc
	}
	if r, _, callErr := procEscapeCommFunction.Call(uintptr(p.handle), function); r == 0 {
		return fmt.Errorf("EscapeCommFunction 设置 DTR 失败: %w", winErrorOr(callErr))
	}
	return nil
}

// PulseDTR 产生一次 DTR 复位脉冲。
func (p *Port) PulseDTR(d time.Duration) error {
	if d <= 0 {
		d = 50 * time.Millisecond
	}
	if err := p.SetDTR(false); err != nil {
		return err
	}
	time.Sleep(d)
	return p.SetDTR(true)
}

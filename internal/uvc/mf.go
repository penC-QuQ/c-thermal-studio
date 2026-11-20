//go:build windows

package uvc

import (
	"fmt"
	"runtime"
	"strconv"
	"syscall"
	"unsafe"
)

const (
	mfVersion = 0x00020070

	coInitMultithreaded = 0x0

	mfSourceReaderFirstVideoStream = 0xFFFFFFFC
	mfSourceReaderFError           = 0x00000001
	mfSourceReaderFEndOfStream     = 0x00000002
	mfSourceReaderFStreamTick      = 0x00000100

	iunknownRelease = 2

	mfAttrGetUINT64          = 8
	mfAttrGetGUID            = 10
	mfAttrGetAllocatedString = 13
	mfAttrSetUINT64          = 22
	mfAttrSetGUID            = 24

	mfActivateActivateObject = 33

	mfSourceReaderGetCurrentMediaType = 6
	mfSourceReaderSetCurrentMediaType = 7
	mfSourceReaderReadSample          = 9
	mfSourceReaderFlush               = 10

	mfSampleConvertToContiguousBuffer = 41
	mfMediaBufferLock                 = 3
	mfMediaBufferUnlock               = 4
)

type guid struct {
	data1 uint32
	data2 uint16
	data3 uint16
	data4 [8]byte
}

func (g guid) String() string {
	return fmt.Sprintf("{%08X-%04X-%04X-%02X%02X-%02X%02X%02X%02X%02X%02X}",
		g.data1, g.data2, g.data3,
		g.data4[0], g.data4[1], g.data4[2], g.data4[3],
		g.data4[4], g.data4[5], g.data4[6], g.data4[7])
}

var (
	guidDeviceSourceType               = guid{0xc60ac5fe, 0x252a, 0x478f, [8]byte{0xa0, 0xef, 0xbc, 0x8f, 0xa5, 0xf7, 0xca, 0xd3}}
	guidDeviceSourceTypeVidcap         = guid{0x8ac3587a, 0x4ae7, 0x42d8, [8]byte{0x99, 0xe0, 0x0a, 0x60, 0x13, 0xee, 0xf9, 0x0f}}
	guidDeviceSourceFriendlyName       = guid{0x60d0e559, 0x52f8, 0x4fa2, [8]byte{0xbb, 0xce, 0xac, 0xdb, 0x34, 0xa8, 0xec, 0x01}}
	guidDeviceSourceVidcapSymbolicLink = guid{0x58f0aad8, 0x22bf, 0x4f8a, [8]byte{0xbb, 0x3d, 0xd2, 0xc4, 0x97, 0x8c, 0x6e, 0x2f}}
	guidIMFMediaSource                 = guid{0x279a808d, 0xaec7, 0x40c8, [8]byte{0x9c, 0x6b, 0xa6, 0xb4, 0x92, 0xc7, 0x8a, 0x66}}
	guidMFMediaTypeVideo               = guid{0x73646976, 0x0000, 0x0010, [8]byte{0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}}
	guidMFVideoFormatYUY2              = guid{0x32595559, 0x0000, 0x0010, [8]byte{0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}}
	guidMFVideoFormatNV12              = guid{0x3231564e, 0x0000, 0x0010, [8]byte{0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}}
	guidMFVideoFormatRGB32             = guid{0x00000016, 0x0000, 0x0010, [8]byte{0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}}
	guidMFMTMajorType                  = guid{0x48eba18e, 0xf8c9, 0x4687, [8]byte{0xbf, 0x11, 0x0a, 0x74, 0xc9, 0xf9, 0x6a, 0x8f}}
	guidMFMTSubtype                    = guid{0xf7e34c9a, 0x42e8, 0x4714, [8]byte{0xb7, 0x4b, 0xcb, 0x29, 0xd7, 0x2c, 0x35, 0xe5}}
	guidMFMTFrameSize                  = guid{0x1652c33d, 0xd6b2, 0x4012, [8]byte{0xb8, 0x34, 0x72, 0x03, 0x08, 0x49, 0xa3, 0x7d}}
)

type mfFunc struct {
	dll  *syscall.LazyDLL
	name string
	proc *syscall.LazyProc
}

func newMFFunc(dll *syscall.LazyDLL, name string) *mfFunc {
	return &mfFunc{dll: dll, name: name, proc: dll.NewProc(name)}
}

func (f *mfFunc) addr() (uintptr, error) {
	if err := f.proc.Find(); err != nil {
		return 0, fmt.Errorf("加载 %s!%s 失败：%w", f.dll.Name, f.name, err)
	}
	return f.proc.Addr(), nil
}

func (f *mfFunc) call(args ...uintptr) (hresult, error) {
	addr, err := f.addr()
	if err != nil {
		return 0, err
	}
	r, _, _ := syscall.SyscallN(addr, args...)
	return hresult(int32(uint32(r))), nil
}

var (
	dllMFPlat      = syscall.NewLazyDLL("mfplat.dll")
	dllMF          = syscall.NewLazyDLL("mf.dll")
	dllMFReadWrite = syscall.NewLazyDLL("mfreadwrite.dll")
	dllOle32       = syscall.NewLazyDLL("ole32.dll")

	fnMFStartup                      = newMFFunc(dllMFPlat, "MFStartup")
	fnMFShutdown                     = newMFFunc(dllMFPlat, "MFShutdown")
	fnMFCreateAttributes             = newMFFunc(dllMFPlat, "MFCreateAttributes")
	fnMFCreateMediaType              = newMFFunc(dllMFPlat, "MFCreateMediaType")
	fnMFCreateSourceReaderFromSource = newMFFunc(dllMFReadWrite, "MFCreateSourceReaderFromMediaSource")
	fnMFEnumDeviceSources            = newMFFunc(dllMF, "MFEnumDeviceSources")
	fnMFEnumDeviceSourcesPlat        = newMFFunc(dllMFPlat, "MFEnumDeviceSources")
	fnCoInitializeEx                 = newMFFunc(dllOle32, "CoInitializeEx")
	fnCoUninitialize                 = newMFFunc(dllOle32, "CoUninitialize")
	fnCoTaskMemFree                  = newMFFunc(dllOle32, "CoTaskMemFree")
)

type hresult int32

const ePointer hresult = -2147467261

func (h hresult) failed() bool { return h < 0 }

func hresultText(hr hresult) string {
	switch uint32(hr) {
	case 0x80004001:
		return "尚未实现"
	case 0x80004002:
		return "设备不支持所需 COM 接口"
	case 0x80004003:
		return "无效指针"
	case 0x80004005:
		return "未指定的错误"
	case 0x80070005:
		return "访问被拒绝，摄像头可能被其他程序占用"
	case 0x8007001f:
		return "设备返回一般性故障"
	case 0x80070020:
		return "设备正被其他程序占用"
	case 0x80070057:
		return "参数无效"
	case 0x80070490:
		return "找不到摄像头或相关元素"
	case 0x80010106:
		return "COM 线程模式冲突"
	case 0xc00d36b0:
		return "Media Foundation 未初始化"
	case 0xc00d36b4:
		return "摄像头不支持该媒体类型"
	case 0xc00d36b9:
		return "没有更多可用的媒体类型"
	case 0xc00d36c4:
		return "不支持的媒体格式"
	case 0xc00d3e85:
		return "Media Foundation 对象已关闭"
	}
	if uint32(hr)&0xffff0000 == 0x80070000 {
		return "Windows 系统错误 " + strconv.Itoa(int(uint32(hr)&0xffff))
	}
	return "Media Foundation 错误"
}

func hresultError(op string, hr hresult) error {
	return fmt.Errorf("%s 失败：%s（HRESULT 0x%08X）", op, hresultText(hr), uint32(hr))
}

func callHR(f *mfFunc, op string, args ...uintptr) (hresult, error) {
	hr, err := f.call(args...)
	if err != nil {
		return 0, err
	}
	if hr.failed() {
		return hr, hresultError(op, hr)
	}
	return hr, nil
}

func comCall(obj unsafe.Pointer, index int, args ...uintptr) hresult {
	if obj == nil {
		return ePointer
	}
	vtbl := *(**uintptr)(obj)
	if vtbl == nil {
		return ePointer
	}
	fn := *(*uintptr)(unsafe.Add(unsafe.Pointer(vtbl), uintptr(index)*unsafe.Sizeof(uintptr(0))))
	callArgs := make([]uintptr, len(args)+1)
	callArgs[0] = uintptr(obj)
	copy(callArgs[1:], args)
	r, _, _ := syscall.SyscallN(fn, callArgs...)
	return hresult(int32(uint32(r)))
}

func comRelease(obj unsafe.Pointer) {
	if obj != nil {
		comCall(obj, iunknownRelease)
	}
}

func coInitialize() (bool, error) {
	addr, err := fnCoInitializeEx.addr()
	if err != nil {
		return false, err
	}
	r, _, _ := syscall.SyscallN(addr, 0, uintptr(coInitMultithreaded))
	hr := hresult(int32(uint32(r)))
	if hr.failed() {
		return false, hresultError("CoInitializeEx", hr)
	}
	return true, nil
}

func coUninitialize() {
	addr, err := fnCoUninitialize.addr()
	if err != nil {
		return
	}
	syscall.SyscallN(addr)
}

func coTaskMemFree(p uintptr) {
	if p == 0 {
		return
	}
	addr, err := fnCoTaskMemFree.addr()
	if err != nil {
		return
	}
	syscall.SyscallN(addr, p)
}

func mfStartup() error {
	_, err := callHR(fnMFStartup, "MFStartup", uintptr(mfVersion), 0)
	return err
}

func mfShutdown() {
	fnMFShutdown.call()
}

func enumDeviceSources(attrs unsafe.Pointer) (unsafe.Pointer, uint32, error) {
	var arr unsafe.Pointer
	var count uint32
	args := []uintptr{
		uintptr(attrs),
		uintptr(unsafe.Pointer(&arr)),
		uintptr(unsafe.Pointer(&count)),
	}
	hr, err := callHR(fnMFEnumDeviceSources, "MFEnumDeviceSources", args...)
	if err != nil {
		if hr == 0 {
			hr, err = callHR(fnMFEnumDeviceSourcesPlat, "MFEnumDeviceSources", args...)
		}
	}
	runtime.KeepAlive(&arr)
	runtime.KeepAlive(&count)
	if err != nil {
		return nil, 0, err
	}
	return arr, count, nil
}

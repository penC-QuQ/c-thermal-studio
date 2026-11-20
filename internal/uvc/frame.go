//go:build windows

package uvc

import (
	"errors"
	"image"
	"runtime"
	"unsafe"
)

func (c *Camera) readFrame() (*image.RGBA, bool, error, bool) {
	var actualStream uint32
	var flags uint32
	var timestamp int64
	var sample unsafe.Pointer

	hr := comCall(c.reader, mfSourceReaderReadSample,
		mfSourceReaderFirstVideoStream, 0,
		uintptr(unsafe.Pointer(&actualStream)),
		uintptr(unsafe.Pointer(&flags)),
		uintptr(unsafe.Pointer(&timestamp)),
		uintptr(unsafe.Pointer(&sample)))
	runtime.KeepAlive(&actualStream)
	runtime.KeepAlive(&flags)
	runtime.KeepAlive(&timestamp)
	runtime.KeepAlive(&sample)

	if hr.failed() {
		return nil, false, hresultError("IMFSourceReader.ReadSample", hr), true
	}
	if flags&mfSourceReaderFError != 0 {
		return nil, false, errors.New("UVC 视频流报告错误，请重新连接设备"), true
	}
	if flags&mfSourceReaderFEndOfStream != 0 {
		return nil, false, errors.New("UVC 视频流已结束，设备可能已断开"), true
	}
	if sample == nil {
		return nil, flags&mfSourceReaderFStreamTick != 0, nil, false
	}
	defer comRelease(sample)

	var buffer unsafe.Pointer
	hr = comCall(sample, mfSampleConvertToContiguousBuffer, uintptr(unsafe.Pointer(&buffer)))
	runtime.KeepAlive(&buffer)
	if hr.failed() {
		return nil, false, hresultError("IMFSample.ConvertToContiguousBuffer", hr), true
	}
	if buffer == nil {
		return nil, false, errors.New("IMFSample.ConvertToContiguousBuffer 返回空缓冲区"), true
	}
	defer comRelease(buffer)

	var data *byte
	var maxLen uint32
	var currentLen uint32
	hr = comCall(buffer, mfMediaBufferLock,
		uintptr(unsafe.Pointer(&data)),
		uintptr(unsafe.Pointer(&maxLen)),
		uintptr(unsafe.Pointer(&currentLen)))
	runtime.KeepAlive(&data)
	runtime.KeepAlive(&maxLen)
	runtime.KeepAlive(&currentLen)
	if hr.failed() {
		return nil, false, hresultError("IMFMediaBuffer.Lock", hr), true
	}
	locked := true
	defer func() {
		if locked {
			comCall(buffer, mfMediaBufferUnlock)
		}
	}()
	if data == nil || currentLen == 0 {
		return nil, false, errors.New("UVC 视频帧缓冲区为空"), true
	}
	img, err := convertFrame(c.pixFmt, unsafe.Slice(data, int(currentLen)), c.width, c.height)
	comCall(buffer, mfMediaBufferUnlock)
	locked = false
	if err != nil {
		return nil, false, err, true
	}
	return img, false, nil, false
}

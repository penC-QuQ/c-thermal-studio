//go:build windows

package uvc

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"
	"unsafe"
)

const defaultFrameWidth = 32
const defaultFrameHeight = 24

var formatCandidates = []struct {
	pixFmt  pixelFormat
	name    string
	subtype *guid
}{
	{pixelYUY2, "YUY2", &guidMFVideoFormatYUY2},
	{pixelNV12, "NV12", &guidMFVideoFormatNV12},
	{pixelRGB32, "RGB32", &guidMFVideoFormatRGB32},
}

type formatInfo struct {
	pixFmt pixelFormat
	name   string
	width  int
	height int
}

// Open 在独立 COM 线程上创建 IMFSourceReader 并开始采集。
func Open(d Device) (*Camera, error) {
	type result struct {
		cam *Camera
		err error
	}
	ch := make(chan result)
	abandon := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		cam, err := openLocked(d)
		if err != nil {
			select {
			case ch <- result{err: err}:
			case <-abandon:
			}
			return
		}
		select {
		case ch <- result{cam: cam}:
		case <-abandon:
			cam.teardown()
			return
		}
		cam.readLoop()
	}()
	select {
	case r := <-ch:
		return r.cam, r.err
	case <-time.After(15 * time.Second):
		close(abandon)
		return nil, errors.New("打开 UVC 摄像头超时，Media Foundation 未响应")
	}
}

func openLocked(d Device) (cam *Camera, err error) {
	coInit, err := coInitialize()
	if err != nil {
		return nil, err
	}
	started := false
	defer func() {
		if err != nil {
			if started {
				mfShutdown()
			}
			if coInit {
				coUninitialize()
			}
		}
	}()
	if err := mfStartup(); err != nil {
		return nil, err
	}
	started = true
	reader, source, info, err := createReader(d)
	if err != nil {
		return nil, err
	}
	return newCamera(d, reader, source, info.pixFmt, info.name, info.width, info.height, coInit), nil
}

func createReader(d Device) (reader unsafe.Pointer, source unsafe.Pointer, info formatInfo, err error) {
	source, err = activateMatchingDevice(d)
	if err != nil {
		return nil, nil, info, err
	}
	reader, err = mfCreateSourceReader(source)
	if err != nil {
		comRelease(source)
		return nil, nil, info, err
	}
	info, err = negotiateFormat(reader)
	if err != nil {
		comRelease(reader)
		comRelease(source)
		return nil, nil, info, err
	}
	return reader, source, info, nil
}

func activateMatchingDevice(d Device) (unsafe.Pointer, error) {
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
		return nil, errors.New("未检测到任何 UVC 视频采集设备，请检查设备连接")
	}
	defer coTaskMemFree(uintptr(arr))

	activates := unsafe.Slice((*unsafe.Pointer)(arr), int(count))
	var source unsafe.Pointer
	var activateErr error
	for _, activate := range activates {
		if activate == nil {
			continue
		}
		name := deviceAttributeString(activate, &guidDeviceSourceFriendlyName)
		path := deviceAttributeString(activate, &guidDeviceSourceVidcapSymbolicLink)
		if source == nil && activateErr == nil && deviceMatches(d, name, path) {
			hr := comCall(activate, mfActivateActivateObject,
				uintptr(unsafe.Pointer(&guidIMFMediaSource)),
				uintptr(unsafe.Pointer(&source)))
			runtime.KeepAlive(&source)
			if hr.failed() {
				source = nil
				activateErr = hresultError("IMFActivate.ActivateObject", hr)
			}
		}
		comRelease(activate)
	}
	if activateErr != nil {
		return nil, activateErr
	}
	if source == nil {
		return nil, fmt.Errorf("未找到 UVC 摄像头 %s，请检查设备连接", deviceLabel(d))
	}
	return source, nil
}

func deviceMatches(want Device, name, path string) bool {
	if want.Path != "" && strings.EqualFold(want.Path, path) {
		return true
	}
	if want.Name != "" && strings.EqualFold(want.Name, name) {
		return true
	}
	return want.Path == "" && want.Name == ""
}

func deviceLabel(d Device) string {
	switch {
	case d.Name != "" && d.Path != "":
		return fmt.Sprintf("%q（%s）", d.Name, d.Path)
	case d.Name != "":
		return fmt.Sprintf("%q", d.Name)
	case d.Path != "":
		return d.Path
	default:
		return "(未指定)"
	}
}

func mfCreateSourceReader(source unsafe.Pointer) (unsafe.Pointer, error) {
	var reader unsafe.Pointer
	_, err := callHR(fnMFCreateSourceReaderFromSource, "MFCreateSourceReaderFromMediaSource",
		uintptr(source), 0, uintptr(unsafe.Pointer(&reader)))
	runtime.KeepAlive(&reader)
	if err != nil {
		return nil, err
	}
	if reader == nil {
		return nil, errors.New("MFCreateSourceReaderFromMediaSource 返回空 SourceReader")
	}
	return reader, nil
}

func negotiateFormat(reader unsafe.Pointer) (formatInfo, error) {
	var lastErr error
	for _, cand := range formatCandidates {
		for _, withSize := range []bool{true, false} {
			mt, err := createVideoMediaType(cand.subtype, defaultFrameWidth, defaultFrameHeight, withSize)
			if err != nil {
				lastErr = err
				continue
			}
			hr := comCall(reader, mfSourceReaderSetCurrentMediaType, mfSourceReaderFirstVideoStream, 0, uintptr(mt))
			comRelease(mt)
			if hr.failed() {
				lastErr = hresultError("IMFSourceReader.SetCurrentMediaType("+cand.name+")", hr)
				continue
			}
			info, err := inspectCurrentType(reader, withSize)
			if err == nil {
				return info, nil
			}
			lastErr = err
		}
	}

	if info, err := currentType(reader); err == nil {
		return info, nil
	}
	if lastErr == nil {
		lastErr = errors.New("摄像头未提供可用的视频媒体类型")
	}
	return formatInfo{}, fmt.Errorf("无法配置 UVC 视频格式（已尝试 YUY2 / NV12 / RGB32）：%w", lastErr)
}

func inspectCurrentType(reader unsafe.Pointer, requestedSize bool) (formatInfo, error) {
	mt, err := getCurrentMediaType(reader)
	if err != nil {
		return formatInfo{}, err
	}
	defer comRelease(mt)

	sub, hr := attrsGetGUID(mt, &guidMFMTSubtype)
	if hr.failed() {
		return formatInfo{}, hresultError("IMFMediaType.GetGUID(MF_MT_SUBTYPE)", hr)
	}
	pixFmt, name, ok := formatOf(sub)
	if !ok {
		return formatInfo{}, fmt.Errorf("摄像头实际输出格式为 %s，当前实现仅支持 YUY2 / NV12 / RGB32", sub)
	}
	width, height, ok := mediaTypeSize(mt)
	if !ok {
		if !requestedSize {
			return formatInfo{}, errors.New("无法读取 UVC 当前媒体类型的帧尺寸")
		}
		width, height = defaultFrameWidth, defaultFrameHeight
	}
	return formatInfo{pixFmt: pixFmt, name: name, width: width, height: height}, nil
}

func currentType(reader unsafe.Pointer) (formatInfo, error) {
	mt, err := getCurrentMediaType(reader)
	if err != nil {
		return formatInfo{}, err
	}
	defer comRelease(mt)

	sub, hr := attrsGetGUID(mt, &guidMFMTSubtype)
	if hr.failed() {
		return formatInfo{}, hresultError("IMFMediaType.GetGUID(MF_MT_SUBTYPE)", hr)
	}
	pixFmt, name, ok := formatOf(sub)
	if !ok {
		return formatInfo{}, fmt.Errorf("摄像头当前媒体格式为 %s，当前实现仅支持 YUY2 / NV12 / RGB32", sub)
	}
	width, height, ok := mediaTypeSize(mt)
	if !ok {
		return formatInfo{}, errors.New("无法读取 UVC 当前媒体类型的帧尺寸")
	}
	return formatInfo{pixFmt: pixFmt, name: name, width: width, height: height}, nil
}

func getCurrentMediaType(reader unsafe.Pointer) (unsafe.Pointer, error) {
	var mt unsafe.Pointer
	hr := comCall(reader, mfSourceReaderGetCurrentMediaType,
		mfSourceReaderFirstVideoStream,
		uintptr(unsafe.Pointer(&mt)))
	runtime.KeepAlive(&mt)
	if hr.failed() {
		return nil, hresultError("IMFSourceReader.GetCurrentMediaType", hr)
	}
	if mt == nil {
		return nil, errors.New("IMFSourceReader.GetCurrentMediaType 返回空媒体类型")
	}
	return mt, nil
}

func createVideoMediaType(subtype *guid, width, height int, withSize bool) (unsafe.Pointer, error) {
	var mt unsafe.Pointer
	if _, err := callHR(fnMFCreateMediaType, "MFCreateMediaType",
		uintptr(unsafe.Pointer(&mt))); err != nil {
		return nil, err
	}
	runtime.KeepAlive(&mt)
	if mt == nil {
		return nil, errors.New("MFCreateMediaType 返回空媒体类型")
	}
	if hr := attrsSetGUID(mt, &guidMFMTMajorType, &guidMFMediaTypeVideo); hr.failed() {
		comRelease(mt)
		return nil, hresultError("IMFMediaType.SetGUID(MF_MT_MAJOR_TYPE)", hr)
	}
	if hr := attrsSetGUID(mt, &guidMFMTSubtype, subtype); hr.failed() {
		comRelease(mt)
		return nil, hresultError("IMFMediaType.SetGUID(MF_MT_SUBTYPE)", hr)
	}
	if withSize {
		packed := uint64(uint32(width))<<32 | uint64(uint32(height))
		if hr := attrsSetUINT64(mt, &guidMFMTFrameSize, packed); hr.failed() {
			comRelease(mt)
			return nil, hresultError("IMFMediaType.SetUINT64(MF_MT_FRAME_SIZE)", hr)
		}
	}
	return mt, nil
}

func mediaTypeSize(mt unsafe.Pointer) (int, int, bool) {
	packed, hr := attrsGetUINT64(mt, &guidMFMTFrameSize)
	if hr.failed() {
		return 0, 0, false
	}
	width := int(packed >> 32)
	height := int(packed & 0xffffffff)
	if width <= 0 || height <= 0 || width > 16384 || height > 16384 {
		return 0, 0, false
	}
	return width, height, true
}

func formatOf(g guid) (pixelFormat, string, bool) {
	switch g {
	case guidMFVideoFormatYUY2:
		return pixelYUY2, "YUY2", true
	case guidMFVideoFormatNV12:
		return pixelNV12, "NV12", true
	case guidMFVideoFormatRGB32:
		return pixelRGB32, "RGB32", true
	}
	return pixelUnknown, g.String(), false
}

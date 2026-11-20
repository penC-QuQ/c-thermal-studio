//go:build windows

package uvc

import (
	"context"
	"errors"
	"fmt"
	"image"
	"sync"
	"time"
	"unsafe"
)

var ErrClosed = errors.New("UVC 摄像头已关闭")

type Device struct {
	Name string
	Path string
}

type pixelFormat uint8

const (
	pixelUnknown pixelFormat = iota
	pixelYUY2
	pixelNV12
	pixelRGB32
)

type camState uint8

const (
	camStateRunning camState = iota
	camStateClosing
	camStateDone
)

type Camera struct {
	name   string
	path   string
	format string
	pixFmt pixelFormat
	width  int
	height int

	frames chan *image.RGBA
	errCh  chan error
	quit   chan struct{}
	done   chan struct{}

	flushDone chan struct{}
	flushOnce sync.Once
	closeOnce sync.Once

	coInit bool
	reader unsafe.Pointer
	source unsafe.Pointer

	mu    sync.Mutex
	state camState
	fatal error
}

func (c *Camera) Name() string { return c.name }

func (c *Camera) Path() string { return c.path }

func (c *Camera) Format() string { return c.format }

func (c *Camera) Size() (int, int) { return c.width, c.height }

// Frame 等待并读取一帧，转换成 RGBA；ctx 取消或超时时立即返回。
func (c *Camera) Frame(ctx context.Context) (*image.RGBA, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	c.mu.Lock()
	state, fatal := c.state, c.fatal
	c.mu.Unlock()
	if fatal != nil {
		return nil, fatal
	}
	if state != camStateRunning {
		return nil, ErrClosed
	}
	select {
	case img := <-c.frames:
		return img, nil
	case err := <-c.errCh:
		return nil, err
	case <-ctx.Done():
		return nil, fmt.Errorf("等待 UVC 视频帧失败：%w", ctx.Err())
	}
}

// Close 停止采集并释放 Media Foundation 与 COM 资源。
func (c *Camera) Close() error {
	var closeErr error
	c.closeOnce.Do(func() {
		c.mu.Lock()
		if c.state == camStateRunning {
			c.state = camStateClosing
		}
		reader := c.reader
		if reader != nil {
			if hr := comCall(reader, mfSourceReaderFlush, mfSourceReaderFirstVideoStream); hr.failed() {
				closeErr = hresultError("IMFSourceReader.Flush", hr)
			}
		}
		c.flushOnce.Do(func() { close(c.flushDone) })
		c.mu.Unlock()

		close(c.quit)
		select {
		case <-c.done:
		case <-time.After(5 * time.Second):
			closeErr = errors.New("关闭 UVC 摄像头超时，Media Foundation 未响应")
		}
	})
	return closeErr
}

func (c *Camera) isRunning() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state == camStateRunning
}

func (c *Camera) fail(err error) {
	c.mu.Lock()
	if c.fatal == nil {
		c.fatal = err
	}
	c.mu.Unlock()
	select {
	case c.errCh <- err:
	default:
	}
}

func (c *Camera) readLoop() {
	defer c.teardown()
	empty := 0
	for c.isRunning() {
		img, tick, err, fatal := c.readFrame()
		if err != nil {
			if !c.isRunning() {
				return
			}
			if fatal {
				c.fail(err)
				return
			}
			if empty++; empty > 1000 {
				c.fail(errors.New("UVC 视频流连续返回空帧，已停止采集"))
				return
			}
			continue
		}
		if tick {
			empty = 0
			continue
		}
		if img == nil {
			if empty++; empty > 1000 {
				c.fail(errors.New("UVC 视频流连续返回空帧，已停止采集"))
				return
			}
			continue
		}
		empty = 0
		select {
		case <-c.quit:
			return
		default:
		}
		select {
		case c.frames <- img:
		default:
			select {
			case <-c.frames:
			default:
			}
			select {
			case c.frames <- img:
			case <-c.quit:
				return
			}
		}
	}
}

func (c *Camera) teardown() {
	c.mu.Lock()
	if c.state == camStateClosing {
		c.mu.Unlock()
		<-c.flushDone
		c.mu.Lock()
	}
	c.state = camStateDone
	reader, source := c.reader, c.source
	c.reader, c.source = nil, nil
	c.mu.Unlock()

	c.flushOnce.Do(func() { close(c.flushDone) })
	comRelease(reader)
	comRelease(source)
	if c.coInit {
		mfShutdown()
		coUninitialize()
	}
	close(c.done)
}

func newCamera(d Device, reader, source unsafe.Pointer, pixFmt pixelFormat, format string, width, height int, coInit bool) *Camera {
	return &Camera{
		name:      d.Name,
		path:      d.Path,
		format:    format,
		pixFmt:    pixFmt,
		width:     width,
		height:    height,
		frames:    make(chan *image.RGBA, 1),
		errCh:     make(chan error, 1),
		quit:      make(chan struct{}),
		done:      make(chan struct{}),
		flushDone: make(chan struct{}),
		coInit:    coInit,
		reader:    reader,
		source:    source,
		state:     camStateRunning,
	}
}

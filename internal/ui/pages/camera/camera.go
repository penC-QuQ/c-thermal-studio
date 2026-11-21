package camera

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows/registry"

	"c-thermal-studio/internal/app"
	"c-thermal-studio/internal/gallery"
	"c-thermal-studio/internal/serial"
	"c-thermal-studio/internal/ui/common"
	"c-thermal-studio/internal/uvc"
)

const (
	previewWidth  = 640
	previewHeight = 480
)

var (
	scaleLabels = []string{"最近邻", "双线性", "双三次"}
	scaleModes  = []uvc.ScaleMode{uvc.Nearest, uvc.Bilinear, uvc.Bicubic}
)

type channels struct {
	at  time.Time
	uvc bool
	msc bool
	cdc string
	sd  string
}

type session struct {
	cam     *uvc.Camera
	opening bool
	cancel  context.CancelFunc
}

type Page struct {
	app     *app.App
	checked channels

	live        bool
	liveApplied bool
	scaleIdx    int
	scaleMode   uvc.ScaleMode

	sess        *session
	starting    bool
	camErr      string
	camName     string
	format      string
	width       int
	height      int
	pendingGrab bool
	grabbing    bool

	bmp       *ui.Bitmap
	bmpWidth  int
	bmpHeight int
	bmpScale  uvc.ScaleMode
	lastFrame *image.RGBA
	seq       uint64
	frameTime time.Duration
	frameAt   time.Time
	frameBusy bool
	frameErr  string
	frameNote string

	rec         uvc.Recorder
	recLimit    time.Duration
	recStopping bool
	recDone     chan struct{}
	recErr      string
	recNote     string
}

func New(a *app.App) *Page {
	return &Page{app: a, live: true}
}

func (p *Page) View(c *ui.Context) {
	p.refreshChannels()
	p.syncScale()
	root := ui.Row(c).Fill().AlignItems(ui.Stretch).Padding(20).Gap(16).Children(func() {
		ui.Column(c).Grow(1).MinHeight(0).Gap(12).Children(func() {
			p.previewCard(c)
		})
		ui.Column(c).Width(320).FillHeight().MinHeight(0).Gap(12).Children(func() {
			common.PanelScroll(c, func() {
				ui.Column(c).Gap(12).FillWidth().Padding(0, 0, 8, 0).Children(func() {
					p.uvcCard(c)
					p.channelCard(c)
				})
			})
		})
	})
	root.OnUnmount(p.shutdown)
	p.reconcile()
	p.tickRecording()
	if (p.live && p.sess != nil && p.sess.cancel != nil) || p.rec != nil {
		c.After(time.Second)
	} else {
		c.After(2 * time.Second)
	}
}

func (p *Page) reconcile() {
	changed := false
	if p.live != p.liveApplied {
		p.liveApplied = p.live
		if p.live {
			p.openOrStart()
		} else {
			p.stopStream()
			p.stopRecording(false)
		}
		changed = true
	}
	if changed {
		p.refreshWindow()
	}
}

func (p *Page) syncScale() {
	mode := scaleModeAt(p.scaleIdx)
	if mode == p.scaleMode {
		return
	}
	p.scaleMode = mode
	p.rebuildBitmap()
}

func scaleModeAt(idx int) uvc.ScaleMode {
	if idx < 0 || idx >= len(scaleModes) {
		return uvc.Nearest
	}
	return scaleModes[idx]
}

func (p *Page) openOrStart() {
	if s := p.sess; s != nil {
		if s.cam != nil {
			p.startStream(s)
			return
		}
		if s.opening {
			return
		}
	}
	p.closeSession()
	s := &session{opening: true}
	p.sess = s
	p.starting = true
	p.camErr = ""
	go func() {
		cam, err := uvc.OpenDefault()
		mygo.RunOnMain(func() {
			if p.sess != s {
				if cam != nil {
					go func() { _ = cam.Close() }()
				}
				return
			}
			s.opening = false
			p.starting = false
			if err != nil {
				p.camErr = err.Error()
				p.refreshWindow()
				return
			}
			s.cam = cam
			p.camName = cam.Name()
			p.format = cam.Format()
			p.width, p.height = cam.Size()
			p.camErr = ""
			if p.live {
				p.startStream(s)
			}
			if p.pendingGrab {
				p.pendingGrab = false
				p.grabOnce()
			}
			p.refreshWindow()
		})
	}()
}

func (p *Page) startStream(s *session) {
	if s == nil || s.cam == nil || s.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	go p.readLoop(ctx, s)
}

func (p *Page) stopStream() {
	if s := p.sess; s != nil && s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
}

func (p *Page) closeSession() {
	p.stopStream()
	p.finishRecording()
	s := p.sess
	p.sess = nil
	p.starting = false
	if s != nil && s.cam != nil {
		cam := s.cam
		go func() { _ = cam.Close() }()
	}
}

func (p *Page) shutdown() {
	p.closeSession()
	p.liveApplied = false
	p.pendingGrab = false
	p.grabbing = false
}

func (p *Page) readLoop(ctx context.Context, s *session) {
	cam := s.cam
	for {
		if ctx.Err() != nil {
			return
		}
		frameCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		start := time.Now()
		img, err := cam.Frame(frameCtx)
		elapsed := time.Since(start)
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			mygo.RunOnMain(func() {
				if p.sess != s || !p.live {
					return
				}
				p.camErr = err.Error()
				p.refreshWindow()
			})
			select {
			case <-ctx.Done():
				return
			case <-time.After(500 * time.Millisecond):
			}
			continue
		}
		mygo.RunOnMain(func() {
			if p.sess != s || !p.live {
				return
			}
			p.camErr = ""
			p.applyFrame(img, elapsed)
		})
	}
}

func (p *Page) grabOnce() {
	if p.grabbing {
		return
	}
	s := p.sess
	if s == nil || s.cam == nil {
		p.pendingGrab = true
		p.liveApplied = p.live
		p.openOrStart()
		return
	}
	if s.opening {
		p.pendingGrab = true
		return
	}
	p.grabbing = true
	p.camErr = ""
	cam := s.cam
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		start := time.Now()
		img, err := cam.Frame(ctx)
		elapsed := time.Since(start)
		cancel()
		mygo.RunOnMain(func() {
			p.grabbing = false
			if p.sess != s {
				return
			}
			if err != nil {
				p.camErr = err.Error()
				p.refreshWindow()
				return
			}
			p.camErr = ""
			p.applyFrame(img, elapsed)
		})
	}()
}

func (p *Page) retry() {
	p.camErr = ""
	p.grabbing = false
	s := p.sess
	if s != nil && s.cam != nil {
		p.stopStream()
		if p.live {
			p.startStream(s)
		} else {
			p.grabOnce()
		}
		p.refreshWindow()
		return
	}
	p.liveApplied = p.live
	p.openOrStart()
}

func (p *Page) saveFrame() {
	if p.frameBusy {
		return
	}
	if p.lastFrame == nil {
		p.frameErr = "暂无可保存的帧，请先打开预览或抓帧"
		p.frameNote = ""
		p.refreshWindow()
		return
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      p.app.Window(),
		Title:       "保存当前帧",
		DefaultPath: defaultFramePath(),
		Filters: []mygo.FileFilter{
			{Name: "PNG 图片", Extensions: []string{"png"}},
			{Name: "JPEG 图片", Extensions: []string{"jpg", "jpeg"}},
		},
	})
	if err != nil {
		p.frameErr = "打开保存对话框失败：" + err.Error()
		p.frameNote = ""
		p.refreshWindow()
		return
	}
	if path == "" {
		return
	}
	path = ensureFramePath(path)
	img, mode := p.lastFrame, p.scaleMode
	p.frameBusy = true
	p.frameErr = ""
	p.frameNote = "正在保存 " + filepath.Base(path) + "…"
	p.refreshWindow()
	go func() {
		saveErr := saveFrameFile(path, img, mode)
		mygo.RunOnMain(func() {
			p.frameBusy = false
			if saveErr != nil {
				p.frameErr = saveErr.Error()
				p.frameNote = ""
			} else {
				p.frameErr = ""
				p.frameNote = "帧已保存：" + path
			}
			p.refreshWindow()
		})
	}()
}

func (p *Page) copyFrame() {
	if p.frameBusy {
		return
	}
	if p.lastFrame == nil {
		p.frameErr = "暂无可复制的帧，请先打开预览或抓帧"
		p.frameNote = ""
		p.refreshWindow()
		return
	}
	img, mode := p.lastFrame, p.scaleMode
	p.frameBusy = true
	p.frameErr = ""
	p.frameNote = "正在复制当前帧…"
	p.refreshWindow()
	go func() {
		data, err := encodeFramePNG(uvc.ScaleRGBA(img, previewWidth, previewHeight, mode))
		mygo.RunOnMain(func() {
			if err == nil {
				err = mygo.Clipboard.Write(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, data))))
			}
			p.frameBusy = false
			if err != nil {
				p.frameErr = "复制帧失败：" + err.Error()
				p.frameNote = ""
			} else {
				p.frameErr = ""
				p.frameNote = "当前帧已复制到剪贴板"
			}
			p.refreshWindow()
		})
	}()
}

func (p *Page) startRecording() {
	if p.rec != nil || p.recStopping {
		return
	}
	if p.lastFrame == nil {
		p.recErr = "暂无可录制的画面，请先打开实时预览或抓帧"
		p.recNote = ""
		p.refreshWindow()
		return
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      p.app.Window(),
		Title:       "保存录制视频",
		DefaultPath: defaultRecordPath(),
		Filters: []mygo.FileFilter{
			{Name: "MP4 视频", Extensions: []string{"mp4"}},
			{Name: "GIF 动画", Extensions: []string{"gif"}},
		},
	})
	if err != nil {
		p.recErr = "打开保存对话框失败：" + err.Error()
		p.recNote = ""
		p.refreshWindow()
		return
	}
	if path == "" {
		return
	}
	if filepath.Ext(path) == "" {
		if uvc.FFmpegAvailable() {
			path += ".mp4"
		} else {
			path += ".gif"
		}
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			p.recErr = "创建录制目录失败：" + err.Error()
			p.refreshWindow()
			return
		}
	}
	if !p.live {
		p.live = true
		p.liveApplied = true
		p.openOrStart()
	}
	rec, err := uvc.OpenRecorder(path, uvc.RecordConfig{})
	if err != nil {
		p.recErr = "无法开始录制：" + err.Error()
		p.recNote = ""
		p.refreshWindow()
		return
	}
	p.rec = rec
	p.recLimit = uvc.DefaultRecordDuration
	p.recErr = ""
	p.recNote = fmt.Sprintf("开始录制：%s · %s", rec.Format(), rec.Path())
	if strings.EqualFold(filepath.Ext(path), ".mp4") && rec.Format() == "GIF" {
		p.recNote = "未找到 ffmpeg，已回退为 GIF：" + rec.Path()
	}
	p.refreshWindow()
}

func (p *Page) stopRecording(auto bool) {
	rec := p.rec
	if rec == nil || p.recStopping {
		return
	}
	p.recStopping = true
	done := make(chan struct{})
	p.recDone = done
	p.refreshWindow()
	go func() {
		err := rec.Stop()
		close(done)
		mygo.RunOnMain(func() {
			if p.rec != rec {
				return
			}
			p.rec = nil
			p.recStopping = false
			p.recDone = nil
			p.finishRecordMessage(rec, err, auto)
			p.refreshWindow()
		})
	}()
}

func (p *Page) tickRecording() {
	if p.rec == nil || p.recStopping {
		return
	}
	if p.rec.LimitReached() || (p.recLimit > 0 && p.rec.Elapsed() >= p.recLimit) {
		p.stopRecording(true)
	}
}

// finishRecording 在关闭会话或离开页面时同步收尾，避免录制文件半途而废。
func (p *Page) finishRecording() {
	if done := p.recDone; done != nil {
		<-done
		p.recDone = nil
	}
	rec := p.rec
	if rec == nil {
		p.recStopping = false
		return
	}
	p.rec = nil
	p.recStopping = false
	err := rec.Stop()
	p.finishRecordMessage(rec, err, false)
	if err != nil && p.recErr != "" {
		p.app.Notify(app.NoticeError, p.recErr)
	}
}

func (p *Page) finishRecordMessage(rec uvc.Recorder, err error, auto bool) {
	if err != nil {
		if p.recErr == "" {
			if errors.Is(err, uvc.ErrNoFrames) {
				p.recErr = "录制未捕获到任何帧，未生成有效文件"
			} else {
				p.recErr = "结束录制失败：" + err.Error()
			}
		}
		p.recNote = ""
		return
	}
	p.recErr = ""
	prefix := "录制已保存"
	if auto {
		prefix = "已达到录制上限，已自动保存"
	}
	p.recNote = fmt.Sprintf("%s：%s · %s · %d 帧 · %s",
		prefix, rec.Format(), formatElapsed(rec.Elapsed()), rec.Frames(), rec.Path())
}

func ensureFramePath(path string) string {
	switch ext := strings.ToLower(filepath.Ext(path)); ext {
	case ".png", ".jpg", ".jpeg":
		return path
	case "":
		return path + ".png"
	default:
		return strings.TrimSuffix(path, filepath.Ext(path)) + ".png"
	}
}

func saveFrameFile(path string, src *image.RGBA, mode uvc.ScaleMode) error {
	img := uvc.ScaleRGBA(src, previewWidth, previewHeight, mode)
	var data []byte
	var err error
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".jpg" || ext == ".jpeg" {
		var buf bytes.Buffer
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92})
		data = buf.Bytes()
	} else {
		data, err = encodeFramePNG(img)
	}
	if err != nil {
		return fmt.Errorf("编码帧失败：%w", err)
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("创建目录失败：%w", err)
		}
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("写入帧文件失败：%w", err)
	}
	return nil
}

func encodeFramePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("编码 PNG 失败：%w", err)
	}
	return buf.Bytes(), nil
}

func defaultFramePath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "IMG_" + time.Now().Format("20060102_150405") + ".png"
	}
	return filepath.Join(home, "Pictures", "C-thermal", "frames",
		"IMG_"+time.Now().Format("20060102_150405")+".png")
}

func defaultRecordPath() string {
	ext := ".mp4"
	if !uvc.FFmpegAvailable() {
		ext = ".gif"
	}
	name := "REC_" + time.Now().Format("20060102_150405") + ext
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return name
	}
	return filepath.Join(home, "Videos", "C-thermal", name)
}

func formatElapsed(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	seconds := int(d / time.Second)
	return fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
}

func (p *Page) applyFrame(img *image.RGBA, elapsed time.Duration) {
	if img == nil {
		return
	}
	bounds := img.Bounds()
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
		return
	}
	display := uvc.ScaleRGBA(img, previewWidth, previewHeight, p.scaleMode)
	p.setBitmap(display)
	p.lastFrame = img
	p.seq++
	p.frameTime = elapsed
	p.frameAt = time.Now()
	p.width, p.height = bounds.Dx(), bounds.Dy()
	if p.rec != nil && !p.recStopping {
		switch err := p.rec.Write(img); {
		case errors.Is(err, uvc.ErrRecordLimit), errors.Is(err, uvc.ErrRecordStopped):
			p.stopRecording(true)
		case err != nil:
			p.recErr = "录制写入失败：" + err.Error()
			p.stopRecording(false)
		case p.rec.LimitReached():
			p.stopRecording(true)
		}
	}
	p.refreshWindow()
}

func (p *Page) setBitmap(img *image.RGBA) {
	if p.bmp == nil || p.bmpWidth != previewWidth || p.bmpHeight != previewHeight || p.bmpScale != p.scaleMode {
		p.bmp = ui.NewBitmap(img)
		if p.scaleMode == uvc.Nearest {
			p.bmp.Pixelated()
		}
		p.bmpWidth, p.bmpHeight, p.bmpScale = previewWidth, previewHeight, p.scaleMode
	} else {
		p.bmp.Update(img)
	}
}

func (p *Page) rebuildBitmap() {
	if p.lastFrame == nil {
		return
	}
	p.setBitmap(uvc.ScaleRGBA(p.lastFrame, previewWidth, previewHeight, p.scaleMode))
}

func (p *Page) refreshWindow() {
	w := p.app.Window()
	if w == nil || w.IsDestroyed() {
		return
	}
	w.Update(func() {})
}

func (p *Page) refreshChannels() {
	if time.Since(p.checked.at) < 2*time.Second && !p.checked.at.IsZero() {
		return
	}
	ch := channels{at: time.Now()}
	ch.uvc = devicePresent(`USB\VID_FFE7&PID_0721&MI_00`)
	ch.msc = devicePresent(`USB\VID_FFE7&PID_0721&MI_02`)
	if roots := gallery.CandidateRoots(); len(roots) > 0 {
		ch.sd = roots[0]
	}
	if ports, err := serial.ListPorts(); err == nil {
		if port, ok := serial.FindVCPPort(ports, 0xFFE7, 0x0721); ok {
			ch.cdc = port.Device
		}
	}
	p.checked = ch
}

func (p *Page) uvcCard(c *ui.Context) {
	t := c.Theme()
	common.Card(c).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			box := ui.Box(c).Size(40, 40).Radius(10).Center()
			if p.checked.uvc {
				box.Background(t.Success)
			} else {
				box.Background(t.SurfacePressed)
			}
			box.Children(func() {
				ui.Icon(c, common.IconCamera).FontSize(20).TextColor(t.Background)
			})
			ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, uvcHeadline(p.checked.uvc)).FontSize(15).Bold().SingleLine()
				ui.Text(c, uvcSubline(p.checked.uvc)).FontSize(11).TextColor(t.TextMuted)
			})
		})
		if p.checked.uvc {
			common.StatusPill(c, "UVC 就绪", t.Success).Shrink(0).AlignSelf(ui.Start)
		} else {
			common.StatusPill(c, "未检测到", t.TextMuted).Shrink(0).AlignSelf(ui.Start)
		}
		ui.Divider(c)
		common.KV(c, "视频格式", p.formatLine())
		common.KV(c, "设备接口", `USB\VID_FFE7&PID_0721&MI_00`)
		common.KV(c, "帧率", "由固件按传感器刷新率输出")
		common.Hint(c, "实时预览已接入 Windows Media Foundation，下方预览区直接读取 UVC 原始帧；无需打开系统相机应用。")
	})
}

func (p *Page) channelCard(c *ui.Context) {
	t := c.Theme()
	common.Card(c).Children(func() {
		common.SectionTitle(c, "USB 复合设备通道", "四条通道的实时可用性")
		row := func(name, detail string, ok bool, value string) {
			ui.Row(c).Gap(10).Padding(6, 0).AlignItems(ui.Center).Children(func() {
				common.Dot(c, boolColor(c, ok))
				ui.Column(c).Gap(1).Grow(1).Children(func() {
					ui.Text(c, name).FontSize(13)
					ui.Text(c, detail).FontSize(11).TextColor(t.TextMuted)
				})
				ui.Text(c, value).FontSize(12).TextColor(t.TextMuted)
			})
		}
		st := p.app.Dev.Status()
		row("WinUSB 控制与数据", "EP 0x05 / 0x85 / 0x86 · 参数、按键、截屏", st.State == app.StateOnline || st.State == app.StateBootloader, st.State.String())
		row("UVC 热成像摄像头", "MI_00 · 32×24 YUYV 视频流", p.checked.uvc, presentText(p.checked.uvc))
		row("USB 大容量存储", "MI_02 · SD 卡热图 / UF2 升级盘", p.checked.msc, dash(p.checked.sd))
		row("CDC ACM 虚拟串口", "MI_04 · 固件运行日志", p.checked.cdc != "", dash(p.checked.cdc))
	})
}

func (p *Page) previewCard(c *ui.Context) {
	t := c.Theme()
	common.Card(c).Grow(1).MinHeight(0).Children(func() {
		ui.Row(c).Shrink(0).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(2).Grow(1).Children(func() {
				ui.Text(c, "实时热成像预览").FontSize(15).Bold()
				ui.Text(c, "Media Foundation · UVC 原生热成像数据").FontSize(12).TextColor(t.TextMuted)
			})
			common.StatusPill(c, p.previewStatus(), p.previewStatusColor(c))
		})

		p.previewViewport(c)
		ui.Column(c).Shrink(0).Gap(10).Children(func() {
			p.previewControls(c)
			p.previewStats(c)
		})
	})
}

func (p *Page) previewViewport(c *ui.Context) {
	t := c.Theme()
	bg := ui.Hex("#0a0a0d")
	if p.bmp != nil {
		bg = t.Surface
	}
	ui.Box(c).Grow(1).MinHeight(0).FillWidth().Radius(12).
		Background(bg).Border(1, t.Border).Clip().Center().Children(func() {
		if p.bmp != nil {
			ui.Image(c, p.bmp).Fill().Fit(ui.Contain)
			return
		}
		ui.Column(c).Gap(10).Center().Children(func() {
			ui.Icon(c, common.IconCamera).FontSize(44).TextColor(ui.Hex("#4b4b55"))
			ui.Text(c, p.emptyPreviewText()).FontSize(13).TextColor(ui.Hex("#8b8b96")).TextAlign(ui.Center)
		})
	})
}

func (p *Page) previewControls(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Gap(8).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Switch(c.Key("camera-live"), &p.live).Label("实时预览")
			ui.Text(c, "实时预览").FontSize(12).TextColor(t.TextMuted).SingleLine().Shrink(0)
			ui.Segmented(c.Key("camera-scale"), &p.scaleIdx, scaleLabels...).Label("插值")
		})
		ui.Row(c).Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
			if p.starting || p.grabbing {
				common.Muted(c, "正在读取…")
			}
			save := ui.Button(c.Key("camera-save"), "保存帧").Disabled(p.lastFrame == nil || p.frameBusy)
			save.OnClick(p.saveFrame)
			copyFrame := ui.Button(c.Key("camera-copy"), "复制帧").Disabled(p.lastFrame == nil || p.frameBusy)
			copyFrame.OnClick(p.copyFrame)
			if p.rec == nil {
				record := ui.Button(c.Key("camera-record"), "开始录制").
					Disabled(p.lastFrame == nil || p.recStopping)
				record.OnClick(p.startRecording)
			} else {
				stop := ui.PrimaryButton(c.Key("camera-record-stop"), "停止并保存").Disabled(p.recStopping)
				stop.OnClick(func() { p.stopRecording(false) })
			}
			ui.PrimaryButton(c.Key("camera-grab"), "立即抓帧").Disabled(p.grabbing || p.starting).
				OnClick(p.grabOnce)
		})
	})
}

func (p *Page) previewStats(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Gap(24).AlignItems(ui.Start).Children(func() {
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			common.KV(c, "设备", dash(p.camName))
			common.KV(c, "像素格式", dash(p.format))
			common.KV(c, "分辨率", p.sizeLine())
		})
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			common.KV(c, "帧序号", fmt.Sprintf("%d", p.seq))
			common.KV(c, "单帧耗时", p.frameTimeLine())
			common.KV(c, "最近帧", common.FormatClock(p.frameAt))
		})
	})
	if p.rec != nil {
		ui.Row(c).Gap(10).Padding(10, 12).Radius(8).AlignItems(ui.Center).
			Background(t.Background).Border(1, t.Border).Children(func() {
			common.Dot(c, t.Danger)
			ui.Column(c).Gap(2).Grow(1).Children(func() {
				ui.Text(c, fmt.Sprintf("录制中 %s · %d 帧", formatElapsed(p.rec.Elapsed()), p.rec.Frames())).
					FontSize(12).Bold()
				ui.Text(c, fmt.Sprintf("%s · %s · 上限 %s",
					p.rec.Format(), p.rec.Path(), formatElapsed(p.recLimit))).
					FontSize(11).TextColor(t.TextMuted)
			})
			if p.recStopping {
				common.StatusPill(c, "正在保存", t.Warning)
			}
		})
	}
	if p.frameErr != "" {
		noticeLine(c, p.frameErr, false)
	} else if p.frameNote != "" {
		noticeLine(c, p.frameNote, true)
	}
	if p.recErr != "" {
		noticeLine(c, p.recErr, false)
	} else if p.recNote != "" {
		noticeLine(c, p.recNote, true)
	}
	if p.camErr != "" {
		ui.Row(c).Gap(10).Padding(10, 12).Radius(8).AlignItems(ui.Center).
			Background(t.Background).Border(1, t.Border).Children(func() {
			ui.Icon(c, common.IconAlert).FontSize(15).TextColor(t.Danger)
			ui.Text(c, p.camErr).FontSize(12).TextColor(t.Danger).Grow(1)
			ui.Button(c.Key("camera-retry"), "重试").OnClick(p.retry)
		})
	}
}

func (p *Page) previewStatus() string {
	switch {
	case p.camErr != "":
		return "预览异常"
	case p.starting:
		return "正在打开"
	case p.sess == nil:
		if p.bmp != nil {
			return "已暂停"
		}
		return "未打开"
	case p.sess.cancel != nil:
		return "预览中"
	case p.sess.cam != nil:
		return "已暂停"
	default:
		return "未打开"
	}
}

func (p *Page) previewStatusColor(c *ui.Context) ui.Color {
	t := c.Theme()
	switch {
	case p.camErr != "":
		return t.Danger
	case p.starting:
		return t.Warning
	case p.sess != nil && p.sess.cancel != nil:
		return t.Success
	default:
		return t.TextMuted
	}
}

func (p *Page) emptyPreviewText() string {
	switch {
	case p.starting:
		return "正在通过 Media Foundation 打开 UVC 摄像头…"
	case p.camErr != "":
		return "摄像头暂不可用，请查看下方错误信息"
	case p.live:
		return "正在等待第一帧热成像数据…"
	default:
		return "实时预览已关闭，点击「立即抓帧」获取一帧"
	}
}

func (p *Page) formatLine() string {
	if p.format != "" {
		return fmt.Sprintf("%d × %d %s · 免驱 UVC 摄像头", p.width, p.height, p.format)
	}
	return "32 × 24 YUYV · 免驱 UVC 摄像头"
}

func (p *Page) sizeLine() string {
	if p.width > 0 && p.height > 0 {
		return fmt.Sprintf("%d × %d", p.width, p.height)
	}
	return "—"
}

func (p *Page) frameTimeLine() string {
	if p.frameTime <= 0 {
		return "—"
	}
	return fmt.Sprintf("%d ms", p.frameTime.Milliseconds())
}

func noticeLine(c *ui.Context, text string, ok bool) {
	t := c.Theme()
	tone := t.Danger
	icon := common.IconAlert
	if ok {
		tone = t.Success
		icon = common.IconCheck
	}
	ui.Row(c).Gap(10).Padding(10, 12).Radius(8).AlignItems(ui.Center).
		Background(t.Background).Border(1, t.Border).Children(func() {
		ui.Icon(c, icon).FontSize(15).TextColor(tone)
		ui.Text(c, text).FontSize(12).TextColor(tone).Grow(1)
	})
}

func devicePresent(instance string) bool {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Enum\`+instance, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	return true
}

func uvcHeadline(ok bool) string {
	if ok {
		return "C-thermal 摄像头已就绪"
	}
	return "未检测到 UVC 摄像头"
}

func uvcSubline(ok bool) string {
	if ok {
		return "Windows 已识别设备的 UVC 接口，可在下方直接实时预览"
	}
	return "请连接设备；若已连接，检查设备管理器中的相机类设备"
}

func presentText(ok bool) string {
	if ok {
		return "已枚举"
	}
	return "—"
}

func boolColor(c *ui.Context, ok bool) ui.Color {
	t := c.Theme()
	if ok {
		return t.Success
	}
	return t.TextMuted
}

func dash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

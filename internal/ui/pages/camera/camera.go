package camera

import (
	"context"
	"fmt"
	"image"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows/registry"

	"c-thermal-studio/internal/app"
	"c-thermal-studio/internal/gallery"
	"c-thermal-studio/internal/serial"
	"c-thermal-studio/internal/ui/common"
	"c-thermal-studio/internal/uvc"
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

	live         bool
	liveApplied  bool
	pixelated    bool
	pixelApplied bool

	sess        *session
	starting    bool
	camErr      string
	camName     string
	format      string
	width       int
	height      int
	pendingGrab bool
	grabbing    bool

	bmp          *ui.Bitmap
	bmpWidth     int
	bmpHeight    int
	bmpPixelated bool
	lastFrame    *image.RGBA
	seq          uint64
	frameTime    time.Duration
	frameAt      time.Time
}

func New(a *app.App) *Page {
	return &Page{app: a, live: true, pixelated: true, pixelApplied: true}
}

func (p *Page) View(c *ui.Context) {
	p.refreshChannels()
	root := common.PageBody(c, func() {
		p.uvcCard(c)
		p.previewCard(c)
		p.channelCard(c)
	})
	root.OnUnmount(p.shutdown)
	p.reconcile()
	if p.live && p.sess != nil && p.sess.cancel != nil {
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
		}
		changed = true
	}
	if p.pixelated != p.pixelApplied {
		p.pixelApplied = p.pixelated
		p.rebuildBitmap()
		changed = true
	}
	if changed {
		p.refreshWindow()
	}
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

func (p *Page) applyFrame(img *image.RGBA, elapsed time.Duration) {
	if img == nil {
		return
	}
	bounds := img.Bounds()
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
		return
	}
	if p.bmp == nil || p.bmpWidth != bounds.Dx() || p.bmpHeight != bounds.Dy() || p.bmpPixelated != p.pixelated {
		p.bmp = ui.NewBitmap(img)
		if p.pixelated {
			p.bmp.Pixelated()
		}
		p.bmpWidth, p.bmpHeight = bounds.Dx(), bounds.Dy()
		p.bmpPixelated = p.pixelated
	} else {
		p.bmp.Update(img)
	}
	p.lastFrame = img
	p.seq++
	p.frameTime = elapsed
	p.frameAt = time.Now()
	p.width, p.height = bounds.Dx(), bounds.Dy()
	p.refreshWindow()
}

func (p *Page) rebuildBitmap() {
	if p.lastFrame == nil {
		return
	}
	bounds := p.lastFrame.Bounds()
	p.bmp = ui.NewBitmap(p.lastFrame)
	if p.pixelated {
		p.bmp.Pixelated()
	}
	p.bmpWidth, p.bmpHeight = bounds.Dx(), bounds.Dy()
	p.bmpPixelated = p.pixelated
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
		ui.Row(c).Gap(14).AlignItems(ui.Center).Children(func() {
			box := ui.Box(c).Size(64, 64).Radius(14).Center()
			if p.checked.uvc {
				box.Background(t.Success)
			} else {
				box.Background(t.SurfacePressed)
			}
			box.Children(func() {
				ui.Icon(c, common.IconCamera).FontSize(30).TextColor(t.Background)
			})
			ui.Column(c).Gap(3).Grow(1).Children(func() {
				ui.Text(c, uvcHeadline(p.checked.uvc)).FontSize(18).Bold()
				ui.Text(c, uvcSubline(p.checked.uvc)).FontSize(12).TextColor(t.TextMuted)
			})
			if p.checked.uvc {
				common.StatusPill(c, "UVC 就绪", t.Success)
			} else {
				common.StatusPill(c, "未检测到", t.TextMuted)
			}
		})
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
	common.Card(c).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(2).Grow(1).Children(func() {
				ui.Text(c, "实时热成像预览").FontSize(15).Bold()
				ui.Text(c, "Media Foundation · UVC 原生热成像数据").FontSize(12).TextColor(t.TextMuted)
			})
			common.StatusPill(c, p.previewStatus(), p.previewStatusColor(c))
		})

		p.previewViewport(c)
		p.previewControls(c)
		p.previewStats(c)
	})
}

func (p *Page) previewViewport(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Justify(ui.Center).Children(func() {
		ui.Box(c).Width(760).MaxWidthPercent(100).AspectRatio(4.0/3.0).Radius(12).
			Background(ui.Hex("#0a0a0d")).Border(1, t.Border).Clip().Center().Children(func() {
			if p.bmp != nil {
				ui.Image(c, p.bmp).Fill().Fit(ui.Contain)
				return
			}
			ui.Column(c).Gap(10).Center().Children(func() {
				ui.Icon(c, common.IconCamera).FontSize(44).TextColor(ui.Hex("#4b4b55"))
				ui.Text(c, p.emptyPreviewText()).FontSize(13).TextColor(ui.Hex("#8b8b96")).TextAlign(ui.Center)
			})
		})
	})
}

func (p *Page) previewControls(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
		ui.Switch(c.Key("camera-live"), &p.live).Label("实时预览")
		ui.Text(c, "实时预览").FontSize(12).TextColor(t.TextMuted)
		ui.Switch(c.Key("camera-pixelated"), &p.pixelated).Label("像素风")
		ui.Text(c, "像素风").FontSize(12).TextColor(t.TextMuted)
		ui.Spacer(c)
		if p.starting || p.grabbing {
			common.Muted(c, "正在读取…")
		}
		ui.PrimaryButton(c.Key("camera-grab"), "立即抓帧").Disabled(p.grabbing || p.starting).
			OnClick(p.grabOnce)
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

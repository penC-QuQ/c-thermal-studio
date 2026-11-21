package analysis

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"c-thermal-studio/internal/app"
	"c-thermal-studio/internal/protocol"
	"c-thermal-studio/internal/thermal"
	"c-thermal-studio/internal/ui/common"
)

const (
	renderWidth  = 640
	renderHeight = 480

	seriesCapacity = 600
	seriesWindow   = 60 * time.Second

	staleHint    = "设备当前未采样，请在设备上返回热成像页面"
	viewportHint = "十字线：悬停像素 · MAX / MIN / C：最高 / 最低 / 中心 · 拖拽范围会钳制在 32×24 网格内"
)

const (
	keyLive          = "analysis-live"
	keyInterval      = "analysis-interval"
	keyPalette       = "analysis-palette"
	keySpanMode      = "analysis-span-mode"
	keySpanMin       = "analysis-span-min"
	keySpanMax       = "analysis-span-max"
	keyIsotherm      = "analysis-isotherm"
	keyIsothermValue = "analysis-isotherm-value"
	keyMode          = "analysis-mode"
	keyExportFrame   = "analysis-export-frame"
	keyExportSeries  = "analysis-export-series"
	keyExportReport  = "analysis-export-report"
	keyViewport      = "analysis-viewport"
)

var (
	intervalValues = []time.Duration{100 * time.Millisecond, 200 * time.Millisecond, 500 * time.Millisecond}
	intervalLabels = []string{"100 ms", "200 ms", "500 ms"}
	modeLabels     = []string{"单点", "矩形", "线段"}
	spanModeLabels = []string{"自动", "手动"}
)

type gridPoint struct {
	X, Y int
}

type renderKey struct {
	seq      uint32
	at       int64
	palette  thermal.Palette
	min      float32
	max      float32
	isotherm bool
	iso      float32
}

type Page struct {
	app *app.App

	live          bool
	interval      int
	palette       int
	spanMode      int
	checkSpanMode int
	manualMin     float64
	manualMax     float64
	isotherm      bool
	isothermC     float64
	mode          int

	frame  *protocol.ThermalFrame
	info   app.ThermalInfo
	series *thermal.Series
	full   thermal.Stats
	maxAt  gridPoint
	minAt  gridPoint
	midAt  gridPoint
	hasExt bool

	rectActive bool
	rectStart  gridPoint
	rectEnd    gridPoint
	rectStats  thermal.Stats
	lineActive bool
	lineStart  gridPoint
	lineEnd    gridPoint
	profile    []float32

	dragging    bool
	point       gridPoint
	pointActive bool

	hover   gridPoint
	hoverOK bool

	bmp         *ui.Bitmap
	render      renderKey
	rendered    bool
	renderCount uint64

	viewW float32
	viewH float32

	busy     bool
	busyNote string
	note     string
	errText  string

	keys []string
}

func New(a *app.App) *Page {
	return &Page{
		app:       a,
		live:      true,
		interval:  1,
		palette:   int(thermal.PaletteIron),
		manualMin: -20,
		manualMax: 120,
		isothermC: 40,
		series:    thermal.NewSeries(seriesCapacity),
		spanMode:  0,
	}
}

// Activate 让分析页接管热成像采样。
func (p *Page) Activate() {
	p.live = true
	p.interval = 1
	p.app.Thm.SetInterval(intervalValues[p.interval])
	p.app.Thm.SetWanted(true)
}

// Deactivate 停止分析页发起的采样请求。
func (p *Page) Deactivate() {
	p.app.Thm.SetWanted(false)
}

func (p *Page) View(c *ui.Context) {
	p.keys = p.keys[:0]
	p.syncSpanMode()
	p.sync()
	p.body(c)
	if p.online() && p.live {
		c.After(250 * time.Millisecond)
	} else if p.online() {
		c.After(time.Second)
	} else {
		c.After(2 * time.Second)
	}
}

func (p *Page) syncSpanMode() {
	if p.spanMode == p.checkSpanMode {
		return
	}
	if p.spanMode == 1 {
		if p.frame == nil {
			return
		}
		auto := thermal.AutoSpan(p.frame)
		p.manualMin, p.manualMax = float64(auto.Min), float64(auto.Max)
	}
	p.checkSpanMode = p.spanMode
}

func (p *Page) sync() {
	p.info = p.app.Thm.Info()
	frame, _, _ := p.app.Thm.Last()
	if frame != nil && frame != p.frame {
		p.applyFrame(frame)
	}
	p.ensureRender()
}

func (p *Page) applyFrame(frame *protocol.ThermalFrame) {
	p.frame = frame
	p.series.Append(frame)
	p.full = thermal.RegionStats(frame, thermal.Region{
		X0: 0, Y0: 0,
		X1: protocol.ThermalCols - 1, Y1: protocol.ThermalRows - 1,
	})
	p.findExtrema()
	p.refreshSelections()
}

func (p *Page) findExtrema() {
	p.maxAt = gridPoint{X: protocol.ThermalCols / 2, Y: protocol.ThermalRows / 2}
	p.minAt = p.maxAt
	p.midAt = p.maxAt
	p.hasExt = false
	if p.frame == nil {
		return
	}
	min, max := float32(math.Inf(1)), float32(math.Inf(-1))
	for y := 0; y < protocol.ThermalRows; y++ {
		for x := 0; x < protocol.ThermalCols; x++ {
			temp := p.frame.Temps[y*protocol.ThermalCols+x]
			if math.IsNaN(float64(temp)) || math.IsInf(float64(temp), 0) {
				continue
			}
			if !p.hasExt || temp < min {
				min = temp
				p.minAt = gridPoint{X: x, Y: y}
			}
			if !p.hasExt || temp > max {
				max = temp
				p.maxAt = gridPoint{X: x, Y: y}
			}
			p.hasExt = true
		}
	}
}

func (p *Page) refreshSelections() {
	if p.frame == nil {
		return
	}
	if p.rectActive {
		p.rectStats = thermal.RegionStats(p.frame, regionFromPoints(p.rectStart, p.rectEnd))
	}
	if p.lineActive {
		p.profile = thermal.LineProfile(p.frame, p.lineStart.X, p.lineStart.Y, p.lineEnd.X, p.lineEnd.Y)
	}
}

func (p *Page) online() bool {
	return p.app.Dev.Status().State == app.StateOnline
}

func (p *Page) paletteValue() thermal.Palette {
	if p.palette < 0 || p.palette > int(thermal.PaletteBlackHot) {
		return thermal.PaletteIron
	}
	return thermal.Palette(p.palette)
}

func (p *Page) currentSpan() thermal.Span {
	if p.spanMode == 0 {
		return thermal.AutoSpan(p.frame)
	}
	lo, hi := float32(p.manualMin), float32(p.manualMax)
	if hi < lo {
		lo, hi = hi, lo
	}
	if hi-lo < 0.1 {
		hi = lo + 0.1
	}
	return thermal.Span{Min: lo, Max: hi}
}

func (p *Page) isothermPtr() *float32 {
	if !p.isotherm {
		return nil
	}
	v := float32(p.isothermC)
	return &v
}

func (p *Page) ensureRender() {
	if p.frame == nil {
		return
	}
	span := p.currentSpan()
	key := renderKey{
		seq:      p.frame.Seq,
		at:       p.frame.At.UnixNano(),
		palette:  p.paletteValue(),
		min:      span.Min,
		max:      span.Max,
		isotherm: p.isotherm,
		iso:      float32(p.isothermC),
	}
	if p.rendered && key == p.render {
		return
	}
	img := thermal.Render(p.frame, thermal.RenderOptions{
		Palette:  key.palette,
		Span:     span,
		Width:    renderWidth,
		Height:   renderHeight,
		Smooth:   true,
		Isotherm: p.isothermPtr(),
	})
	if p.bmp == nil {
		p.bmp = ui.NewBitmap(img)
	} else {
		p.bmp.Update(img)
	}
	p.render = key
	p.rendered = true
	p.renderCount++
}

func (p *Page) stale() bool {
	if p.frame == nil || !p.online() || !p.live {
		return false
	}
	err := p.info.Error
	if strings.Contains(err, "stale") || strings.Contains(err, "没有新的热成像帧") {
		return true
	}
	if !p.frame.At.IsZero() && time.Since(p.frame.At) > 3*time.Second {
		return true
	}
	return false
}

func (p *Page) ageText() string {
	if p.frame == nil || p.frame.At.IsZero() {
		return "—"
	}
	age := time.Since(p.frame.At)
	if age < 0 {
		age = 0
	}
	if age < time.Second {
		return fmt.Sprintf("%d ms", age.Milliseconds())
	}
	if age < time.Minute {
		return fmt.Sprintf("%.1f 秒", age.Seconds())
	}
	return fmt.Sprintf("%d 分 %d 秒", int(age.Minutes()), int(age.Seconds())%60)
}

func (p *Page) body(c *ui.Context) {
	ui.Column(c).Fill().MinHeight(0).Padding(20).Gap(12).Children(func() {
		p.toolbar(c)
		ui.Row(c).Grow(1).MinHeight(0).Gap(16).AlignItems(ui.Stretch).Children(func() {
			ui.Column(c).Grow(1).MinHeight(0).Children(func() {
				p.viewportCard(c)
			})
			ui.Column(c).Width(320).FillHeight().MinHeight(0).Gap(12).Children(func() {
				p.exportBar(c)
				common.PanelScroll(c, func() {
					ui.Column(c).Gap(12).FillWidth().Padding(0, 0, 8, 0).Children(func() {
						p.infoCard(c)
						p.histogramCard(c)
						p.seriesCard(c)
					})
				})
			})
		})
	})
}

func (p *Page) toolbar(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Shrink(0).Padding(12, 14).Gap(10).Radius(10).
		Background(t.Surface).Border(1, t.Border).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
			ui.Icon(c, common.IconAnalysis).FontSize(18).TextColor(t.Accent)
			ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, "测温分析").FontSize(15).Bold()
				p.toolbarStatus(c)
			})
			toolGroup(c, "实时分析", func() {
				p.liveSwitch(c)
			})
			toolGroup(c, "采样间隔", func() {
				seg := ui.Segmented(c.Key(p.k(keyInterval)), &p.interval, intervalLabels...).
					Label("采样间隔")
				seg.Disabled(!p.online())
				if seg.Changed() {
					p.app.Thm.SetInterval(intervalValues[clampInt(p.interval, 0, len(intervalValues)-1)])
				}
			})
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
			toolGroup(c, "调色板", func() {
				ui.Segmented(c.Key(p.k(keyPalette)), &p.palette,
					thermal.PaletteIron.String(), thermal.PaletteRainbow.String(),
					thermal.PaletteWhiteHot.String(), thermal.PaletteBlackHot.String()).
					Label("调色板")
			})
			toolGroup(c, "色阶", func() {
				ui.Segmented(c.Key(p.k(keySpanMode)), &p.spanMode, spanModeLabels...).
					Label("色阶模式")
			})
			if p.spanMode == 1 {
				toolGroup(c, "下限", func() {
					ui.Slider(c.Key(p.k(keySpanMin)), &p.manualMin, -20, 160).
						Width(68).Label("色阶下限")
					ui.Text(c, fmt.Sprintf("%.1f", p.manualMin)).FontSize(11).TextColor(t.TextMuted)
				})
				toolGroup(c, "上限", func() {
					ui.Slider(c.Key(p.k(keySpanMax)), &p.manualMax, -20, 160).
						Width(68).Label("色阶上限")
					ui.Text(c, fmt.Sprintf("%.1f", p.manualMax)).FontSize(11).TextColor(t.TextMuted)
				})
			} else if p.frame != nil {
				span := p.currentSpan()
				ui.Text(c, fmt.Sprintf("当前 %.1f ~ %.1f °C", span.Min, span.Max)).
					FontSize(11).TextColor(t.TextMuted)
			}
			toolGroup(c, "测量模式", func() {
				ui.Segmented(c.Key(p.k(keyMode)), &p.mode, modeLabels...).Label("测量模式")
			})
		})
		ui.Row(c).Gap(14).AlignItems(ui.Center).Wrap().Children(func() {
			toolGroup(c, "等温线", func() {
				iso := ui.Switch(c.Key(p.k(keyIsotherm)), &p.isotherm).Label("等温线")
				iso.Disabled(p.frame == nil)
			})
			toolGroup(c, "阈值", func() {
				slider := ui.Slider(c.Key(p.k(keyIsothermValue)), &p.isothermC, -20, 160).
					Width(120).Label("等温线阈值")
				slider.Disabled(!p.isotherm)
				ui.Text(c, fmt.Sprintf("%.1f °C", p.isothermC)).
					FontSize(11).TextColor(t.TextMuted)
			})
		})
	})
}

func (p *Page) exportBar(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Shrink(0).Height(112).Padding(12).Gap(8).Radius(10).
		Background(t.Surface).Border(1, t.Border).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
			frameDisabled := exportDisabled(p.frame != nil, p.online(), p.busy)
			seriesDisabled := exportDisabled(p.series.Len() > 0, p.online(), p.busy)
			btn := ui.PrimaryButton(c.Key(p.k(keyExportFrame)), "导出当前帧 CSV")
			btn.Disabled(frameDisabled)
			btn.OnClick(p.exportFrame)
			btn = ui.Button(c.Key(p.k(keyExportSeries)), "导出曲线 CSV")
			btn.Disabled(seriesDisabled)
			btn.OnClick(p.exportSeries)
			btn = ui.Button(c.Key(p.k(keyExportReport)), "保存分析报告")
			btn.Disabled(exportDisabled(p.frame != nil, p.online(), p.busy))
			btn.OnClick(p.exportReport)
		})
	})
}

func (p *Page) toolbarStatus(c *ui.Context) {
	t := c.Theme()
	switch {
	case p.errText != "":
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, common.IconAlert).FontSize(12).TextColor(t.Danger)
			ui.Text(c, p.errText).FontSize(11).TextColor(t.Danger).SingleLine()
		})
	case p.note != "":
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, common.IconCheck).FontSize(12).TextColor(t.Success)
			ui.Text(c, p.note).FontSize(11).TextColor(t.Success).SingleLine()
		})
	case p.busy:
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Spinner(c)
			ui.Text(c, p.busyNote).FontSize(11).TextColor(t.TextMuted).SingleLine()
		})
	default:
		ui.Text(c, "768 点温度矩阵 · 区域统计 · 温度曲线").FontSize(11).TextColor(t.TextMuted).SingleLine()
	}
}

func (p *Page) applyLive() {
	if p.live {
		p.app.Thm.SetInterval(intervalValues[clampInt(p.interval, 0, len(intervalValues)-1)])
	}
	p.app.Thm.SetWanted(p.live)
	p.note = ""
	p.errText = ""
}

func toolGroup(c *ui.Context, label string, build func()) {
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(c.Theme().TextMuted).SingleLine().Shrink(0)
		build()
	})
}

func (p *Page) liveSwitch(c *ui.Context) {
	t := c.Theme()
	enabled := p.online()
	sw := ui.SwitchBase(c.Key(p.k(keyLive)), &p.live).Label("实时分析").Size(54, 30)
	sw.Disabled(!enabled)
	sw.Draw(func(pr *ui.Painter, r ui.Rect) {
		onColor := t.Accent
		offColor := t.Border.Mix(t.Text, 0.15)
		if !enabled {
			onColor = onColor.Mix(t.Background, 0.55)
			offColor = offColor.Mix(t.Background, 0.4)
		}
		track := offColor
		if p.live {
			track = onColor
		}
		pr.Fill(r, track, r.H/2)

		d := r.H - 6
		x := r.X + 3
		if p.live {
			x = r.X + r.W - d - 3
		}
		knob := ui.Rect{X: x, Y: r.Y + 3, W: d, H: d}
		pr.Fill(knob, ui.Hex("#ffffff"), d/2)
	})
	if sw.Changed() {
		p.applyLive()
	}
}

func (p *Page) banner(c *ui.Context) {
	t := c.Theme()
	if !p.online() {
		banner(c, common.IconUsb, "设备未连接", "连接 C-thermal 后可开始实时测温分析；导出与采样已禁用。", t.Danger)
		return
	}
	if p.stale() {
		banner(c, common.IconAlert, staleHint, "已保留最后一帧；设备回到热成像页面后将自动恢复。", t.Warning)
		return
	}
	if p.frame == nil {
		banner(c, common.IconClock, "正在等待第一帧热成像数据…", "请确认设备停留在热成像页面。", t.Accent)
		return
	}
	if p.info.Error != "" {
		banner(c, common.IconAlert, "热成像读取异常", p.info.Error, t.Warning)
	}
}

func banner(c *ui.Context, svg *ui.SVG, title, desc string, color ui.Color) {
	t := c.Theme()
	ui.Row(c).Absolute().Left(12).Right(12).Bottom(12).IgnoreInput(true).
		Gap(10).Padding(8, 12).Radius(8).AlignItems(ui.Center).
		Background(t.Surface).Border(1, t.Border).Children(func() {
		ui.Icon(c, svg).FontSize(15).TextColor(color)
		ui.Column(c).Gap(1).Grow(1).Children(func() {
			ui.Text(c, title).FontSize(12).Bold().TextColor(color).SingleLine()
			ui.Text(c, desc).FontSize(11).TextColor(t.TextMuted).SingleLine()
		})
	})
}

func (p *Page) viewportCard(c *ui.Context) {
	t := c.Theme()
	common.Card(c).Grow(1).MinHeight(0).Children(func() {
		ui.Row(c).Shrink(0).Gap(10).AlignItems(ui.Center).Children(func() {
			desc := "悬停读取像素温度，拖拽建立矩形区域或线段剖面"
			ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, "实时温度矩阵").FontSize(15).Bold()
				ui.Text(c, desc).FontSize(12).TextColor(t.TextMuted).MaxLines(1).Tooltip(desc)
			})
			common.StatusPill(c, p.viewportStatus(), p.viewportStatusColor(c)).Shrink(0)
		})
		p.viewport(c)
		if _, h := c.Size(); h >= 780 {
			ui.Row(c).Shrink(0).Gap(14).AlignItems(ui.Center).Wrap().Children(func() {
				common.Muted(c, "十字线：悬停像素")
				common.Muted(c, "MAX / MIN / C：最高 / 最低 / 中心")
				common.Muted(c, "拖拽范围会钳制在 32×24 网格内")
			})
		}
	})
}

func (p *Page) viewportStatus() string {
	switch {
	case !p.online():
		return "设备未连接"
	case p.stale():
		return "数据过期"
	case p.frame == nil:
		return "等待首帧"
	case p.live:
		return "采样中"
	default:
		return "已暂停"
	}
}

func (p *Page) viewportStatusColor(c *ui.Context) ui.Color {
	t := c.Theme()
	switch {
	case !p.online():
		return t.Danger
	case p.stale():
		return t.Warning
	case p.frame == nil:
		return t.Accent
	case p.live:
		return t.Success
	default:
		return t.TextMuted
	}
}

func (p *Page) viewport(c *ui.Context) {
	t := c.Theme()
	bg := ui.Hex("#0a0a0d")
	if p.bmp != nil {
		bg = t.Surface
	}
	box := ui.Box(c).Key(p.k(keyViewport)).Grow(1).MinHeight(0).FillWidth().Radius(10).
		Background(bg).Border(1, t.Border).Clip().
		Cursor(ui.CursorCrosshair).Tooltip("悬停读取温度 · 拖拽建立测量区域 · " + viewportHint)
	box.Draw(func(pr *ui.Painter, r ui.Rect) {
		p.viewW, p.viewH = r.W, r.H
		p.drawViewport(pr, r)
	})
	box.HandleInput(func(ev ui.InputEvent) bool {
		return p.viewportInput(ev)
	})
	box.Children(func() {
		if p.bmp == nil {
			ui.Column(c).Fill().Gap(10).Center().Padding(20).Children(func() {
				ui.Icon(c, common.IconAnalysis).FontSize(40).TextColor(ui.Hex("#4b4b55"))
				ui.Text(c, p.emptyText()).FontSize(13).TextColor(ui.Hex("#8b8b96")).
					TextAlign(ui.Center).MaxWidth(420)
				if p.online() && p.frame == nil {
					ui.Spinner(c)
				}
			})
		}
		p.banner(c)
	})
	if x, y, over := box.PointerPosition(); over && p.viewW > 0 && p.viewH > 0 {
		if pt, ok := pointToGrid(x, y, p.viewW, p.viewH); ok {
			p.hover, p.hoverOK = pt, true
		} else {
			p.hoverOK = false
		}
	} else {
		p.hoverOK = false
	}
}

func (p *Page) emptyText() string {
	switch {
	case !p.online():
		return "设备未连接，连接后可查看实时温度矩阵"
	case p.stale():
		return "尚未获取热成像帧 · " + staleHint
	case p.frame == nil && p.live:
		return "正在等待第一帧热成像数据，请确认设备停留在热成像页面"
	case p.frame == nil:
		return "实时分析已暂停，打开实时分析后等待首帧"
	default:
		return "等待热成像数据"
	}
}

func (p *Page) infoCard(c *ui.Context) {
	t := c.Theme()
	common.Card(c).Children(func() {
		common.SectionTitle(c, "读数与设备状态", "设备上报值与当前色阶范围")

		if p.frame == nil {
			ui.Column(c).Height(120).Center().Gap(8).Children(func() {
				ui.Icon(c, common.IconThermo).FontSize(26).TextColor(t.TextMuted)
				ui.Text(c, "暂无热成像帧").FontSize(12).TextColor(t.TextMuted)
			})
			return
		}

		common.KV(c, "最高温度", formatTemp(p.full.Max))
		common.KV(c, "最低温度", formatTemp(p.full.Min))
		common.KV(c, "中心温度", formatTemp(p.frame.Center))
		common.KV(c, "平均温度", formatTemp(p.full.Mean))
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "环境温度").FontSize(12).TextColor(t.TextMuted).Width(96)
			ui.Column(c).Gap(1).Grow(1).Children(func() {
				ui.Text(c, "TaRaw "+formatTemp(p.frame.TaRaw)).FontSize(11).SingleLine()
				ui.Text(c, "TaUsed "+formatTemp(p.frame.TaUsed)).FontSize(11).SingleLine()
			})
		})
		common.KV(c, "像素坐标", p.pixelText())
		common.KV(c, "帧序号", fmt.Sprintf("#%d · 接收 %d", p.frame.Seq, p.info.Seq))
		common.KV(c, "帧龄", p.ageText())
		common.KV(c, "有效像素", fmt.Sprintf("%d / %d", p.full.Valid, p.full.Total))
		common.KV(c, "数据方向", orientationText(p.frame.XFlipped))

		if p.stale() {
			ui.Row(c).Gap(8).Padding(8, 10).Radius(7).AlignItems(ui.Center).
				Background(t.Background).Border(1, t.Border).Children(func() {
				ui.Icon(c, common.IconAlert).FontSize(14).TextColor(t.Warning)
				ui.Text(c, staleHint).FontSize(11).TextColor(t.Warning).Grow(1)
			})
		}

		if p.rectActive {
			ui.Divider(c)
			common.SectionTitle(c, "区域统计", p.rectLine())
			common.KV(c, "区域最高", formatTemp(p.rectStats.Max))
			common.KV(c, "区域最低", formatTemp(p.rectStats.Min))
			common.KV(c, "区域平均", formatTemp(p.rectStats.Mean))
			common.KV(c, "区域中心", formatTemp(p.rectStats.Center))
			common.KV(c, "有效像素", fmt.Sprintf("%d / %d", p.rectStats.Valid, p.rectStats.Total))
		}

		if p.lineActive {
			ui.Divider(c)
			common.SectionTitle(c, "线段剖面", p.lineLine())
			common.KV(c, "采样点数", fmt.Sprintf("%d", len(p.profile)))
			if s, ok := profileStats(p.profile); ok {
				common.KV(c, "剖面最高", formatTemp(s.Max))
				common.KV(c, "剖面最低", formatTemp(s.Min))
				common.KV(c, "剖面平均", formatTemp(s.Mean))
			}
			box := ui.Box(c).FillWidth().Height(96).Background(t.Background).
				Border(1, t.Border).Radius(8)
			box.Draw(func(pr *ui.Painter, r ui.Rect) {
				p.drawProfile(pr, r)
			})
		}

		ui.Divider(c)
		span := p.currentSpan()
		ui.Text(c, "色标").FontSize(12).TextColor(t.TextMuted)
		bar := ui.Box(c).FillWidth().Height(14).Radius(7).Clip()
		bar.Draw(func(pr *ui.Painter, r ui.Rect) {
			p.drawColorbar(pr, r)
		})
		ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			ui.Text(c, formatTemp(span.Min)).FontSize(11).TextColor(t.TextMuted)
			ui.Text(c, formatTemp(span.Max)).FontSize(11).TextColor(t.TextMuted)
		})
		common.KV(c, "调色板", p.paletteValue().String())
		common.KV(c, "色阶模式", spanModeText(p.spanMode))
		if p.isotherm {
			common.KV(c, "等温线", formatTemp(float32(p.isothermC)))
		}
	})
}

func (p *Page) pixelText() string {
	pt, ok := p.hover, p.hoverOK
	if !ok && p.pointActive {
		pt, ok = p.point, true
	}
	if !ok || p.frame == nil {
		return "—"
	}
	temp := p.frame.Temps[pt.Y*protocol.ThermalCols+pt.X]
	return fmt.Sprintf("列 %d / 行 %d · %s", pt.X, pt.Y, formatTemp(temp))
}

func (p *Page) rectLine() string {
	r := regionFromPoints(p.rectStart, p.rectEnd)
	return fmt.Sprintf("列 %d–%d · 行 %d–%d", r.X0, r.X1, r.Y0, r.Y1)
}

func (p *Page) lineLine() string {
	return fmt.Sprintf("(%d,%d) → (%d,%d)", p.lineStart.X, p.lineStart.Y, p.lineEnd.X, p.lineEnd.Y)
}

func (p *Page) histogramCard(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Height(190).Shrink(0).Padding(4, 12).Gap(6).Radius(12).
		Background(t.Surface).Border(1, t.Border).Children(func() {
		ui.Column(c).Shrink(0).Gap(2).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "温度直方图").FontSize(13).Bold()
				ui.Spacer(c)
				if p.frame != nil {
					span := p.currentSpan()
					ui.Text(c, fmt.Sprintf("%s ~ %s · 32 桶", formatTemp(span.Min), formatTemp(span.Max))).
						FontSize(11).TextColor(t.TextMuted).SingleLine()
				}
			})
			ui.Text(c, "按当前色阶范围统计 768 个像素").FontSize(11).TextColor(t.TextMuted).SingleLine()
		})
		box := ui.Box(c).Grow(1).MinHeight(0).Background(t.Background).
			Border(1, t.Border).Radius(8)
		if p.frame == nil {
			box.Children(func() {
				ui.Column(c).Fill().Center().Children(func() {
					ui.Text(c, "等待热成像帧后显示温度分布").FontSize(11).TextColor(t.TextMuted)
				})
			})
			return
		}
		box.Draw(func(pr *ui.Painter, r ui.Rect) {
			p.drawHistogram(pr, r)
		})
	})
}

func (p *Page) seriesCard(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Height(190).Shrink(0).Padding(4, 12).Gap(6).Radius(12).
		Background(t.Surface).Border(1, t.Border).Children(func() {
		ui.Column(c).Shrink(0).Gap(2).Children(func() {
			ui.Text(c, "温度曲线").FontSize(13).Bold()
			ui.Text(c, "最近 60 秒 · 最高 / 最低 / 中心").FontSize(11).TextColor(t.TextMuted).SingleLine()
		})
		ui.Row(c).Shrink(0).Gap(12).AlignItems(ui.Center).Children(func() {
			legend(c, ui.Hex("#f97316"), "最高")
			legend(c, ui.Hex("#60a5fa"), "最低")
			legend(c, ui.Hex("#22c55e"), "中心")
			ui.Spacer(c)
			ui.Text(c, fmt.Sprintf("%d 个采样", p.series.Len())).FontSize(11).TextColor(t.TextMuted)
		})
		box := ui.Box(c).Grow(1).MinHeight(0).Background(t.Background).
			Border(1, t.Border).Radius(8)
		if p.series.Len() == 0 {
			box.Children(func() {
				ui.Column(c).Fill().Center().Children(func() {
					ui.Text(c, "等待热成像帧后显示温度曲线").FontSize(11).TextColor(t.TextMuted)
				})
			})
			return
		}
		box.Draw(func(pr *ui.Painter, r ui.Rect) {
			p.drawSeries(pr, r)
		})
	})
}

func legend(c *ui.Context, color ui.Color, label string) {
	ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(8, 8).Radius(4).Background(color)
		ui.Text(c, label).FontSize(11).TextColor(c.Theme().TextMuted)
	})
}

func (p *Page) viewportInput(ev ui.InputEvent) bool {
	if p.frame == nil {
		return false
	}
	switch ev.Kind {
	case ui.InputPointerDown:
		if ev.Button != 0 {
			return false
		}
		pt := clampPointToGrid(ev.X, ev.Y, p.viewW, p.viewH)
		p.hover, p.hoverOK = pt, true
		p.point, p.pointActive = pt, true
		switch p.mode {
		case 1:
			p.rectActive = true
			p.rectStart, p.rectEnd = pt, pt
			p.dragging = true
			p.updateSelection()
		case 2:
			p.lineActive = true
			p.lineStart, p.lineEnd = pt, pt
			p.dragging = true
			p.updateSelection()
		}
		return true
	case ui.InputPointerMove:
		if !p.dragging {
			return false
		}
		pt := clampPointToGrid(ev.X, ev.Y, p.viewW, p.viewH)
		p.hover, p.hoverOK = pt, true
		switch p.mode {
		case 1:
			p.rectEnd = pt
		case 2:
			p.lineEnd = pt
		}
		p.updateSelection()
		return true
	case ui.InputPointerUp:
		if !p.dragging {
			return false
		}
		pt := clampPointToGrid(ev.X, ev.Y, p.viewW, p.viewH)
		switch p.mode {
		case 1:
			p.rectEnd = pt
		case 2:
			p.lineEnd = pt
		}
		p.dragging = false
		p.updateSelection()
		return true
	}
	return false
}

func (p *Page) updateSelection() {
	if p.frame == nil {
		return
	}
	switch p.mode {
	case 1:
		p.rectStats = thermal.RegionStats(p.frame, regionFromPoints(p.rectStart, p.rectEnd))
	case 2:
		p.profile = thermal.LineProfile(p.frame, p.lineStart.X, p.lineStart.Y, p.lineEnd.X, p.lineEnd.Y)
	}
}

func (p *Page) k(key string) string {
	p.keys = append(p.keys, key)
	return key
}

func (p *Page) redraw() {
	w := p.app.Window()
	if w == nil || w.IsDestroyed() {
		return
	}
	w.Update(func() {})
}

func exportDisabled(hasFrame, online, busy bool) bool {
	return !hasFrame || !online || busy
}

func formatTemp(v float32) string {
	if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
		return "—"
	}
	return fmt.Sprintf("%.2f °C", v)
}

func spanModeText(mode int) string {
	if mode == 1 {
		return "手动"
	}
	return "自动"
}

func orientationText(flipped bool) string {
	if flipped {
		return "左上原点（已校正）"
	}
	return "左上原点（上位机翻转）"
}

func profileStats(profile []float32) (thermal.Stats, bool) {
	stats := thermal.Stats{
		Min: float32(math.NaN()), Max: float32(math.NaN()),
		Mean: float32(math.NaN()), Center: float32(math.NaN()),
		Total: len(profile),
	}
	min, max := float32(math.Inf(1)), float32(math.Inf(-1))
	sum := float32(0)
	for _, v := range profile {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			continue
		}
		if v < min {
			min = v
		}
		if v > max {
			max = v
		}
		sum += v
		stats.Valid++
	}
	if stats.Valid == 0 {
		return stats, false
	}
	stats.Min, stats.Max = min, max
	stats.Mean = sum / float32(stats.Valid)
	stats.Center = profile[len(profile)/2]
	return stats, true
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

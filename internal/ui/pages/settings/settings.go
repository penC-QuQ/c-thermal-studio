package settings

import (
	"math"

	"github.com/egoist/mygo/ui"

	"c-thermal-studio/internal/app"
	"c-thermal-studio/internal/prefs"
	"c-thermal-studio/internal/protocol"
	"c-thermal-studio/internal/ui/common"
)

// 顺序与 protocol.GradientStyle 常量一致。
var styleLabels = []string{"铁红", "彩虹", "白热", "黑热"}

// 顺序与 protocol.FPSLevel 常量一致。
var fpsLabels = []string{"0.5 Hz", "1 Hz", "2 Hz", "4 Hz", "8 Hz", "16 Hz", "32 Hz", "64 Hz"}

// 顺序与 protocol.ScaleAlgorithm 常量一致。
var scaleLabels = []string{"最近邻", "双线性"}

var settingsSections = []string{"设备与外观", "画面叠加", "成像", "传感器", "时间与维护"}

var settingsNavKeys = []string{
	"settings-nav-device",
	"settings-nav-overlay",
	"settings-nav-imaging",
	"settings-nav-sensor",
	"settings-nav-maintenance",
}

type Page struct {
	app   *app.App
	prefs *prefs.Store

	section int

	lastSeq uint64

	showMax       bool
	showMin       bool
	showCenter    bool
	showHistogram bool

	style          string
	fps            string
	scale          int
	scaleSupported bool
	language       int
	emissivity     float64
	backlight      float64

	themeIndex   int
	closeToTray  bool
	notifyDevice bool

	confirmReset bool
}

func New(a *app.App, store *prefs.Store) *Page {
	return &Page{
		app:          a,
		prefs:        store,
		style:        styleLabels[0],
		fps:          fpsLabels[4],
		scale:        1,
		emissivity:   0.95,
		backlight:    500,
		notifyDevice: prefs.Default().NotifyDevice,
	}
}

func (p *Page) View(c *ui.Context) {
	snap := p.app.Dev.SettingsSnapshot()
	if snap.Loaded && snap.Seq != p.lastSeq {
		p.load(snap.Settings)
		p.lastSeq = snap.Seq
	}

	online := p.app.Dev.Online()
	editing := online && snap.Loaded

	ui.Column(c).Fill().MinHeight(0).Padding(20).Gap(12).Children(func() {
		p.actionBar(c, snap, online, editing)
		ui.Row(c).Grow(1).MinHeight(0).Gap(16).AlignItems(ui.Stretch).Children(func() {
			p.navColumn(c)
			ui.Column(c).Grow(1).MinHeight(0).Children(func() {
				common.PanelScroll(c, func() {
					ui.Column(c).FillWidth().Gap(12).Children(func() {
						switch p.section {
						case 1:
							p.overlayCard(c, editing)
						case 2:
							p.imagingCard(c, editing)
						case 3:
							p.sensorCard(c, editing)
						case 4:
							p.clockCard(c, snap, online)
							p.dangerCard(c, online)
						default:
							p.deviceCard(c, snap, online)
							p.appearanceCard(c)
						}
					})
				})
			})
		})
	})

	if ui.AlertDialog(c, &p.confirmReset, "恢复出厂设置？",
		"叠加层、成像、传感器与语言参数都会恢复为固件默认值，此操作无法撤销。",
		"取消", "恢复出厂设置") == 1 {
		p.app.RestoreDefaults()
	}
}

func (p *Page) actionBar(c *ui.Context, snap app.SettingsSnapshot, online, editing bool) {
	t := c.Theme()
	st := p.app.Dev.Status()
	common.ActionBar(c, func() {
		common.StatusPill(c, st.State.String(), statusColor(c, st.State))
		ui.Text(c, "固件版本 "+dash(st.Version)).FontSize(12).TextColor(t.TextMuted).SingleLine()
		ui.Text(c, "分辨率 "+resolution(st)).FontSize(12).TextColor(t.TextMuted).SingleLine()
		ui.Text(c, "参数读取 "+snapshotAge(snap)).FontSize(12).TextColor(t.TextMuted).SingleLine()
		ui.Spacer(c)
		if ui.Button(c, "重新读取").Key("settings-reload").Disabled(!online).Clicked() {
			p.app.Dev.RefreshSettings()
			p.app.Notify(app.NoticeInfo, "正在重新读取设备参数…")
		}
		if ui.PrimaryButton(c, "应用").Key("settings-apply").Disabled(!editing).Clicked() {
			p.apply()
		}
	})
}

func (p *Page) navColumn(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Width(150).Shrink(0).Gap(6).Children(func() {
		for i, label := range settingsSections {
			btn := ui.Button(c, label).Key(settingsNavKeys[i]).FillWidth().Height(34).
				Justify(ui.Start).Padding(6, 10)
			if p.section == i {
				btn = btn.Background(t.SurfaceHover)
			} else {
				btn = btn.TextColor(t.TextMuted)
			}
			if btn.Clicked() {
				p.section = i
			}
		}
	})
}

func (p *Page) load(s protocol.Settings) {
	p.showMax = s.ShowMax
	p.showMin = s.ShowMin
	p.showCenter = s.ShowCenter
	p.showHistogram = s.ShowHistogram
	p.style = styleLabel(s.Style)
	p.fps = fpsLabel(s.FPS)
	p.scaleSupported = s.HasScaleAlgorithm
	if s.HasScaleAlgorithm {
		p.scale = int(s.ScaleAlgorithm)
		if p.scale < 0 || p.scale >= len(scaleLabels) {
			p.scale = 1
		}
	}
	p.language = languageSegment(s.Language)

	emissivity := float64(s.Emissivity)
	if math.IsNaN(emissivity) || emissivity < 0.1 || emissivity > 1 {
		emissivity = 0.95
	}
	p.emissivity = emissivity

	backlight := float64(s.Backlight)
	if backlight > 1000 {
		backlight = 1000
	}
	p.backlight = backlight
}

func (p *Page) apply() {
	snap := p.app.Dev.SettingsSnapshot()
	if !snap.Loaded {
		p.app.Notify(app.NoticeWarning, "设备参数尚未读取，请先重新读取")
		return
	}
	patch, changed := p.buildPatch(snap.Settings)
	if !changed {
		p.app.Notify(app.NoticeInfo, "参数没有变化")
		return
	}
	p.app.UpdateSettings(patch, "设备参数已更新")
}

func (p *Page) buildPatch(s protocol.Settings) (protocol.SettingsPatch, bool) {
	var patch protocol.SettingsPatch
	changed := false

	if p.showMax != s.ShowMax {
		v := p.showMax
		patch.ShowMax = &v
		changed = true
	}
	if p.showMin != s.ShowMin {
		v := p.showMin
		patch.ShowMin = &v
		changed = true
	}
	if p.showCenter != s.ShowCenter {
		v := p.showCenter
		patch.ShowCenter = &v
		changed = true
	}
	if p.showHistogram != s.ShowHistogram {
		v := p.showHistogram
		patch.ShowHistogram = &v
		changed = true
	}

	if p.style != styleLabel(s.Style) {
		v := styleValue(p.style)
		patch.Style = &v
		changed = true
	}
	if p.fps != fpsLabel(s.FPS) {
		v := fpsValue(p.fps)
		patch.FPS = &v
		changed = true
	}
	if s.HasScaleAlgorithm && p.scale != int(s.ScaleAlgorithm) {
		v := protocol.ScaleAlgorithm(p.scale)
		patch.ScaleAlgorithm = &v
		changed = true
	}
	if p.language != languageSegment(s.Language) {
		v := languageValue(p.language)
		patch.Language = &v
		changed = true
	}

	if math.Abs(p.emissivity-float64(s.Emissivity)) > 0.0005 {
		v := float32(math.Min(math.Max(p.emissivity, 0.1), 1))
		patch.Emissivity = &v
		changed = true
	}
	if uint16(math.Round(p.backlight)) != s.Backlight {
		v := uint16(math.Round(math.Min(math.Max(p.backlight, 0), 1000)))
		patch.Backlight = &v
		changed = true
	}

	return patch, changed
}

func styleLabel(style protocol.GradientStyle) string {
	if int(style) < len(styleLabels) {
		return styleLabels[style]
	}
	return styleLabels[0]
}

func styleValue(label string) protocol.GradientStyle {
	for i, l := range styleLabels {
		if l == label {
			return protocol.GradientStyle(i)
		}
	}
	return protocol.StyleIron
}

func fpsLabel(level protocol.FPSLevel) string {
	if int(level) < len(fpsLabels) {
		return fpsLabels[level]
	}
	return fpsLabels[4]
}

func fpsValue(label string) protocol.FPSLevel {
	for i, l := range fpsLabels {
		if l == label {
			return protocol.FPSLevel(i)
		}
	}
	return protocol.FPS8
}

func languageSegment(language protocol.Language) int {
	if language == protocol.LanguageEN {
		return 1
	}
	return 0
}

func languageValue(segment int) protocol.Language {
	if segment == 1 {
		return protocol.LanguageEN
	}
	return protocol.LanguageZH
}

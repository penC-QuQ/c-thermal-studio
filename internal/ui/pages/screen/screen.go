package screen

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"c-thermal-studio/internal/app"
	"c-thermal-studio/internal/protocol"
	"c-thermal-studio/internal/ui/common"
)

var intervalOptions = []string{"0.5 秒", "1 秒", "2 秒", "5 秒"}

var intervalValues = []time.Duration{
	500 * time.Millisecond,
	1 * time.Second,
	2 * time.Second,
	5 * time.Second,
}

type Page struct {
	app      *app.App
	live     bool
	interval string
}

func New(a *app.App) *Page {
	return &Page{app: a, live: true, interval: intervalOptions[1]}
}

func (p *Page) View(c *ui.Context) {
	p.applySettings()
	p.shortcuts(c)

	root := ui.Row(c).Fill().AlignItems(ui.Stretch).Padding(20).Gap(18)
	root.OnUnmount(func() { p.app.Scr.SetWanted(false) })
	root.Children(func() {
		ui.Column(c).Grow(1).MinHeight(0).Gap(12).Children(func() {
			p.viewport(c)
			p.toolbar(c)
		})
		ui.Column(c).Width(320).FillHeight().MinHeight(0).Gap(14).Children(func() {
			common.PanelScroll(c, func() {
				ui.Column(c).Gap(14).FillWidth().Padding(0, 0, 8, 0).Children(func() {
					p.remote(c)
					p.info(c)
					p.captureSettings(c)
				})
			})
		})
	})

	if p.app.Scr.Info().Wanted {
		c.After(time.Second)
	}
}

func (p *Page) applySettings() {
	idx := 0
	for i, opt := range intervalOptions {
		if opt == p.interval {
			idx = i
			break
		}
	}
	p.app.Scr.SetInterval(intervalValues[idx])
	p.app.Scr.SetWanted(p.live)
}

func (p *Page) shortcuts(c *ui.Context) {
	if c.Shortcut(0, ui.KeyLeft) {
		p.app.PressKey(protocol.KeyLeft)
	}
	if c.Shortcut(0, ui.KeyRight) {
		p.app.PressKey(protocol.KeyRight)
	}
	if c.Shortcut(0, ui.KeyEnter) {
		p.app.PressKey(protocol.KeyEnter)
	}
	if c.Shortcut(0, ui.KeyP) && !c.ShortcutRepeated() {
		p.app.PressKey(protocol.KeyPower)
	}
}

func (p *Page) viewport(c *ui.Context) {
	t := c.Theme()
	ui.Box(c).Grow(1).MinHeight(0).FillWidth().Radius(12).Background(t.Surface).
		Border(1, t.Border).Center().Clip().Children(func() {
		if bmp := p.app.Bitmap(); bmp != nil {
			ui.Image(c, bmp).Fill().Fit(ui.Contain)
		} else {
			ui.Column(c).Gap(10).Center().Children(func() {
				ui.Icon(c, common.IconScreen).FontSize(40).TextColor(t.TextMuted)
				ui.Text(c, emptyText(p.app.Dev.Status().State)).FontSize(13).TextColor(t.TextMuted)
			})
		}
	})
}

func (p *Page) toolbar(c *ui.Context) {
	t := c.Theme()
	info := p.app.Scr.Info()
	ui.Column(c).Shrink(0).Gap(8).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Switch(c.Key("screen-live"), &p.live).Label("实时镜像")
			ui.Text(c, "实时镜像").FontSize(12).TextColor(t.TextMuted)
			if !info.At.IsZero() {
				ui.Text(c, fmt.Sprintf("第 %d 帧 · %d ms", info.Seq, info.Duration.Milliseconds())).
					FontSize(11).TextColor(t.TextMuted)
			}
			if info.Error != "" {
				ui.Icon(c, common.IconAlert).FontSize(13).TextColor(t.Danger).Tooltip(info.Error)
			}
		})
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			if common.IconButton(c, common.IconRefresh, "立即抓取一帧").Key("screen-grab").Clicked() {
				p.app.Scr.GrabOnce()
			}
			if common.ToolButton(c, common.IconSave, "保存").Key("screen-save").Clicked() {
				p.app.SaveScreenshot(p.app.DefaultScreenshotPath())
			}
			if common.ToolButton(c, common.IconCopy, "复制").Key("screen-copy").Clicked() {
				p.app.CopyScreenshot()
			}
			if common.ToolButton(c, common.IconFolder, "另存为").Key("screen-save-as").Clicked() {
				p.app.SaveScreenshotWithDialog()
			}
		})
	})
}

func (p *Page) remote(c *ui.Context) {
	t := c.Theme()
	online := p.app.Dev.Online()
	common.Card(c).Children(func() {
		common.SectionTitle(c, "虚拟遥控器", "与机身按键等效，可直接操作设备菜单")
		ui.Row(c).Gap(8).Children(func() {
			keyButton(c, "remote-left", common.IconLeft, "左", false, online, func() {
				p.app.PressKey(protocol.KeyLeft)
			})
			keyButton(c, "remote-enter", common.IconEnter, "确认", true, online, func() {
				p.app.PressKey(protocol.KeyEnter)
			})
			keyButton(c, "remote-right", common.IconRight, "右", false, online, func() {
				p.app.PressKey(protocol.KeyRight)
			})
		})
		keyButton(c, "remote-power", common.IconPower, "电源 / 拍照", false, online, func() {
			p.app.PressKey(protocol.KeyPower)
		})
		ui.Column(c).Gap(4).Children(func() {
			ui.Row(c).Gap(10).Wrap().Children(func() {
				common.KeyHint(c, "←", "左移")
				common.KeyHint(c, "→", "右移")
				common.KeyHint(c, "Enter", "确认")
				common.KeyHint(c, "P", "拍照")
			})
		})
		if !online {
			ui.Text(c, "设备未连接，遥控不可用").FontSize(11).TextColor(t.TextMuted)
		}
	})
}

func keyButton(c *ui.Context, key string, svg *ui.SVG, label string, primary bool, enabled bool, fn func()) {
	var e ui.Element
	if primary {
		e = ui.PrimaryButton(c, "")
	} else {
		e = ui.Button(c, "")
	}
	e.Key(key).Grow(1).Padding(8, 10).Children(func() {
		ui.Icon(c, svg).FontSize(15)
		ui.Text(c, label).SingleLine()
	})
	if !enabled {
		e.Disabled(true)
		return
	}
	if e.Clicked() {
		fn()
	}
}

func (p *Page) info(c *ui.Context) {
	st := p.app.Dev.Status()
	info := p.app.Scr.Info()
	common.Card(c).Children(func() {
		common.SectionTitle(c, "屏幕通道", "WinUSB EP 0x05 / 0x85 / 0x86")
		common.KV(c, "设备状态", st.State.String())
		common.KV(c, "帧序号", fmt.Sprintf("%d", info.Seq))
		common.KV(c, "最近刷新", common.FormatClock(info.At))
		common.KV(c, "抓取耗时", fmt.Sprintf("%d ms", info.Duration.Milliseconds()))
		if info.Error != "" {
			ui.Text(c, info.Error).FontSize(11).TextColor(c.Theme().Danger).MaxLines(3)
		}
	})
}

func (p *Page) captureSettings(c *ui.Context) {
	common.Card(c).Children(func() {
		common.SectionTitle(c, "抓屏设置", "更高刷新率会占用更多 USB 带宽")
		ui.Select(c.Key("screen-interval"), &p.interval, intervalOptions)
		if ui.Button(c, "恢复默认").Clicked() {
			p.interval = intervalOptions[1]
			p.live = true
		}
	})
}

func emptyText(st app.ConnState) string {
	switch st {
	case app.StateOnline:
		return "正在等待第一帧设备画面…"
	case app.StateBootloader:
		return "设备处于 Bootloader，屏幕通道不可用"
	case app.StateConnecting:
		return "正在连接设备…"
	default:
		return "设备未连接，请检查 USB 连接"
	}
}

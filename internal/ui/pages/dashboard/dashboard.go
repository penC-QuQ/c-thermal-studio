package dashboard

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"c-thermal-studio/internal/app"
	"c-thermal-studio/internal/ui/common"
)

type Page struct {
	app      *app.App
	lastKick time.Time
}

func New(a *app.App) *Page {
	return &Page{app: a}
}

func (p *Page) View(c *ui.Context) {
	p.refreshPreview()
	_, h := c.Size()
	compact := h < 780
	common.PageBody(c, func() {
		p.hero(c, compact)
		p.quickActions(c, compact)
		ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			p.deviceCard(c)
			p.entriesCard(c)
		})
	})
}

func (p *Page) refreshPreview() {
	if !p.app.Dev.Online() {
		return
	}
	info := p.app.Scr.Info()
	if !info.At.IsZero() && time.Since(info.At) < 2*time.Second {
		return
	}
	if time.Since(p.lastKick) < 2*time.Second {
		return
	}
	p.lastKick = time.Now()
	p.app.Scr.GrabOnce()
}

func (p *Page) hero(c *ui.Context, compact bool) {
	t := c.Theme()
	st := p.app.Dev.Status()

	pad := float32(20)
	if compact {
		pad = 14
	}
	ui.Column(c).Padding(pad).Radius(12).Background(t.Surface).Border(1, t.Border).
		Children(func() {
			ui.Row(c).Gap(20).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Gap(10).Grow(1).Children(func() {
					ui.Row(c).Gap(9).AlignItems(ui.Center).Children(func() {
						common.Dot(c, statusColor(c, st.State))
						ui.Text(c, headline(st.State)).FontSize(24).Bold()
					})
					ui.Text(c, subline(st)).FontSize(13).TextColor(t.TextMuted)

					ui.Row(c).Gap(22).Children(func() {
						stat(c, "固件版本", dash(st.Version))
						stat(c, "屏幕", screenSize(st))
						stat(c, "连接方式", mode(st.State))
						stat(c, "在线时长", onlineFor(st))
					})

					if st.Error != "" && st.State == app.StateDisconnected {
						ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
							ui.Text(c, st.Error).FontSize(11).TextColor(t.Danger).MaxLines(2).Grow(1)
							if ui.Button(c, "重新扫描").Clicked() {
								p.app.Dev.Reconnect()
								p.app.Notify(app.NoticeInfo, "正在重新扫描设备…")
							}
						})
					}
				})
				p.preview(c, compact)
			})
		})
}

func (p *Page) preview(c *ui.Context, compact bool) {
	t := c.Theme()
	w, h := float32(300), float32(225)
	if compact {
		w, h = 240, 180
	}
	ui.Column(c).Width(w).Gap(8).Children(func() {
		box := ui.Box(c).Size(w, h).Radius(10).Background(t.Surface).
			Border(1, t.Border).Center().Clip()
		box.Children(func() {
			if bmp := p.app.Bitmap(); bmp != nil {
				ui.Image(c, bmp).Size(w, h).Fit(ui.Contain)
			} else {
				ui.Column(c).Gap(6).Center().Children(func() {
					ui.Icon(c, common.IconScreen).FontSize(28).TextColor(t.TextMuted)
					ui.Text(c, "等待设备画面").FontSize(12).TextColor(t.TextMuted)
				})
			}
		})
		ui.Row(c).Gap(8).Children(func() {
			if ui.Button(c, "打开屏幕镜像").Grow(1).Clicked() {
				p.app.SetPage(app.PageScreen)
			}
			if ui.Button(c, "抓屏保存").Clicked() {
				p.app.SaveScreenshot(p.app.DefaultScreenshotPath())
			}
		})
	})
}

func (p *Page) quickActions(c *ui.Context, compact bool) {
	online := p.app.Dev.Online()
	ui.Row(c).Gap(12).Children(func() {
		action(c, common.IconSave, "抓屏保存", "保存设备当前画面为 PNG", online, compact, func() {
			p.app.SaveScreenshot(p.app.DefaultScreenshotPath())
		})
		action(c, common.IconCopy, "复制画面", "把当前屏幕镜像复制到剪贴板", online, compact, func() {
			p.app.CopyScreenshot()
		})
		action(c, common.IconClock, "同步时间", "把电脑时间写入设备 RTC", online, compact, func() {
			p.app.SyncTime()
		})
		action(c, common.IconRefresh, "刷新状态", "重新扫描并连接设备", true, compact, func() {
			p.app.Dev.Reconnect()
			p.app.Notify(app.NoticeInfo, "正在重新扫描设备…")
		})
	})
}

func action(c *ui.Context, svg *ui.SVG, title, desc string, enabled, compact bool, fn func()) {
	t := c.Theme()
	pad := float32(14)
	gap := float32(8)
	lines := 2
	if compact {
		pad = 10
		gap = 6
		lines = 1
	}
	bg := t.Surface
	box := ui.Column(c).Padding(pad).Gap(gap).Radius(10).Grow(1).Basis(0).
		Background(bg).Border(1, t.Border).Children(func() {
		ui.Icon(c, svg).FontSize(18).TextColor(t.Accent)
		ui.Text(c, title).FontSize(13).Bold()
		ui.Text(c, desc).FontSize(11).TextColor(t.TextMuted).MaxLines(lines)
	})
	if !enabled {
		box.Opacity(0.45)
		return
	}
	box.Cursor(ui.CursorPointer)
	if box.Hovered() {
		box.Background(t.SurfaceHover)
	}
	if box.Clicked() {
		fn()
	}
}

func (p *Page) deviceCard(c *ui.Context) {
	st := p.app.Dev.Status()
	screen := p.app.Scr.Info()
	common.Card(c).Grow(1).Basis(0).MinHeight(0).Children(func() {
		common.SectionTitle(c, "设备信息", "来自 PING 与屏幕抓取通道")
		common.PanelScroll(c, func() {
			ui.Column(c).Gap(10).Children(func() {
				common.KV(c, "连接状态", st.State.String())
				common.KV(c, "固件版本", dash(st.Version))
				common.KV(c, "屏幕分辨率", screenSize(st))
				common.KV(c, "最后心跳", common.Ago(st.LastSeen))
				common.KV(c, "屏幕抓取", screenInfo(screen))
				common.KV(c, "Bootloader 盘", dash(st.Volume))
			})
		})
	})
}

func (p *Page) entriesCard(c *ui.Context) {
	t := c.Theme()
	common.Card(c).Grow(1).Basis(0).MinHeight(0).Children(func() {
		common.SectionTitle(c, "快捷入口", "把常用工具放到一屏")
		entries := []struct {
			icon  *ui.SVG
			title string
			desc  string
			page  string
		}{
			{common.IconScreen, "设备屏幕镜像", "实时查看 320×240 屏幕并模拟按键", app.PageScreen},
			{common.IconAnalysis, "热成像分析", "实时温度矩阵、区域统计与温度曲线", app.PageAnalysis},
			{common.IconGallery, "SD 卡相册", "浏览、放大导出 32×24 热图", app.PageGallery},
			{common.IconLogs, "串口日志", "自动识别 CDC 串口并实时监听", app.PageLogs},
			{common.IconFirmware, "固件升级", "UF2 一键升级与异常恢复", app.PageFirmware},
		}
		common.PanelScroll(c, func() {
			ui.Column(c).Gap(2).Children(func() {
				for _, e := range entries {
					row := ui.Row(c).Gap(10).Padding(8, 10).Radius(8).AlignItems(ui.Center).
						Cursor(ui.CursorPointer).Children(func() {
						ui.Icon(c, e.icon).FontSize(16).TextColor(t.TextMuted)
						ui.Column(c).Gap(1).Grow(1).Children(func() {
							ui.Text(c, e.title).FontSize(13)
							ui.Text(c, e.desc).FontSize(11).TextColor(t.TextMuted)
						})
						ui.Icon(c, common.IconChevron).FontSize(13).TextColor(t.TextMuted)
					})
					if row.Hovered() {
						row.Background(t.SurfaceHover)
					}
					if row.Clicked() {
						p.app.SetPage(e.page)
					}
				}
			})
		})
	})
}

func stat(c *ui.Context, label, value string) {
	t := c.Theme()
	ui.Column(c).Gap(2).Children(func() {
		ui.Text(c, label).FontSize(10).TextColor(t.TextMuted)
		ui.Text(c, value).FontSize(13).Bold()
	})
}

func headline(st app.ConnState) string {
	switch st {
	case app.StateOnline:
		return "设备已连接"
	case app.StateBootloader:
		return "Bootloader 模式"
	case app.StateConnecting:
		return "正在连接设备"
	default:
		return "设备未连接"
	}
}

func subline(st app.Status) string {
	switch st.State {
	case app.StateOnline:
		return "C-thermal App 在线，可抓屏、遥控与修改参数"
	case app.StateBootloader:
		return "已挂载 C-THERMAL 升级盘，可直接刷入 UF2 固件"
	case app.StateConnecting:
		return "正在枚举 WinUSB 接口与 C-THERMAL 卷…"
	default:
		if st.Error != "" {
			return "上一次连接失败，请检查 USB 线缆或重新插拔设备"
		}
		return "用 USB 连接 C-thermal，应用会自动发现设备"
	}
}

func statusColor(c *ui.Context, st app.ConnState) ui.Color {
	t := c.Theme()
	switch st {
	case app.StateOnline:
		return t.Success
	case app.StateBootloader:
		return t.Warning
	case app.StateConnecting:
		return t.Accent
	default:
		return t.TextMuted
	}
}

func screenSize(st app.Status) string {
	if st.Width > 0 && st.Height > 0 {
		return fmt.Sprintf("%d × %d", st.Width, st.Height)
	}
	return "—"
}

func mode(st app.ConnState) string {
	switch st {
	case app.StateOnline:
		return "WinUSB"
	case app.StateBootloader:
		return "MSC"
	default:
		return "—"
	}
}

func onlineFor(st app.Status) string {
	if st.State != app.StateOnline || st.Since.IsZero() {
		return "—"
	}
	d := time.Since(st.Since)
	if d < time.Minute {
		return fmt.Sprintf("%d 秒", int(d.Seconds()))
	}
	return fmt.Sprintf("%d 分 %d 秒", int(d.Minutes()), int(d.Seconds())%60)
}

func screenInfo(info app.ScreenInfo) string {
	if info.Error != "" {
		return "异常: " + info.Error
	}
	if info.At.IsZero() {
		return "尚未抓取"
	}
	return fmt.Sprintf("第 %d 帧 · %d ms · %s", info.Seq, info.Duration.Milliseconds(), common.Ago(info.At))
}

func dash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

package settings

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"c-thermal-studio/internal/app"
	"c-thermal-studio/internal/prefs"
	"c-thermal-studio/internal/ui/common"
)

func (p *Page) deviceCard(c *ui.Context, snap app.SettingsSnapshot, online bool) {
	t := c.Theme()
	st := p.app.Dev.Status()

	common.Card(c).Children(func() {
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Children(func() {
				common.SectionTitle(c, "设备信息", "连接状态、固件与参数读取结果")
			})
			common.StatusPill(c, st.State.String(), statusColor(c, st.State))
		})

		ui.Row(c).Gap(24).AlignItems(ui.Start).Children(func() {
			ui.Column(c).Gap(8).Grow(1).Basis(0).Children(func() {
				common.KV(c, "固件版本", dash(st.Version))
				common.KV(c, "分辨率", resolution(st))
				common.KV(c, "上次心跳", common.Ago(st.LastSeen))
			})
			ui.Column(c).Gap(8).Grow(1).Basis(0).Children(func() {
				common.KV(c, "在线时长", onlineFor(st))
				common.KV(c, "Bootloader 卷", dash(st.Volume))
				common.KV(c, "参数读取", snapshotAge(snap))
			})
		})

		if snap.Err != "" {
			ui.Text(c, "参数读取失败: "+snap.Err).FontSize(12).TextColor(t.Danger)
		}

		if !online {
			text := "设备未连接，参数写入与时间同步已禁用。"
			if st.State == app.StateBootloader {
				text = "设备处于 Bootloader 模式，退出后即可读写参数。"
			}
			common.Hint(c, text)
		} else if !snap.Loaded {
			common.Hint(c, "正在读取设备参数，读取完成前暂不能修改。")
		}
	})
}

func (p *Page) appearanceCard(c *ui.Context) {
	p.syncAppearance()
	common.Card(c).Children(func() {
		common.SectionTitle(c, "应用外观", "主题、关闭行为与设备状态通知，修改后立即保存并生效")

		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(2).Grow(1).Children(func() {
				ui.Text(c, "主题").FontSize(13)
				common.Muted(c, "跟随系统外观，或固定为浅色 / 深色")
			})
			idx := p.themeIndex
			ui.Segmented(c, &idx, "跟随系统", "浅色", "深色").Label("主题")
			if idx != p.themeIndex {
				p.themeIndex = idx
				p.savePrefs(func(store *prefs.Store) error {
					return store.SetTheme(themeAt(idx))
				})
			}
		})

		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(2).Grow(1).Children(func() {
				ui.Text(c, "关闭到托盘").FontSize(13)
				common.Muted(c, "点击关闭按钮时隐藏主窗口，继续在后台监控设备")
			})
			if ui.Switch(c, &p.closeToTray).Label("关闭到托盘").Changed() {
				p.savePrefs(func(store *prefs.Store) error {
					return store.SetCloseToTray(p.closeToTray)
				})
			}
		})

		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(2).Grow(1).Children(func() {
				ui.Text(c, "设备通知").FontSize(13)
				common.Muted(c, "设备连接、断开或进入 Bootloader 时发送系统通知")
			})
			if ui.Switch(c, &p.notifyDevice).Label("设备通知").Changed() {
				p.savePrefs(func(store *prefs.Store) error {
					return store.SetNotifyDevice(p.notifyDevice)
				})
			}
		})
	})
}

func (p *Page) syncAppearance() {
	pr := prefs.Default()
	if p.prefs != nil {
		pr = p.prefs.Get()
	}
	p.themeIndex = themeIndex(pr.Theme)
	p.closeToTray = pr.CloseToTray
	p.notifyDevice = pr.NotifyDevice
}

func (p *Page) savePrefs(save func(*prefs.Store) error) {
	if p.prefs == nil {
		return
	}
	if err := save(p.prefs); err != nil {
		p.app.Notify(app.NoticeWarning, "保存应用偏好失败: "+err.Error())
	}
}

func themeIndex(theme prefs.Theme) int {
	switch theme.Normalized() {
	case prefs.ThemeLight:
		return 1
	case prefs.ThemeDark:
		return 2
	default:
		return 0
	}
}

func themeAt(index int) prefs.Theme {
	switch index {
	case 1:
		return prefs.ThemeLight
	case 2:
		return prefs.ThemeDark
	default:
		return prefs.ThemeSystem
	}
}

func (p *Page) overlayCard(c *ui.Context, editing bool) {
	common.Card(c).Children(func() {
		common.SectionTitle(c, "叠加层", "控制屏幕上的温度标记与直方图")
		switchRow(c, "最高温", "标记画面中的最高温位置", &p.showMax, editing)
		switchRow(c, "最低温", "标记画面中的最低温位置", &p.showMin, editing)
		switchRow(c, "中心点", "显示画面中心点的温度", &p.showCenter, editing)
		switchRow(c, "直方图", "显示画面温度分布直方图", &p.showHistogram, editing)

		ui.Divider(c)
		common.Muted(c, "应用会将叠加层、成像与传感器中的改动统一写入设备。")
	})
}

func (p *Page) imagingCard(c *ui.Context, editing bool) {
	common.Card(c).Children(func() {
		common.SectionTitle(c, "成像", "伪彩、刷新率、插值与设备界面语言")
		selectRow(c, "伪彩方案", "铁红、彩虹、白热与黑热", &p.style, styleLabels, editing)
		selectRow(c, "刷新率", "热成像数据的刷新频率", &p.fps, fpsLabels, editing)
		if p.scaleSupported {
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Gap(2).Grow(1).Children(func() {
					ui.Text(c, "插值方式").FontSize(13)
					common.Muted(c, "最近邻更快，双线性更平滑")
				})
				ui.Segmented(c, &p.scale, scaleLabels...).Label("插值方式").Disabled(!editing)
			})
		} else {
			common.Muted(c, "当前固件未提供插值方式设置（需固件 1.1.5 及以上）。")
		}
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(2).Grow(1).Children(func() {
				ui.Text(c, "语言").FontSize(13)
				common.Muted(c, "设备菜单与提示使用的语言")
			})
			ui.Segmented(c, &p.language, "中文", "English").Label("语言").Disabled(!editing)
		})
	})
}

func (p *Page) sensorCard(c *ui.Context, editing bool) {
	t := c.Theme()
	common.Card(c).Children(func() {
		common.SectionTitle(c, "传感器", "发射率与屏幕背光亮度")
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(2).Grow(1).Children(func() {
				ui.Text(c, "发射率").FontSize(13)
				common.Muted(c, "0.10 ~ 1.00，步进 0.01")
			})
			ui.NumberInput(c, &p.emissivity, 0.1, 1, 0.01).Label("发射率").Width(132).Disabled(!editing)
		})

		ui.Column(c).Gap(6).Children(func() {
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "背光亮度").FontSize(13).Grow(1)
				ui.Text(c, fmt.Sprintf("%.0f / 1000", p.backlight)).FontSize(12).TextColor(t.TextMuted)
			})
			ui.StepSlider(c, &p.backlight, 0, 1000, 10).Label("背光亮度").Disabled(!editing)
		})

		common.Muted(c, "发射率与背光亮度在点击应用后写入设备。")
	})
}

func (p *Page) clockCard(c *ui.Context, snap app.SettingsSnapshot, online bool) {
	t := c.Theme()
	common.Card(c).Children(func() {
		common.SectionTitle(c, "设备时间", "设备 RTC 当前日期与时间")
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, common.IconClock).FontSize(16).TextColor(t.TextMuted)
			ui.Text(c, rtcText(snap)).Font("monospace").FontSize(14).Grow(1)
		})
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			if ui.PrimaryButton(c, "同步电脑时间").Key("settings-sync-time").Disabled(!online).Clicked() {
				p.app.SyncTime()
			}
			common.Muted(c, "立即写入，不需要应用。").Grow(1)
		})
	})
}

func (p *Page) dangerCard(c *ui.Context, online bool) {
	t := c.Theme()
	common.Card(c).Children(func() {
		common.SectionTitle(c, "危险操作", "恢复出厂设置不可撤销")
		common.Hint(c, "设备上的叠加层、成像、传感器与语言参数都会恢复为固件默认值，请谨慎操作。")
		ui.Row(c).Children(func() {
			button := ui.Button(c, "恢复出厂设置").Key("settings-reset").TextColor(t.Danger).Disabled(!online)
			if button.Clicked() {
				p.confirmReset = true
			}
		})
	})
}

func switchRow(c *ui.Context, title, desc string, value *bool, enabled bool) {
	ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Gap(2).Grow(1).Children(func() {
			ui.Text(c, title).FontSize(13)
			common.Muted(c, desc)
		})
		ui.Switch(c, value).Label(title).Disabled(!enabled)
	})
}

func selectRow(c *ui.Context, title, desc string, value *string, options []string, enabled bool) {
	ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Gap(2).Grow(1).Children(func() {
			ui.Text(c, title).FontSize(13)
			common.Muted(c, desc)
		})
		ui.Select(c, value, options).Label(title).Width(160).Disabled(!enabled)
	})
}

func statusColor(c *ui.Context, state app.ConnState) ui.Color {
	t := c.Theme()
	switch state {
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

func dash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func resolution(st app.Status) string {
	if st.Width <= 0 || st.Height <= 0 {
		return "—"
	}
	return fmt.Sprintf("%d × %d", st.Width, st.Height)
}

func onlineFor(st app.Status) string {
	if st.State != app.StateOnline || st.Since.IsZero() {
		return "—"
	}
	d := time.Since(st.Since)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d 秒", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d 分 %d 秒", int(d.Minutes()), int(d.Seconds())%60)
	default:
		return fmt.Sprintf("%d 小时 %d 分", int(d.Hours()), int(d.Minutes())%60)
	}
}

func snapshotAge(snap app.SettingsSnapshot) string {
	if !snap.Loaded || snap.At.IsZero() {
		return "尚未读取"
	}
	return common.Ago(snap.At)
}

func rtcText(snap app.SettingsSnapshot) string {
	if !snap.Loaded {
		return "尚未读取"
	}
	s := snap.Settings
	if s.Year < 2000 || s.Month < 1 || s.Month > 12 || s.Day < 1 || s.Day > 31 {
		return "时间无效"
	}
	return fmt.Sprintf("%04d-%02d-%02d %02d:%02d:%02d",
		s.Year, s.Month, s.Day, s.Hour, s.Minute, s.Second)
}

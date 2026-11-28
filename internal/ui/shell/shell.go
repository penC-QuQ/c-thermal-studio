package shell

import (
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"c-thermal-studio/internal/app"
	"c-thermal-studio/internal/prefs"
	"c-thermal-studio/internal/ui/common"
	"c-thermal-studio/internal/ui/pages/analysis"
	"c-thermal-studio/internal/ui/pages/camera"
	"c-thermal-studio/internal/ui/pages/dashboard"
	"c-thermal-studio/internal/ui/pages/firmware"
	"c-thermal-studio/internal/ui/pages/gallery"
	"c-thermal-studio/internal/ui/pages/logs"
	"c-thermal-studio/internal/ui/pages/screen"
	"c-thermal-studio/internal/ui/pages/settings"
)

type Shell struct {
	app       *app.App
	prefs     *prefs.Store
	tray      *mygo.Tray
	dashboard *dashboard.Page
	screen    *screen.Page
	camera    *camera.Page
	analysis  *analysis.Page
	gallery   *gallery.Page
	logs      *logs.Page
	firmware  *firmware.Page
	settings  *settings.Page

	lastPage string

	quitting atomic.Bool

	deviceKnown     bool
	deviceState     app.ConnState
	lastNotifyState app.ConnState
	lastNotifyAt    time.Time
	notifyReadyAt   time.Time
}

func New(a *app.App, store *prefs.Store) *Shell {
	s := &Shell{
		app:       a,
		prefs:     store,
		dashboard: dashboard.New(a),
		screen:    screen.New(a),
		camera:    camera.New(a),
		analysis:  analysis.New(a),
		gallery:   gallery.New(a),
		logs:      logs.New(a),
		firmware:  firmware.New(a),
		settings:  settings.New(a, store),
	}
	if store != nil {
		store.OnChange(func(p prefs.Prefs) {
			s.applyThemePreference(p.Theme)
		})
	}
	return s
}

// Attach 绑定主窗口，注册关闭策略、托盘、系统唤醒与退出监听。
func (s *Shell) Attach(w *mygo.Window) {
	if w == nil {
		return
	}
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		s.quitting.Store(true)
	})
	mygo.App.OnQuitCanceled(func() {
		s.quitting.Store(false)
	})
	w.OnClose(func(e *mygo.CloseEvent) {
		if s.tray != nil && shouldHideOnClose(s.preferences().CloseToTray, s.quitting.Load()) {
			e.PreventDefault()
			w.Hide()
		}
	})
	w.SetWindowButtonsTheme(s.themeSource())
	s.setupTray()
	mygo.Power.OnResume(func() {
		s.app.Dev.Reconnect()
	})
	s.initDeviceState()
	s.notifyReadyAt = time.Now().Add(deviceNotifyStartupGrace)
}

func (s *Shell) View(c *ui.Context) {
	common.ApplyThemeFor(c, string(s.preferences().Theme))
	s.observeDevice()
	t := c.Theme()

	ui.Row(c).Fill().AlignItems(ui.Stretch).Children(func() {
		s.sidebar(c)

		ui.Column(c).Grow(1).MinHeight(0).Children(func() {
			s.header(c)
			ui.Box(c).Grow(1).MinHeight(0).Background(t.Background).Clip().Children(func() {
				s.syncPageLifecycle()
				page := s.app.Page()
				ui.Column(c).Key("page-" + page).Fill().MinHeight(0).
					Transition(ui.ElementTransition{
						Duration: 140 * time.Millisecond,
						Enter:    &ui.Motion{Y: 6},
					}).Children(func() {
					s.pageView(c, page)
				})
				s.noticeBar(c)
			})
		})
	})
}

func (s *Shell) pageView(c *ui.Context, page string) {
	switch page {
	case app.PageDashboard:
		s.dashboard.View(c)
	case app.PageScreen:
		s.screen.View(c)
	case app.PageCamera:
		s.camera.View(c)
	case app.PageAnalysis:
		s.analysis.View(c)
	case app.PageGallery:
		s.gallery.View(c)
	case app.PageLogs:
		s.logs.View(c)
	case app.PageFirmware:
		s.firmware.View(c)
	case app.PageSettings:
		s.settings.View(c)
	default:
		s.dashboard.View(c)
	}
}

func (s *Shell) syncPageLifecycle() {
	page := s.app.Page()
	if page == s.lastPage {
		return
	}
	if s.lastPage == app.PageAnalysis {
		s.analysis.Deactivate()
	}
	if page == app.PageAnalysis {
		s.analysis.Activate()
	}
	s.lastPage = page
}

func (s *Shell) sidebar(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Width(216).FillHeight().Gap(10).Padding(14, 12, 14, 12).Shrink(0).
		Background(t.Background).BorderWidth(0, 1, 0, 0).BorderColor(t.Border).
		Children(func() {
			ui.Row(c).Padding(4, 6, 8, 6).Gap(10).AlignItems(ui.Center).DragWindow().Children(func() {
				ui.Box(c).Size(30, 30).Radius(9).
					Gradient(ui.Hex("#f97316"), ui.Hex("#b91c1c"), 135).Center().Children(func() {
					ui.Icon(c, common.IconThermo).FontSize(18).TextColor(ui.Hex("#ffffff"))
				})
				ui.Column(c).Gap(0).Children(func() {
					ui.Text(c, "C-thermal").FontSize(14).Bold()
					ui.Text(c, "Studio").FontSize(11).TextColor(t.TextMuted)
				})
			})

			page := s.app.Page()
			side := ui.Sidebar(c, &page, func() {
				ui.SidebarSection(c, "监控", nil, func() {
					ui.SidebarItem(c, app.PageDashboard, common.IconDashboard, "概览")
					ui.SidebarItem(c, app.PageScreen, common.IconScreen, "设备屏幕")
					ui.SidebarItem(c, app.PageCamera, common.IconCamera, "热成像预览")
					ui.SidebarItem(c, app.PageAnalysis, common.IconAnalysis, "热成像分析")
				})
				ui.SidebarSection(c, "设备数据", nil, func() {
					ui.SidebarItem(c, app.PageGallery, common.IconGallery, "SD 卡相册")
					ui.SidebarItem(c, app.PageLogs, common.IconLogs, "串口日志")
				})
				ui.SidebarSection(c, "维护", nil, func() {
					ui.SidebarItem(c, app.PageFirmware, common.IconFirmware, "固件升级")
					ui.SidebarItem(c, app.PageSettings, common.IconSettings, "设备设置")
				})
			}).Grow(1)
			if side.Changed() {
				s.app.SetPage(page)
			}

			ui.Divider(c)
			ui.Row(c).Padding(4, 6).Gap(8).AlignItems(ui.Center).Children(func() {
				common.Dot(c, stateColor(c, s.app.Dev.Status().State))
				ui.Column(c).Gap(1).Grow(1).Children(func() {
					ui.Text(c, s.app.Dev.Status().State.String()).FontSize(11)
					ui.Text(c, "v"+app.DisplayVersion()).FontSize(10).TextColor(t.TextMuted)
				})
			})
		})
}

func (s *Shell) header(c *ui.Context) {
	t := c.Theme()
	def := app.PageDefByID(s.app.Page())
	ui.Row(c).Height(64).Shrink(0).Padding(0, 24).Gap(14).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(t.Border).DragWindow().Children(func() {
		ui.Column(c).Gap(1).Children(func() {
			ui.Text(c, def.Title).FontSize(18).Bold()
			ui.Text(c, def.Subtitle).FontSize(12).TextColor(t.TextMuted)
		})
		ui.Spacer(c)

		st := s.app.Dev.Status()
		pill := ui.Row(c).Gap(7).Padding(4, 11).Radius(999).AlignItems(ui.Center).
			Background(t.Surface).Border(1, t.Border).Cursor(ui.CursorPointer).Children(func() {
			common.Dot(c, stateColor(c, st.State))
			ui.Text(c, st.State.String()).FontSize(12)
			if st.State == app.StateOnline && st.Version != "" {
				ui.Text(c, "·").FontSize(11).TextColor(t.TextMuted)
				ui.Text(c, "固件 v"+st.Version).FontSize(11).TextColor(t.TextMuted)
			}
		})
		if pill.Clicked() {
			if st.State == app.StateOnline {
				s.app.Dev.RefreshSettings()
				s.app.Notify(app.NoticeInfo, "已请求刷新设备状态")
			} else {
				s.app.Dev.Reconnect()
				s.app.Notify(app.NoticeInfo, "正在重新扫描设备…")
			}
		}
		if st.Error != "" && st.State == app.StateDisconnected {
			ui.Text(c, "连接失败").FontSize(11).TextColor(t.TextMuted).Tooltip(st.Error)
		}

		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			menuBtn := ui.ButtonBase(c).Key("titlebar-menu").Size(30, 30).Radius(6).Center().
				Cursor(ui.CursorPointer).Label("菜单").Tooltip("应用菜单 (Alt/F10)")
			if menuBtn.Hovered() {
				menuBtn = menuBtn.Background(t.Surface)
			}
			menuBtn.Children(func() {
				ui.Icon(c, common.IconMenu).FontSize(16).TextColor(t.Text)
			})
			menuBtn.Menu(func(m *ui.Menu) {
				buildAppUIMenu(s, m)
			})

			w := s.app.Window()
			maximized := w != nil && w.IsMaximized()
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				minBtn := ui.ButtonBase(c).Key("win-min").Size(30, 30).Radius(6).Center().
					Cursor(ui.CursorPointer).Label("最小化").Tooltip("最小化")
				if minBtn.Hovered() {
					minBtn = minBtn.Background(t.Surface)
				}
				minBtn.Children(func() {
					ui.Icon(c, common.IconMinimize).FontSize(12).TextColor(t.Text)
				})
				if minBtn.Clicked() {
					if w := s.app.Window(); w != nil {
						w.Minimize()
					}
				}

				maxLabel := "最大化"
				maxIcon := common.IconMaximize
				if maximized {
					maxLabel = "还原"
					maxIcon = common.IconRestore
				}
				maxBtn := ui.ButtonBase(c).Key("win-max").Size(30, 30).Radius(6).Center().
					Cursor(ui.CursorPointer).Label(maxLabel).Tooltip(maxLabel).MaximizeButton()
				if maxBtn.Hovered() {
					maxBtn = maxBtn.Background(t.Surface)
				}
				maxBtn.Children(func() {
					ui.Icon(c, maxIcon).FontSize(12).TextColor(t.Text)
				})
				if maxBtn.Clicked() {
					if w := s.app.Window(); w != nil {
						w.ToggleMaximize()
						w.Invalidate()
					}
				}

				closeBtn := ui.ButtonBase(c).Key("win-close").Size(30, 30).Radius(6).Center().
					Cursor(ui.CursorPointer).Label("关闭").Tooltip("关闭")
				closeHovered := closeBtn.Hovered()
				if closeHovered {
					closeBtn = closeBtn.Background(t.Danger)
				}
				closeIconColor := t.Text
				if closeHovered {
					closeIconColor = ui.Hex("#ffffff")
				}
				closeBtn.Children(func() {
					ui.Icon(c, common.IconClose).FontSize(12).TextColor(closeIconColor)
				})
				if closeBtn.Clicked() {
					if w := s.app.Window(); w != nil {
						w.Close()
					}
				}
			})
		})
	})
}

func (s *Shell) noticeBar(c *ui.Context) {
	notice, _ := s.app.CurrentNotice()
	if notice.Text == "" {
		return
	}
	c.After(time.Second)
	age := time.Since(notice.At)
	if age > 8*time.Second {
		return
	}

	t := c.Theme()
	color := t.TextMuted
	svg := common.IconAlert
	switch notice.Kind {
	case app.NoticeSuccess:
		color = t.Success
		svg = common.IconCheck
	case app.NoticeWarning:
		color = t.Warning
		svg = common.IconAlert
	case app.NoticeError:
		color = t.Danger
		svg = common.IconAlert
	case app.NoticeInfo:
		color = t.Accent
		svg = common.IconAlert
	}

	ui.Row(c).Absolute().Right(24).Bottom(24).MaxWidth(560).Padding(10, 14).Gap(10).
		Radius(10).Background(t.Surface).Border(1, t.Border).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, svg).FontSize(14).TextColor(color)
		ui.Text(c, notice.Text).FontSize(12).Grow(1)
		if common.IconButton(c, common.IconClose, "关闭").Clicked() {
			s.app.Notify(notice.Kind, "")
		}
	})
}

func stateColor(c *ui.Context, st app.ConnState) ui.Color {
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

func (s *Shell) preferences() prefs.Prefs {
	if s.prefs == nil {
		return prefs.Default()
	}
	return s.prefs.Get()
}

func (s *Shell) themeSource() mygo.ThemeSource {
	return mygo.ThemeSource(s.preferences().Theme.Normalized())
}

func (s *Shell) applyThemePreference(theme prefs.Theme) {
	src := mygo.ThemeSource(theme.Normalized())
	mygo.Theme.SetSource(src)
	if w := s.app.Window(); w != nil {
		w.SetWindowButtonsTheme(src)
		w.Invalidate()
	}
}

// Quit 先标记主动退出，避免关闭到托盘拦截窗口关闭。
func (s *Shell) Quit() {
	s.quitting.Store(true)
	mygo.App.Quit()
}

func (s *Shell) ShowWindow() {
	w := s.app.Window()
	if w == nil {
		return
	}
	if w.IsMinimized() {
		w.Restore()
	}
	w.Show()
	w.Focus()
}

func (s *Shell) HideWindow() {
	if w := s.app.Window(); w != nil {
		w.Hide()
	}
}

func shouldHideOnClose(closeToTray, quitting bool) bool {
	return closeToTray && !quitting
}

func (s *Shell) initDeviceState() {
	if s.app == nil {
		return
	}
	s.deviceState = s.app.Dev.Status().State
	s.deviceKnown = true
}

func (s *Shell) observeDevice() {
	if s.app == nil {
		return
	}
	st := s.app.Dev.Status()
	if !s.deviceKnown {
		s.deviceKnown = true
		s.deviceState = st.State
		return
	}
	prev := s.deviceState
	s.deviceState = st.State
	if prev == st.State {
		return
	}
	s.notifyDeviceState(prev, st, time.Now())
}

const (
	deviceNotifyDedupe       = 2 * time.Second
	deviceNotifyStartupGrace = 2 * time.Second
)

func shouldNotifyDevice(prev, next, last app.ConnState, lastAt, now time.Time, enabled bool) bool {
	if !enabled || prev == next || next == app.StateConnecting {
		return false
	}
	return !(next == last && now.Sub(lastAt) < deviceNotifyDedupe)
}

func (s *Shell) notifyDeviceState(prev app.ConnState, st app.Status, now time.Time) {
	if !s.notifyReadyAt.IsZero() && now.Before(s.notifyReadyAt) {
		return
	}
	if !shouldNotifyDevice(prev, st.State, s.lastNotifyState, s.lastNotifyAt, now, s.preferences().NotifyDevice) {
		return
	}
	s.lastNotifyState = st.State
	s.lastNotifyAt = now

	n := mygo.NewNotification(mygo.NotificationOptions{
		ID:    "cthermal-device-state",
		Title: "C-thermal Studio",
		Body:  deviceMessage(st),
		Group: "device",
	})
	n.OnClick(func() {
		s.ShowWindow()
	})
	go func() {
		if err := n.Show(); err != nil {
			slog.Debug("设备状态通知未显示", "err", err)
		}
	}()
}

func deviceMessage(st app.Status) string {
	switch st.State {
	case app.StateOnline:
		if st.Version != "" {
			return "设备已连接，固件 v" + st.Version
		}
		return "设备已连接，可以抓屏与修改参数"
	case app.StateBootloader:
		return "设备已进入 UF2 Bootloader，可以开始固件升级"
	case app.StateDisconnected:
		return "设备已断开，请检查 USB 连接"
	default:
		return "设备连接中…"
	}
}

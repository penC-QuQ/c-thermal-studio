package shell

import (
	"fmt"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"c-thermal-studio/internal/app"
)

// AppMenu 构建系统菜单栏的应用菜单，保留全局快捷键与 Alt/F10。
func AppMenu(a *app.App) *mygo.Menu {
	nav := func(label, page, accel string) *mygo.MenuItem {
		return &mygo.MenuItem{Label: label, Accelerator: accel, Click: func(*mygo.MenuItem, *mygo.Window) {
			a.SetPage(page)
		}}
	}
	return mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Label: "文件", Submenu: []*mygo.MenuItem{
			{Label: "保存设备画面…", Accelerator: "CmdOrCtrl+S", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.SaveScreenshotWithDialog()
			}},
			{Label: "复制设备画面", Accelerator: "CmdOrCtrl+Shift+C", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.CopyScreenshot()
			}},
			mygo.Separator(),
			{Role: mygo.RoleQuit, Label: "退出"},
		}},
		{Label: "视图", Submenu: []*mygo.MenuItem{
			nav("概览", app.PageDashboard, "CmdOrCtrl+1"),
			nav("设备屏幕", app.PageScreen, "CmdOrCtrl+2"),
			nav("热成像预览", app.PageCamera, "CmdOrCtrl+3"),
			nav("SD 卡相册", app.PageGallery, "CmdOrCtrl+4"),
			nav("串口日志", app.PageLogs, "CmdOrCtrl+5"),
			nav("固件升级", app.PageFirmware, "CmdOrCtrl+6"),
			nav("设备设置", app.PageSettings, "CmdOrCtrl+7"),
		}},
		{Label: "设备", Submenu: []*mygo.MenuItem{
			{Label: "刷新设备状态", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.Dev.Reconnect()
				a.Notify(app.NoticeInfo, "正在重新扫描设备…")
			}},
			{Label: "同步电脑时间到 RTC", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.SyncTime()
			}},
			mygo.Separator(),
			{Label: "进入 UF2 Bootloader", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.RebootToBootloader()
			}},
		}},
		{Label: "帮助", Submenu: []*mygo.MenuItem{
			{Label: "关于 C-thermal Studio", Click: func(_ *mygo.MenuItem, w *mygo.Window) {
				showAbout(a, w)
			}},
		}},
	})
}

func buildAppUIMenu(a *app.App, m *ui.Menu) {
	m.Submenu("文件", func(m *ui.Menu) {
		if m.Item("保存设备画面…").Shortcut(ui.Cmd, ui.KeyS).Chosen() {
			a.SaveScreenshotWithDialog()
		}
		if m.Item("复制设备画面").Shortcut(ui.Cmd|ui.Shift, ui.KeyC).Chosen() {
			a.CopyScreenshot()
		}
		m.Separator()
		if m.Item("退出").Chosen() {
			mygo.App.Quit()
		}
	})
	m.Submenu("视图", func(m *ui.Menu) {
		nav := func(label, page string, key ui.Key) {
			if m.Item(label).Shortcut(ui.Cmd, key).Chosen() {
				a.SetPage(page)
			}
		}
		nav("概览", app.PageDashboard, ui.Key1)
		nav("设备屏幕", app.PageScreen, ui.Key2)
		nav("热成像预览", app.PageCamera, ui.Key3)
		nav("SD 卡相册", app.PageGallery, ui.Key4)
		nav("串口日志", app.PageLogs, ui.Key5)
		nav("固件升级", app.PageFirmware, ui.Key6)
		nav("设备设置", app.PageSettings, ui.Key7)
	})
	m.Submenu("设备", func(m *ui.Menu) {
		if m.Item("刷新设备状态").Chosen() {
			a.Dev.Reconnect()
			a.Notify(app.NoticeInfo, "正在重新扫描设备…")
		}
		if m.Item("同步电脑时间到 RTC").Chosen() {
			a.SyncTime()
		}
		m.Separator()
		if m.Item("进入 UF2 Bootloader").Chosen() {
			a.RebootToBootloader()
		}
	})
	m.Submenu("帮助", func(m *ui.Menu) {
		if m.Item("关于 C-thermal Studio").Chosen() {
			showAbout(a, a.Window())
		}
	})
}

func showAbout(a *app.App, parent *mygo.Window) {
	if parent == nil {
		parent = a.Window()
	}
	_, _ = mygo.Dialog.Message(mygo.MessageOptions{
		Parent:  parent,
		Type:    mygo.MessageInfo,
		Title:   "C-thermal Studio",
		Message: "C-thermal Studio " + app.DisplayVersion(),
		Detail:  fmt.Sprintf("纯 Go + MyGo Native UI 热成像相机配套工具\nGo %s / VID 0xFFE7 / PID 0x0721", runtime.Version()),
	})
}

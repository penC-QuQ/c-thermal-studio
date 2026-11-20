package main

import (
	"fmt"
	"log"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"c-thermal-studio/internal/app"
	"c-thermal-studio/internal/ui/shell"
)

func main() {
	a := app.New()
	defer a.Close()

	mygo.App.WhenReady(func() {
		sh := shell.New(a)
		w := mygo.NewWindow(mygo.WindowOptions{
			Title:     "C-thermal Studio",
			Width:     1240,
			Height:    820,
			MinWidth:  1000,
			MinHeight: 680,
			StateKey:  "main",
			Content:   ui.View(sh.View),
		})
		a.Attach(w)

		mygo.App.SetMenu(appMenu(a))
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func appMenu(a *app.App) *mygo.Menu {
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
				_, _ = mygo.Dialog.Message(mygo.MessageOptions{
					Parent:  w,
					Type:    mygo.MessageInfo,
					Title:   "C-thermal Studio",
					Message: "C-thermal Studio " + app.DisplayVersion(),
					Detail:  fmt.Sprintf("纯 Go + MyGo Native UI 热成像相机配套工具\nGo %s / VID 0xFFE7 / PID 0x0721", runtime.Version()),
				})
			}},
		}},
	})
}

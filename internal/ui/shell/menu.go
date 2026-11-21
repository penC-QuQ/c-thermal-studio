package shell

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"c-thermal-studio/internal/app"
)

type menuEntry struct {
	ID          string
	Label       string
	Accelerator string
	Disabled    bool
	Separator   bool
	Run         func(s *Shell, w *mygo.Window)
}

type menuGroup struct {
	Label string
	Items []menuEntry
}

// menuSpec 是原生菜单与标题栏弹出菜单共用的唯一数据源。
func menuSpec(s *Shell) []menuGroup {
	nav := func(label, page, accel string) menuEntry {
		return menuEntry{
			ID:          "view." + page,
			Label:       label,
			Accelerator: accel,
			Run: func(s *Shell, _ *mygo.Window) {
				s.app.SetPage(page)
			},
		}
	}
	return []menuGroup{
		{
			Label: "文件",
			Items: []menuEntry{
				{ID: "file.save", Label: "保存设备画面…", Accelerator: "CmdOrCtrl+S",
					Run: func(s *Shell, _ *mygo.Window) { s.app.SaveScreenshotWithDialog() }},
				{ID: "file.copy", Label: "复制设备画面", Accelerator: "CmdOrCtrl+Shift+C",
					Run: func(s *Shell, _ *mygo.Window) { s.app.CopyScreenshot() }},
				{Separator: true},
				{ID: "app.quit", Label: "退出",
					Run: func(s *Shell, _ *mygo.Window) { s.Quit() }},
			},
		},
		{
			Label: "视图",
			Items: []menuEntry{
				nav("概览", app.PageDashboard, "CmdOrCtrl+1"),
				nav("设备屏幕", app.PageScreen, "CmdOrCtrl+2"),
				nav("热成像预览", app.PageCamera, "CmdOrCtrl+3"),
				nav("热成像分析", app.PageAnalysis, "CmdOrCtrl+8"),
				nav("SD 卡相册", app.PageGallery, "CmdOrCtrl+4"),
				nav("串口日志", app.PageLogs, "CmdOrCtrl+5"),
				nav("固件升级", app.PageFirmware, "CmdOrCtrl+6"),
				nav("设备设置", app.PageSettings, "CmdOrCtrl+7"),
			},
		},
		{
			Label: "设备",
			Items: []menuEntry{
				{ID: "device.refresh", Label: "刷新设备状态",
					Run: func(s *Shell, _ *mygo.Window) {
						s.app.Dev.Reconnect()
						s.app.Notify(app.NoticeInfo, "正在重新扫描设备…")
					}},
				{ID: "device.syncTime", Label: "同步电脑时间到 RTC",
					Run: func(s *Shell, _ *mygo.Window) { s.app.SyncTime() }},
				{Separator: true},
				{ID: "device.bootloader", Label: "进入 UF2 Bootloader",
					Run: func(s *Shell, _ *mygo.Window) { s.app.RebootToBootloader() }},
			},
		},
		{
			Label: "帮助",
			Items: []menuEntry{
				{ID: "help.about", Label: "关于 C-thermal Studio",
					Run: func(s *Shell, w *mygo.Window) {
						if w == nil {
							w = s.app.Window()
						}
						showAbout(s.app, w)
					}},
			},
		},
	}
}

// AppMenu 构建系统菜单栏的应用菜单，保留全局快捷键与 Alt/F10。
func (s *Shell) AppMenu() *mygo.Menu {
	items := []*mygo.MenuItem{{Role: mygo.RoleAppMenu}}
	return mygo.NewMenu(append(items, nativeMenuItems(s)...))
}

func nativeMenuItems(s *Shell) []*mygo.MenuItem {
	groups := menuSpec(s)
	items := make([]*mygo.MenuItem, 0, len(groups))
	for _, group := range groups {
		sub := make([]*mygo.MenuItem, 0, len(group.Items))
		for _, entry := range group.Items {
			if entry.Separator {
				sub = append(sub, mygo.Separator())
				continue
			}
			entry := entry
			sub = append(sub, &mygo.MenuItem{
				ID:          entry.ID,
				Label:       entry.Label,
				Accelerator: entry.Accelerator,
				Disabled:    entry.Disabled,
				Click: func(_ *mygo.MenuItem, w *mygo.Window) {
					if entry.Run != nil {
						entry.Run(s, w)
					}
				},
			})
		}
		items = append(items, &mygo.MenuItem{Label: group.Label, Submenu: sub})
	}
	return items
}

func buildAppUIMenu(s *Shell, m *ui.Menu) {
	for _, group := range menuSpec(s) {
		group := group
		m.Submenu(group.Label, func(m *ui.Menu) {
			for _, entry := range group.Items {
				if entry.Separator {
					m.Separator()
					continue
				}
				entry := entry
				item := m.Item(entry.Label).Disabled(entry.Disabled)
				if entry.ID != "" {
					item.ID(entry.ID)
				}
				if mods, key, ok := parseAccelerator(entry.Accelerator); ok {
					item.Shortcut(mods, key)
				}
				if item.Chosen() && entry.Run != nil {
					entry.Run(s, nil)
				}
			}
		})
	}
}

func parseAccelerator(accel string) (ui.Modifiers, ui.Key, bool) {
	if accel == "" {
		return 0, 0, false
	}
	parts := strings.Split(accel, "+")
	if len(parts) == 0 {
		return 0, 0, false
	}
	var mods ui.Modifiers
	for _, part := range parts[:len(parts)-1] {
		switch part {
		case "CmdOrCtrl", "Cmd", "CommandOrControl":
			mods |= ui.Cmd
		case "Ctrl", "Control":
			mods |= ui.Ctrl
		case "Shift":
			mods |= ui.Shift
		case "Alt":
			mods |= ui.Alt
		default:
			return 0, 0, false
		}
	}
	key, ok := keyByName(parts[len(parts)-1])
	return mods, key, ok
}

func keyByName(name string) (ui.Key, bool) {
	name = strings.ToUpper(strings.TrimSpace(name))
	if len(name) != 1 {
		return 0, false
	}
	switch c := name[0]; {
	case c >= 'A' && c <= 'Z':
		return letterKeys[c-'A'], true
	case c >= '0' && c <= '9':
		return digitKeys[c-'0'], true
	}
	return 0, false
}

var letterKeys = [...]ui.Key{
	ui.KeyA, ui.KeyB, ui.KeyC, ui.KeyD, ui.KeyE, ui.KeyF, ui.KeyG, ui.KeyH,
	ui.KeyI, ui.KeyJ, ui.KeyK, ui.KeyL, ui.KeyM, ui.KeyN, ui.KeyO, ui.KeyP,
	ui.KeyQ, ui.KeyR, ui.KeyS, ui.KeyT, ui.KeyU, ui.KeyV, ui.KeyW, ui.KeyX,
	ui.KeyY, ui.KeyZ,
}

var digitKeys = [...]ui.Key{
	ui.Key0, ui.Key1, ui.Key2, ui.Key3, ui.Key4,
	ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9,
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

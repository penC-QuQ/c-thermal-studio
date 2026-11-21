package shell

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"c-thermal-studio/internal/app"
	"c-thermal-studio/internal/prefs"
)

func newTestShell(t *testing.T) (*app.App, *Shell) {
	t.Helper()
	a := app.New()
	t.Cleanup(a.Close)
	store, err := prefs.Load(t.TempDir())
	if err != nil {
		t.Fatalf("加载测试偏好失败: %v", err)
	}
	return a, New(a, store)
}

func TestShellBuildsEveryPage(t *testing.T) {
	a, sh := newTestShell(t)
	tt := ui.NewTester(sh.View, 1240, 820)

	for _, page := range app.Pages {
		a.SetPage(page.ID)
		tt.Frame()
		if !tt.HasText(page.Title) {
			t.Errorf("页面 %s 未显示标题 %q", page.ID, page.Title)
		}
	}
}

func TestShellEveryPageFitsMinimumWindow(t *testing.T) {
	a, sh := newTestShell(t)
	tt := ui.NewTester(sh.View, 1000, 680)

	for _, page := range app.Pages {
		a.SetPage(page.ID)
		tt.Frame()
		if !tt.HasText(page.Title) {
			t.Errorf("最小窗口下页面 %s 未显示标题 %q", page.ID, page.Title)
		}
	}
}

func TestShellTitleBarControls(t *testing.T) {
	a, sh := newTestShell(t)
	tt := ui.NewTester(sh.View, 1240, 820)
	tt.Frame()

	// ui.Tester 按 Label 查找控件；标题栏控件的 Key 由 automation 的 key= 选择器验证。
	for _, label := range []string{"最小化", "最大化", "关闭", "菜单"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("页头缺少 %q 控件", label)
		}
	}

	if err := tt.Click("最小化"); err != nil {
		t.Fatalf("点击最小化按钮失败: %v", err)
	}
	if err := tt.Click("最大化"); err != nil {
		t.Fatalf("点击最大化按钮失败: %v", err)
	}

	if err := tt.Click("菜单"); err != nil {
		t.Fatalf("点击菜单按钮失败: %v", err)
	}
	tt.Frame()
	items := tt.Menu()
	for _, want := range []string{"文件", "视图", "设备", "帮助"} {
		found := false
		for _, label := range items {
			if label == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("应用菜单缺少 %q，实际为 %v", want, items)
		}
	}

	if err := tt.ChooseMenuItem("视图", "设备屏幕"); err != nil {
		t.Fatalf("选择菜单项 视图 > 设备屏幕 失败: %v", err)
	}
	if got := a.Page(); got != app.PageScreen {
		t.Fatalf("选择 视图 > 设备屏幕 后页面为 %q，期望 %q", got, app.PageScreen)
	}

	tt.Frame()
	if err := tt.Click("菜单"); err != nil {
		t.Fatalf("重新打开菜单失败: %v", err)
	}
	if err := tt.ChooseMenuItem("视图", "概览"); err != nil {
		t.Fatalf("选择菜单项 视图 > 概览 失败: %v", err)
	}
	if got := a.Page(); got != app.PageDashboard {
		t.Fatalf("选择 视图 > 概览 后页面为 %q，期望 %q", got, app.PageDashboard)
	}

	tt.CloseMenu()
}

func TestShellTitleBarCloseWithoutWindow(t *testing.T) {
	a, sh := newTestShell(t)
	tt := ui.NewTester(sh.View, 1240, 820)

	// ui.NewTester 没有真实窗口，关闭按钮必须经由 a.Window() 的 nil guard 安全返回。
	if a.Window() != nil {
		t.Fatalf("ui.NewTester 环境不应绑定真实窗口")
	}
	tt.Frame()
	if err := tt.Click("关闭"); err != nil {
		t.Fatalf("点击关闭按钮失败: %v", err)
	}
	if a.Window() != nil {
		t.Fatalf("点击关闭后仍不应绑定真实窗口")
	}
}

func TestMenuSpecMatchesNativeMenu(t *testing.T) {
	s := &Shell{}
	groups := menuSpec(s)
	items := nativeMenuItems(s)
	if len(items) != len(groups) {
		t.Fatalf("原生菜单分组 %d 个，数据描述 %d 个", len(items), len(groups))
	}
	for i, group := range groups {
		item := items[i]
		if item.Label != group.Label {
			t.Fatalf("第 %d 个分组标签为 %q，期望 %q", i, item.Label, group.Label)
		}
		if len(item.Submenu) != len(group.Items) {
			t.Fatalf("分组 %q 原生项 %d 个，数据描述 %d 个", group.Label, len(item.Submenu), len(group.Items))
		}
		for j, entry := range group.Items {
			got := item.Submenu[j]
			if entry.Separator {
				if got.Type != mygo.MenuItemSeparator {
					t.Fatalf("分组 %q 第 %d 项应为分隔符", group.Label, j)
				}
				continue
			}
			if got.ID != entry.ID || got.Label != entry.Label ||
				got.Accelerator != entry.Accelerator || got.Disabled != entry.Disabled {
				t.Fatalf("分组 %q 第 %d 项为 %+v，期望 %+v", group.Label, j, got, entry)
			}
		}
	}
}

func TestMenuAcceleratorsParseForUIMenu(t *testing.T) {
	s := &Shell{}
	for _, group := range menuSpec(s) {
		for _, entry := range group.Items {
			if entry.Separator || entry.Accelerator == "" {
				continue
			}
			if _, _, ok := parseAccelerator(entry.Accelerator); !ok {
				t.Errorf("%s 的快捷键 %q 无法转换为 ui.Shortcut", entry.Label, entry.Accelerator)
			}
		}
	}

	mods, key, ok := parseAccelerator("CmdOrCtrl+Shift+C")
	if !ok || mods != ui.Cmd|ui.Shift || key != ui.KeyC {
		t.Fatalf("CmdOrCtrl+Shift+C 解析为 mods=%v key=%v ok=%v", mods, key, ok)
	}
	if _, _, ok := parseAccelerator("CmdOrCtrl+Hyper+X"); ok {
		t.Fatal("未知修饰键应解析失败")
	}
}

func TestShouldHideOnClose(t *testing.T) {
	cases := []struct {
		closeToTray bool
		quitting    bool
		want        bool
	}{
		{false, false, false},
		{true, false, true},
		{true, true, false},
		{false, true, false},
	}
	for _, tc := range cases {
		if got := shouldHideOnClose(tc.closeToTray, tc.quitting); got != tc.want {
			t.Errorf("shouldHideOnClose(%v, %v) = %v，期望 %v",
				tc.closeToTray, tc.quitting, got, tc.want)
		}
	}
}

func TestShouldNotifyDevice(t *testing.T) {
	now := time.Now()
	last := now.Add(-time.Second)
	cases := []struct {
		name    string
		prev    app.ConnState
		next    app.ConnState
		last    app.ConnState
		lastAt  time.Time
		enabled bool
		want    bool
	}{
		{"关闭通知", app.StateDisconnected, app.StateOnline, app.StateOnline, last, false, false},
		{"状态未变化", app.StateOnline, app.StateOnline, app.StateOnline, last, true, false},
		{"连接中不打扰", app.StateDisconnected, app.StateConnecting, 0, time.Time{}, true, false},
		{"首次上线", app.StateDisconnected, app.StateOnline, 0, time.Time{}, true, true},
		{"两秒内同状态去重", app.StateDisconnected, app.StateOnline, app.StateOnline, last, true, false},
		{"超过两秒再次通知", app.StateDisconnected, app.StateOnline, app.StateOnline, now.Add(-3 * time.Second), true, true},
	}
	for _, tc := range cases {
		got := shouldNotifyDevice(tc.prev, tc.next, tc.last, tc.lastAt, now, tc.enabled)
		if got != tc.want {
			t.Errorf("%s: shouldNotifyDevice = %v，期望 %v", tc.name, got, tc.want)
		}
	}
}

func TestDeviceMessage(t *testing.T) {
	if got := deviceMessage(app.Status{State: app.StateOnline, Version: "1.2.3"}); got != "设备已连接（App 在线 v1.2.3）" {
		t.Fatalf("在线通知文案为 %q", got)
	}
	if got := deviceMessage(app.Status{State: app.StateDisconnected}); got != "设备已断开，请检查 USB 连接" {
		t.Fatalf("断开通知文案为 %q", got)
	}
}

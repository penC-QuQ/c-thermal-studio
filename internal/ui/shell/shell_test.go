package shell

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"c-thermal-studio/internal/app"
)

func TestShellBuildsEveryPage(t *testing.T) {
	a := app.New()
	t.Cleanup(a.Close)
	sh := New(a)
	tt := ui.NewTester(sh.View, 1240, 820)

	for _, page := range app.Pages {
		a.SetPage(page.ID)
		tt.Frame()
		if !tt.HasText(page.Title) {
			t.Errorf("页面 %s 未显示标题 %q", page.ID, page.Title)
		}
	}
}

func TestShellTitleBarControls(t *testing.T) {
	a := app.New()
	t.Cleanup(a.Close)
	sh := New(a)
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
	a := app.New()
	t.Cleanup(a.Close)
	sh := New(a)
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

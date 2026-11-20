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

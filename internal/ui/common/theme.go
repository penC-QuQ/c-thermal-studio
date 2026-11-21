package common

import "github.com/egoist/mygo/ui"

var (
	light = thermalTheme(ui.LightTheme(), false)
	dark  = thermalTheme(ui.DarkTheme(), true)
)

func thermalTheme(t *ui.Theme, isDark bool) *ui.Theme {
	if isDark {
		t.Accent = ui.Hex("#fb923c")
		t.AccentHover = ui.Hex("#fdba74")
		t.AccentPressed = ui.Hex("#f97316")
		t.AccentText = ui.Hex("#1c1917")
		t.Selection = ui.RGBA(251, 146, 60, 0.35)
		t.Focus = ui.RGBA(253, 186, 116, 0.65)
	} else {
		t.Accent = ui.Hex("#c2410c")
		t.AccentHover = ui.Hex("#9a3412")
		t.AccentPressed = ui.Hex("#7c2d12")
		t.AccentText = ui.Hex("#ffffff")
		t.Selection = ui.RGBA(194, 65, 12, 0.2)
		t.Focus = ui.RGBA(194, 65, 12, 0.55)
	}
	t.Radius = 8
	t.Spacing = 6
	return t
}

func Theme(isDark bool) *ui.Theme {
	if isDark {
		return dark
	}
	return light
}

func ApplyTheme(c *ui.Context) {
	ApplyThemeFor(c, "system")
}

// ApplyThemeFor 按 system/light/dark 选择主题并安装到当前帧。
func ApplyThemeFor(c *ui.Context, mode string) {
	dark := c.Theme().Dark
	switch mode {
	case "light":
		dark = false
	case "dark":
		dark = true
	}
	c.SetTheme(Theme(dark))
}

func SuccessColor(t *ui.Theme) ui.Color { return t.Success }
func DangerColor(t *ui.Theme) ui.Color  { return t.Danger }
func WarningColor(t *ui.Theme) ui.Color { return t.Warning }

package shell

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"log/slog"

	"github.com/egoist/mygo"
)

func (s *Shell) setupTray() {
	icon, err := trayIconPNG()
	if err != nil {
		slog.Warn("生成托盘图标失败", "err", err)
	}
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Label: "显示主窗口", Click: func(*mygo.MenuItem, *mygo.Window) { s.ShowWindow() }},
		{Label: "隐藏", Click: func(*mygo.MenuItem, *mygo.Window) { s.HideWindow() }},
		mygo.Separator(),
		{Label: "退出", Click: func(*mygo.MenuItem, *mygo.Window) { s.Quit() }},
	})
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:      "main",
		Icon:    icon,
		ToolTip: "C-thermal Studio",
		Menu:    menu,
	})
	if err != nil {
		slog.Warn("初始化系统托盘失败，关闭到托盘将不可用", "err", err)
		return
	}
	tray.OnClick(func() {
		s.ShowWindow()
	})
	s.tray = tray
}

func trayIconPNG() ([]byte, error) {
	const size = 32
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	orange := color.NRGBA{R: 0xf9, G: 0x73, B: 0x16, A: 0xff}
	white := color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}

	const cx, cy, radius = 16.0, 16.0, 15.5
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dx, dy := float64(x)+0.5-cx, float64(y)+0.5-cy
			if dx*dx+dy*dy <= radius*radius {
				img.SetNRGBA(x, y, orange)
			}
		}
	}

	for y := 8; y <= 20; y++ {
		for x := 14; x <= 17; x++ {
			img.SetNRGBA(x, y, white)
		}
	}
	const bulbX, bulbY, bulbR = 15.5, 22.5, 5.0
	for y := 16; y < size; y++ {
		for x := 8; x < size; x++ {
			dx, dy := float64(x)+0.5-bulbX, float64(y)+0.5-bulbY
			if dx*dx+dy*dy <= bulbR*bulbR {
				img.SetNRGBA(x, y, white)
			}
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

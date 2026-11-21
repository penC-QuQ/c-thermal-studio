package main

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"c-thermal-studio/internal/app"
	"c-thermal-studio/internal/prefs"
	"c-thermal-studio/internal/ui/shell"
)

func main() {
	a := app.New()
	defer a.Close()

	store := loadPrefs()
	mygo.Theme.SetSource(mygo.ThemeSource(store.Get().Theme))

	mygo.App.WhenReady(func() {
		sh := shell.New(a, store)
		w := mygo.NewWindow(mygo.WindowOptions{
			Title:             "C-thermal Studio",
			Width:             1240,
			Height:            820,
			MinWidth:          1000,
			MinHeight:         680,
			StateKey:          "main",
			TitleBarStyle:     mygo.TitleBarHidden,
			HideWindowButtons: true,
			Content:           ui.View(sh.View),
		})
		removeWindowBorder(w.NativeHandle())
		a.Attach(w)
		sh.Attach(w)

		mygo.App.SetMenu(sh.AppMenu())
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func loadPrefs() *prefs.Store {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		log.Printf("无法定位用户数据目录，偏好设置只在本次运行生效: %v", err)
	}
	store, err := prefs.Load(dir)
	if err != nil {
		log.Printf("读取偏好设置失败，已使用默认值: %v", err)
	}
	return store
}

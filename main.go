package main

import (
	"log"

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

		mygo.App.SetMenu(shell.AppMenu(a))
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

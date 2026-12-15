package main

import (
	_ "embed"
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"squirrel-manager/internal/app"
	"squirrel-manager/internal/rime"
)

//go:embed resources/icon.png
var appIcon []byte

var (
	sharedState *app.State
	mainWin     *mygo.Window
)

func ensureMainWindow() *mygo.Window {
	if mainWin != nil && !mainWin.IsDestroyed() {
		if mainWin.IsMinimized() {
			mainWin.Restore()
		}
		mainWin.Show()
		mainWin.Focus()
		mygo.App.Focus()
		return mainWin
	}

	if sharedState == nil {
		sharedState = app.NewState()
		sharedState.SetAppIcon(appIcon)
	}

	opts := mygo.WindowOptions{
		Title:     rime.AppName,
		Width:     1080,
		Height:    720,
		MinWidth:  860,
		MinHeight: 560,
		Content:   ui.View(app.View(sharedState)),
	}

	win := mygo.NewWindow(opts)
	_ = win.SetIcon(appIcon)
	sharedState.AttachWindow(win)
	mainWin = win
	mygo.App.Focus()
	return mainWin
}

func main() {
	mygo.App.SetName(rime.AppName)
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}

	mygo.App.OnSecondInstance(func(_ []string, _ string) {
		ensureMainWindow()
	})

	mygo.App.OnActivate(func(_ bool) {
		ensureMainWindow()
	})

	mygo.App.WhenReady(func() {
		_ = mygo.App.Dock.SetIcon(appIcon)
		ensureMainWindow()
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

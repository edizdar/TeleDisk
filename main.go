package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend
var assets embed.FS

//go:embed build/windows/icon.ico
var trayIcon []byte

func main() {
	app := NewApp()

	err := wails.Run(&options.App{
		Title:            "TeleDisk v" + AppVersion + " — Şifreli Telegram Sanal Diski",
		Width:            1020,
		Height:           710,
		MinWidth:         780,
		MinHeight:        560,
		BackgroundColour: &options.RGBA{R: 11, G: 16, B: 32, A: 255},
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		OnStartup:     app.startup,
		OnBeforeClose: app.beforeClose,
		OnShutdown:    app.shutdown,
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "teledisk-erol-dizdar-v1",
			OnSecondInstanceLaunch: func(_ options.SecondInstanceData) {
				app.showMainWindow()
			},
		},
		Bind: []any{
			app,
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			Theme:                windows.Dark,
			WebviewUserDataPath:  app.WebviewDir(),
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}

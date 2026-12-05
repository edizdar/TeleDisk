//go:build windows

package main

import (
	"sync"

	"fyne.io/systray"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

var stopTrayOnce sync.Once

func (a *App) startTray() {
	go systray.Run(func() {
		if len(trayIcon) > 0 {
			systray.SetIcon(trayIcon)
		}
		systray.SetTitle("TeleDisk")
		systray.SetTooltip("TeleDisk v" + AppVersion + " — Şifreli Telegram Sanal Diski")

		mShow := systray.AddMenuItem("TeleDisk'i Aç", "Pencereyi göster")
		mDrive := systray.AddMenuItem("Sürücüyü Gezgin'de Aç", "Bağlı sanal diski aç")
		systray.AddSeparator()
		mQuit := systray.AddMenuItem("Çıkış", "Sürücüyü ayır ve çık")

		go func() {
			for {
				select {
				case <-mShow.ClickedCh:
					if a.ctx != nil {
						runtime.WindowUnminimise(a.ctx)
						runtime.WindowShow(a.ctx)
					}
				case <-mDrive.ClickedCh:
					a.OpenDrive()
				case <-mQuit.ClickedCh:
					a.QuitFromTray()
					return
				}
			}
		}()
	}, func() {})
}

func (a *App) stopTray() {
	stopTrayOnce.Do(func() {
		systray.Quit()
	})
}

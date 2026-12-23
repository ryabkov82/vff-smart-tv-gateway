//go:build windows

package main

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/app"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"golang.org/x/sys/windows"
)

//go:embed all:frontend
var embedded embed.FS

//go:embed icon-256.png
var iconPNG []byte

func main() {
	if err := ensureWebView2(); err != nil {
		fatalBox(err.Error())
		os.Exit(1)
	}
	svc, err := app.Open()
	if err != nil {
		fatalBox("Не удалось открыть каталог настроек.")
		os.Exit(1)
	}
	assets, err := fs.Sub(embedded, "frontend")
	if err != nil {
		fatalBox("Не удалось загрузить интерфейс.")
		os.Exit(1)
	}
	gui := &GUI{svc: svc}
	wailsApp := application.New(application.Options{
		Name:        "VFF Smart TV Gateway",
		Description: "Локальный DNS/SNI шлюз для Smart TV",
		Icon:        iconPNG,
		Services:    []application.Service{application.NewService(gui)},
		Assets: application.AssetOptions{
			Handler: application.BundledAssetFileServer(assets),
		},
		OnShutdown: func() {
			svc.Shutdown()
		},
	})
	gui.app = wailsApp
	window := wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "VFF Smart TV Gateway",
		Width:     520,
		Height:    860,
		MinWidth:  480,
		MinHeight: 640,
		URL:       "/",
	})
	gui.window = window
	window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		snap := svc.Snapshot()
		if snap.State == app.StateRunning || snap.State == app.StateStarting || snap.State == app.StateError {
			text := "Шлюз будет остановлен.\n\nПосле остановки верните штатный DNS телевизора."
			if !confirmBox(text) {
				event.Cancel()
				return
			}
		}
		svc.Shutdown()
	})
	if err := wailsApp.Run(); err != nil {
		svc.Shutdown()
		fatalBox("Не удалось запустить окно приложения.")
		os.Exit(1)
	}
}

func ensureWebView2() error {
	ver, err := getWebView2Version()
	if err != nil || strings.TrimSpace(ver) == "" {
		return fmt.Errorf("Не найден Microsoft Edge WebView2 Runtime.\n\nУстановите Evergreen Runtime с сайта Microsoft и запустите приложение снова:\nhttps://developer.microsoft.com/microsoft-edge/webview2/")
	}
	return nil
}

func fatalBox(message string) {
	_, _ = windows.MessageBox(0, windows.StringToUTF16Ptr(message), windows.StringToUTF16Ptr("VFF Smart TV Gateway"), windows.MB_OK|windows.MB_ICONERROR)
}

func confirmBox(message string) bool {
	ret, err := windows.MessageBox(0, windows.StringToUTF16Ptr(message), windows.StringToUTF16Ptr("VFF Smart TV Gateway"), windows.MB_YESNO|windows.MB_ICONWARNING)
	return err == nil && ret == 6
}

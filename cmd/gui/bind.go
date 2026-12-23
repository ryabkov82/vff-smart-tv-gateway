//go:build windows

package main

import (
	"fmt"

	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/app"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type GUI struct {
	svc    *app.Service
	app    *application.App
	window *application.WebviewWindow
}

func (g *GUI) Snapshot() app.Snapshot { return g.svc.Snapshot() }

func (g *GUI) Detect() app.DetectResult { return g.svc.Detect() }

func (g *GUI) SaveSetup(in app.SetupInput) error { return g.svc.SaveSetup(in) }

func (g *GUI) Import(url string) (app.ImportResult, error) { return g.svc.Import(url) }

func (g *GUI) Refresh() (app.ImportResult, error) { return g.svc.Refresh() }

func (g *GUI) Servers() ([]app.Server, error) { return g.svc.Servers() }

func (g *GUI) Select(index int) error { return g.svc.Select(index) }

func (g *GUI) Start() error { return g.svc.Start() }

func (g *GUI) Stop() error { return g.svc.Stop() }

func (g *GUI) CopyDNS() error {
	snap := g.svc.Snapshot()
	if snap.DNSAddress == "" {
		return fmt.Errorf("DNS-адрес ещё не задан")
	}
	if g.app == nil || !g.app.Clipboard.SetText(snap.DNSAddress) {
		return fmt.Errorf("не удалось скопировать DNS-адрес")
	}
	return nil
}

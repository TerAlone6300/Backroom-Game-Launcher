//go:build !webui

package main

import (
	"io/fs"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// runWindow opens the native Wails window (WebView2 on Windows, WebKitGTK on
// Linux). Builds for platforms Wails cannot target use -tags webui instead.
func runWindow(assets fs.FS, api *LauncherHTTPService) {
	icon, err := fs.ReadFile(assets, "logo.png")
	if err != nil {
		log.Printf("load app icon: %v", err)
	}
	app := application.New(application.Options{
		Icon: icon,
		Assets: application.AssetOptions{
			Handler: application.BundledAssetFileServer(assets),
		},
		Services: []application.Service{
			application.NewService(api, application.ServiceOptions{Route: "/api"}),
		},
	})
	_ = app.NewWebviewWindowWithOptions(application.WebviewWindowOptions{
		Title:  "Backrooms Game Launcher",
		Width:  1180,
		Height: 780,
	})
	if err := app.Run(); err != nil {
		log.Printf("launcher stopped: %v", err)
	}
}

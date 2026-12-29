package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"

	"storage-pilot/app"
	"storage-pilot/internal/auth"
	"storage-pilot/internal/duplicates"
	"storage-pilot/internal/scanner"
)

//go:embed all:frontend/dist
var assets embed.FS

func init() {
	application.RegisterEvent[scanner.Progress]("scan:progress")
	application.RegisterEvent[duplicates.Progress]("duplicate:progress")
	application.RegisterEvent[auth.State]("auth:state")
}

func main() {
	wailsApp := application.New(application.Options{
		Name:        "StoragePilot",
		Description: "Cross-platform desktop storage analyzer",
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	pilotService := app.NewWithCallbacks(app.Callbacks{
		OnScanProgress: func(p scanner.Progress) {
			wailsApp.Event.Emit("scan:progress", p)
		},
		OnDuplicateProgress: func(p duplicates.Progress) {
			wailsApp.Event.Emit("duplicate:progress", p)
		},
		OnAuthState: func(s auth.State) {
			wailsApp.Event.Emit("auth:state", s)
		},
	})
	wailsApp.RegisterService(application.NewService(pilotService))

	wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "StoragePilot",
		Width:            1000,
		Height:           618,
		BackgroundColour: application.NewRGB(6, 7, 15),
		URL:              "/",
	})

	if err := wailsApp.Run(); err != nil {
		log.Fatal(err)
	}
}

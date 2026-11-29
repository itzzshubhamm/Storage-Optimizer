package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"

	"storage-pilot/app"
	"storage-pilot/internal/scanner"
)

//go:embed all:frontend/dist
var assets embed.FS

func init() {
	application.RegisterEvent[scanner.Progress]("scan:progress")
}

func main() {
	wailsApp := application.New(application.Options{
		Name:        "StoragePilot",
		Description: "Windows storage analyzer",
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	pilotService := app.New(func(p scanner.Progress) {
		wailsApp.Event.Emit("scan:progress", p)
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

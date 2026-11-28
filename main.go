package main

import (
	"embed"
	"io/fs"
	"log"

	"screegolauncher/core"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// The frontend is embedded into the Go binary (see frontend/dist).
//
//go:embed all:frontend/dist
var embeddedAssets embed.FS

// The bundled screego kernels are embedded as well, so the app stays a single
// self-contained binary; ProvisionBundledCore copies the matching one into the
// user data directory on first run.
//
//go:embed all:assets/cores
var embeddedCores embed.FS

// version is the launcher release, injected at build time with
// -ldflags "-X main.version=vX.Y.Z". Empty for dev builds, where the service
// falls back to the bundle's Info.plist.
var version = ""

func main() {
	bundledCores, err := fs.Sub(embeddedCores, "assets/cores")
	if err != nil {
		log.Fatal(err)
	}
	service := core.NewLauncherService(core.NewBundledPaths(bundledCores))
	service.SetAppVersion(version)

	app := application.New(application.Options{
		Name:        "Screego Launcher",
		Description: "A desktop launcher for the Screego screen-sharing server (LAN mode).",
		Services: []application.Service{
			application.NewService(service),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(embeddedAssets),
		},
		Mac: application.MacOptions{
			// Closing the window only hides it; the launcher stays resident in
			// the Dock and keeps the screego server alive.
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
		Windows: application.WindowsOptions{
			DisableQuitOnLastWindowClosed: true,
		},
		Linux: application.LinuxOptions{
			DisableQuitOnLastWindowClosed: true,
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "dev.kerolt.screego-launcher",
			OnSecondInstanceLaunch: func(_ application.SecondInstanceData) {
				service.ShowWindow()
			},
		},
		OnShutdown: func() {
			service.Shutdown()
		},
	})
	service.SetApp(app)

	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "main",
		Title:            "Screego Launcher",
		Width:            720,
		Height:           860,
		MinWidth:         640,
		MinHeight:        560,
		BackgroundColour: application.NewRGB(255, 255, 255),
		URL:              "/",
		Mac: application.MacWindow{
			// Hidden inset title bar: the page background runs to the top and
			// the native traffic lights sit inside the header band, which is
			// the drag region via --wails-draggable in the renderer.
			TitleBar:                application.MacTitleBarHiddenInset,
			InvisibleTitleBarHeight: 50,
		},
	})
	service.SetWindow(window)

	window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		if service.IsQuitting() {
			return
		}
		event.Cancel()
		window.Hide()
	})

	menu := application.NewMenu()
	menu.AddRole(application.AppMenu)
	menu.AddRole(application.FileMenu)
	menu.AddRole(application.EditMenu)
	menu.AddRole(application.ViewMenu)
	menu.AddRole(application.WindowMenu)
	app.Menu.Set(menu)

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

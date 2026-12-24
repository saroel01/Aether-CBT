package main

import (
	"embed"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/saroel01/aether-cbt/desktop/internal/sysops"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/appicon.png
var appIcon []byte

const singleInstanceUniqueID = "aether-cbt-proctor-desktop-9f4c2b8a-1d3e-4a7b-8c9d-0e1f2a3b4c5d"

func main() {
	// Windows starts the program again with administrator rights for a single change.
	if code, ours := sysops.RunAdminTask(os.Args[1:]); ours {
		os.Exit(code)
	}

	app := NewApp()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM)
	go app.quitWhenTold(stop)

	err := wails.Run(&options.App{
		Title:            "Aether CBT Proctor",
		Width:            1180,
		Height:           760,
		MinWidth:         900,
		MinHeight:        620,
		BackgroundColour: &options.RGBA{R: 244, G: 246, B: 250, A: 1},
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		OnStartup:     app.startup,
		OnBeforeClose: app.beforeClose,
		OnShutdown:    app.shutdown,
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: singleInstanceUniqueID,
			OnSecondInstanceLaunch: func(_ options.SecondInstanceData) {
				if app.ctx != nil {
					wailsRuntime.WindowUnminimise(app.ctx)
					wailsRuntime.WindowShow(app.ctx)
				}
			},
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			DisableWindowIcon:    false,
		},
		Linux: &linux.Options{
			Icon:                appIcon,
			WindowIsTranslucent: false,
		},
		Bind: []any{
			app,
		},
	})
	if err != nil {
		log.Fatalf("failed to start Aether CBT Proctor desktop app: %v", err)
	}
}

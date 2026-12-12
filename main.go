package main

import (
	"fmt"
	"os"

	"github.com/sadbody123/pagedrill/frontend"
	"github.com/sadbody123/pagedrill/internal/appcore"
	appcli "github.com/sadbody123/pagedrill/internal/cli"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

func main() {
	if len(os.Args) > 1 {
		if err := appcli.Run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
			_ = appcli.WriteError(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	core, err := appcore.New(appcore.Options{})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer core.Close()

	app := NewApp(core)
	err = wails.Run(&options.App{
		Title:     "PageDrill",
		Width:     1360,
		Height:    860,
		MinWidth:  1024,
		MinHeight: 700,
		AssetServer: &assetserver.Options{
			Assets: frontend.Assets(),
		},
		BackgroundColour: &options.RGBA{R: 250, G: 249, B: 246, A: 255},
		DragAndDrop:      &options.DragAndDrop{EnableFileDrop: true, DisableWebViewDrop: true},
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		Bind:             serviceBindings(app),
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

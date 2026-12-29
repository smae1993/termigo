package main

import (
	"embed"
	"log"
	"net/http"

	"github.com/smae1993/termigo/internal/workspace"
	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

func main() {
	service, err := workspace.Open()
	if err != nil {
		log.Fatal(err)
	}
	defer service.Close()

	app := application.New(application.Options{
		Name:        "Termigo",
		Description: "Local-first SSH and Docker workspace",
		Services:    []application.Service{application.NewService(service)},
		OnShutdown: func() {
			_ = service.Close()
		},
		Assets: application.AssetOptions{
			Handler:    application.BundledAssetFileServer(assets),
			Middleware: securityHeaders,
		},
	})

	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "Termigo",
		Width:            1280,
		Height:           820,
		MinWidth:         920,
		MinHeight:        600,
		URL:              "/",
		BackgroundColour: application.NewRGB(17, 21, 27),
	})

	service.SetDialogHooks(workspace.DialogHooks{
		PickOpenFile: func(title string) (string, error) {
			if title == "" {
				title = "Select local file"
			}
			return app.Dialog.OpenFile().
				SetTitle(title).
				CanChooseFiles(true).
				CanChooseDirectories(false).
				AttachToWindow(window).
				PromptForSingleSelection()
		},
		PickSaveFile: func(title, defaultName string) (string, error) {
			if title == "" {
				title = "Save local file"
			}
			dlg := app.Dialog.SaveFile()
			dlg.SetOptions(&application.SaveFileDialogOptions{
				Title:                title,
				Message:              title,
				Filename:             defaultName,
				CanCreateDirectories: true,
				Window:               window,
			})
			return dlg.PromptForSingleSelection()
		},
	})

	if err := app.Run(); err != nil {
		log.Print(err)
	}
}

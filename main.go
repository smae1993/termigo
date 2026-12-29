package main

import (
 "embed"
 "log"
 "github.com/smae1993/termigo/internal/workspace"
 "github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
 service, err := workspace.Open()
 if err != nil { log.Fatal(err) }
 defer service.Close()
 app := application.New(application.Options{
  Name: "Termigo",
  Description: "Local-first SSH and Docker workspace",
  Services: []application.Service{application.NewService(service)},
  Assets: application.AssetOptions{Handler: application.BundledAssetFileServer(assets)},
 })
 app.Window.NewWithOptions(application.WebviewWindowOptions{Title:"Termigo", Width:1280, Height:800, URL:"/"})
 if err := app.Run(); err != nil { log.Print(err) }
}

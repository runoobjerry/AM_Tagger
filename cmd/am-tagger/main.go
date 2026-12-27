package main

import (
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/egoist/mygo"
	native "github.com/egoist/mygo/ui"

	"am-tagger/internal/applemusic"
	"am-tagger/internal/config"
	"am-tagger/internal/ui"
)

func cleanupStaleDevExecutables() {
	if runtime.GOOS != "windows" || os.Getenv("MYGO_ENV") != "development" {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	dir := filepath.Dir(exe)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	suffix := "-" + filepath.Base(exe)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, ".old-") || len(name) <= len(".old-")+len(suffix) {
			continue
		}
		if !strings.EqualFold(name[len(name)-len(suffix):], suffix) {
			continue
		}
		_ = os.Remove(filepath.Join(dir, name))
	}
}

func main() {
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50)
	}
	cleanupStaleDevExecutables()
	paths, err := config.Directories("")
	if err != nil {
		log.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Dir(paths.Log), 0o700); err != nil {
		log.Fatal(err)
	}
	output, err := os.OpenFile(paths.Log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = output.Close() }()
	logger := log.New(output, "", log.LstdFlags)
	path := paths.Config
	defaults := config.Defaults()
	defaults.UI.Language = ui.MatchLanguage(mygo.App.PreferredLanguages())
	settings, err := config.LoadWithDefaults(path, defaults)
	if err != nil {
		logger.Fatal(err)
	}
	client := applemusic.NewClient(paths.TokenCache)
	mygo.App.SetName("AM Tagger")
	mygo.App.WhenReady(func() {
		version := mygo.App.Version()
		if version == "" || version == "0.0.0" {
			version = "0.1.0-dev"
		}
		var win *mygo.Window
		m := ui.New(settings, path, version, client, func(fn func()) { win.Update(fn) })
		win = mygo.NewWindow(mygo.WindowOptions{
			Title:           "AM Tagger",
			Width:           1280,
			Height:          800,
			MinWidth:        1120,
			MinHeight:       680,
			TitleBarStyle:   mygo.TitleBarHidden,
			TitleBarHeight:  32,
			Vibrancy:        mygo.VibrancySidebar,
			BackgroundColor: "light-dark(#f8f8f8, #000000)",
			Content:         native.View(m.View),
		})
		win.OnClose(func(e *mygo.CloseEvent) {
			if m.Writing.Peek() {
				e.PreventDefault()
				m.Cancel()
			}
		})
		m.VerifySaved()
	})
	if err := mygo.App.Run(); err != nil {
		logger.Fatal(err)
	}
}

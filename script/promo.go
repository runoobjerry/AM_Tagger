//go:build ignore

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo/plugins/render"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"am-tagger/internal/applemusic"
	"am-tagger/internal/config"
	"am-tagger/internal/media"
	app "am-tagger/internal/ui"
)

const (
	outW  = 3840
	outH  = 2160
	scale = 2

	winW = 1480
	winH = 880
)

func main() {
	albumRaw, err := os.ReadFile(filepath.Join("tmp", "promo", "album.json"))
	if err != nil {
		panic(fmt.Errorf("read album.json: %w", err))
	}
	var album applemusic.Album
	if err := json.Unmarshal(albumRaw, &album); err != nil {
		panic(fmt.Errorf("parse album.json: %w", err))
	}
	coverRaw, err := os.ReadFile(filepath.Join("tmp", "promo", "cover.jpg"))
	if err != nil {
		panic(fmt.Errorf("read cover.jpg: %w", err))
	}
	cover, err := ui.DecodeBitmap(coverRaw)
	if err != nil {
		panic(fmt.Errorf("decode cover.jpg: %w", err))
	}

	outDir := "screenshots"
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		panic(err)
	}

	for _, dark := range []bool{false, true} {
		if err := renderTheme(dark, &album, cover, outDir); err != nil {
			panic(err)
		}
	}
}

func sampleFiles(album *applemusic.Album) []media.File {
	const root = `/Music/Low Roar`
	files := make([]media.File, 0, len(album.Tracks))
	for _, tr := range album.Tracks {
		name := fmt.Sprintf("%02d %s.m4a", tr.Number, tr.Title)
		year := ""
		if len(tr.Date) >= 4 {
			year = tr.Date[:4]
		}
		files = append(files, media.File{
			Root:    root,
			Path:    root + "/" + name,
			Checked: true,
			Values: map[string]string{
				"filename":     name,
				"title":        tr.Title,
				"artist":       tr.Artist,
				"album":        album.Name,
				"album_artist": album.Artist,
				"genre":        tr.Genre,
				"year":         year,
				"track":        fmt.Sprintf("%d", tr.Number),
				"track_total":  fmt.Sprintf("%d", tr.Total),
				"disc":         fmt.Sprintf("%d", tr.Disc),
				"disc_total":   fmt.Sprintf("%d", tr.Discs),
			},
		})
	}
	return files
}

func renderTheme(dark bool, album *applemusic.Album, cover *ui.Bitmap, outDir string) error {
	name := config.ThemeLight
	if dark {
		name = config.ThemeDark
	}

	settings := config.Defaults()
	settings.UI.Theme = name
	settings.UI.Language = "zh-CN"
	settings.AppleMusic.Region = "cn"
	settings.AppleMusic.Locale = "zh-Hans-CN"
	settings.Write.Rename = true
	settings.Lyrics.Download = true
	settings.Write.Template = "{track:02d} - {title}"
	for _, k := range config.Columns {
		settings.UI.Columns[k] = false
	}
	for _, k := range []string{"filename", "title", "artist", "album", "genre", "year", "track"} {
		settings.UI.Columns[k] = true
	}

	comp := render.Composition{
		Width:  outW,
		Height: outH,
		Scale:  scale,
		Frames: 30,
		FPS:    30,
		Dark:   dark,
		Locale: "zh-CN",
		View: func(_ render.Frame) {
			client := applemusic.NewClient(filepath.Join("tmp", "promo", "noop-token_cache.json"))
			m := app.New(settings, filepath.Join("tmp", "promo", "noop-config.yaml"), "0.1.0", client, func(fn func()) { fn() })
			m.URL.Set("https://beta.music.apple.com/cn/album/low-roar/905267810")
			m.Album.Set(album)
			m.Cover.Set(cover)
			files := sampleFiles(album)
			m.Files.Set(files)
			m.Selected.Set(files[0].Path)
			m.Preview.Set(true)

			promoBackdrop(dark, m.View)
		},
	}

	pattern := filepath.Join("tmp", "promo", fmt.Sprintf("frame-%s-%%d.png", name))
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	var usedRenderer string
	err := render.Images(ctx, comp, pattern, render.Options{
		From:     29,
		To:       30,
		Renderer: render.Auto,
		Workers:  1,
		Progress: func(p render.Progress) {
			usedRenderer = p.Renderer
		},
	})
	if err != nil {
		return fmt.Errorf("render %s: %w", name, err)
	}

	src := filepath.Join("tmp", "promo", fmt.Sprintf("frame-%s-29.png", name))
	dst := filepath.Join(outDir, fmt.Sprintf("am-tagger-macos-%s-4k.png", name))
	if err := os.Rename(src, dst); err != nil {
		return fmt.Errorf("move %s -> %s: %w", src, dst, err)
	}
	fmt.Printf("Rendered %s (%dx%d, renderer=%s)\n", dst, outW, outH, usedRenderer)
	return nil
}

func promoBackdrop(dark bool, windowContent func()) {
	bgGrad := ui.LinearGradient{
		Angle: 135,
		Oklab: true,
		Stops: []ui.GradientStop{
			{Color: s.Hex("#f2f0ec"), At: 0},
			{Color: s.Hex("#e7eaef"), At: 0.55},
			{Color: s.Hex("#e8dfe2"), At: 1},
		},
	}
	glowAccent := ui.RadialGradient{
		Center: ui.Point{X: 0.84, Y: 0.82},
		Radius: 720,
		Stops: []ui.GradientStop{
			{Color: s.Hex("#fa243c").Alpha(0.11), At: 0},
			{Color: s.Hex("#fa243c").Alpha(0), At: 1},
		},
	}
	glowWarm := ui.RadialGradient{
		Center: ui.Point{X: 0.16, Y: 0.14},
		Radius: 680,
		Stops: []ui.GradientStop{
			{Color: s.Hex("#ffffff").Alpha(0.72), At: 0},
			{Color: s.Hex("#ffffff").Alpha(0), At: 1},
		},
	}
	glowCool := ui.RadialGradient{
		Center: ui.Point{X: 0.82, Y: 0.12},
		Radius: 580,
		Stops: []ui.GradientStop{
			{Color: s.Hex("#6d83a3").Alpha(0.10), At: 0},
			{Color: s.Hex("#6d83a3").Alpha(0), At: 1},
		},
	}
	frameBorder := s.RGBA(15, 23, 42, 0.10)
	frameShadow := []s.BoxShadow{
		{Y: 4, Blur: 12, Color: s.RGBA(15, 23, 42, 0.06)},
		{Y: 22, Blur: 52, Color: s.RGBA(15, 23, 42, 0.13)},
		{Y: 50, Blur: 110, Color: s.RGBA(15, 23, 42, 0.14)},
	}
	windowBg := s.Hex("#f8f8f8")

	if dark {
		bgGrad = ui.LinearGradient{
			Angle: 135,
			Oklab: true,
			Stops: []ui.GradientStop{
				{Color: s.Hex("#0e1015"), At: 0},
				{Color: s.Hex("#151319"), At: 0.55},
				{Color: s.Hex("#1d0f15"), At: 1},
			},
		}
		glowAccent = ui.RadialGradient{
			Center: ui.Point{X: 0.84, Y: 0.82},
			Radius: 760,
			Stops: []ui.GradientStop{
				{Color: s.Hex("#fa243c").Alpha(0.22), At: 0},
				{Color: s.Hex("#fa243c").Alpha(0), At: 1},
			},
		}
		glowWarm = ui.RadialGradient{
			Center: ui.Point{X: 0.15, Y: 0.80},
			Radius: 640,
			Stops: []ui.GradientStop{
				{Color: s.Hex("#b85c3a").Alpha(0.13), At: 0},
				{Color: s.Hex("#b85c3a").Alpha(0), At: 1},
			},
		}
		glowCool = ui.RadialGradient{
			Center: ui.Point{X: 0.18, Y: 0.14},
			Radius: 620,
			Stops: []ui.GradientStop{
				{Color: s.Hex("#587096").Alpha(0.16), At: 0},
				{Color: s.Hex("#587096").Alpha(0), At: 1},
			},
		}
		frameBorder = s.RGBA(255, 255, 255, 0.14)
		frameShadow = []s.BoxShadow{
			{Y: 6, Blur: 16, Color: s.RGBA(0, 0, 0, 0.48)},
			{Y: 28, Blur: 68, Color: s.RGBA(0, 0, 0, 0.62)},
			{Y: 56, Blur: 128, Color: s.RGBA(0, 0, 0, 0.72)},
		}
		windowBg = s.Hex("#000000")
	}

	ui.Box().Style(
		s.Width(s.Fill), s.Height(s.Fill),
		ui.GradientFill(bgGrad),
		s.Align(s.Center), s.Justify(s.Center),
	).Children(func() {
		// Ambient studio glow layers
		ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Left(0), ui.GradientFill(glowWarm))
		ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Left(0), ui.GradientFill(glowCool))
		ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Left(0), ui.GradientFill(glowAccent))

		// Floating shadow shell + clipped app window
		ui.Box().Style(
			s.Width(winW), s.Height(winH),
			s.Radius(16),
			s.Background(windowBg),
			s.Shadow(frameShadow),
		).Children(func() {
			ui.Box().Style(
				s.Width(s.Fill), s.Height(s.Fill),
				s.Radius(16),
				s.Overflow(s.Clip),
				s.Background(windowBg),
			).Children(func() {
				windowContent()
				macOSTitleBar(dark, windowBg)
			})

			// Crisp hairline frame rim painted above the clipped content
			ui.Box().Style(
				s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Left(0),
				s.Radius(16),
				s.BorderWidth(1),
				s.BorderColor(frameBorder),
			)
		})
	})
}

func macOSTitleBar(dark bool, bg s.Color) {
	titleColor := s.Hex("#1f1f1f")
	type light struct {
		fill   s.Color
		border s.Color
	}
	lights := []light{
		{fill: s.Hex("#ff5f57"), border: s.Hex("#e0443e").Alpha(0.75)},
		{fill: s.Hex("#febc2e"), border: s.Hex("#d89e24").Alpha(0.75)},
		{fill: s.Hex("#28c840"), border: s.Hex("#1aab29").Alpha(0.75)},
	}
	if dark {
		titleColor = s.Hex("#e6e6e6")
		lights = []light{
			{fill: s.Hex("#ff5f57"), border: s.RGBA(255, 255, 255, 0.14)},
			{fill: s.Hex("#febc2e"), border: s.RGBA(255, 255, 255, 0.14)},
			{fill: s.Hex("#28c840"), border: s.RGBA(255, 255, 255, 0.14)},
		}
	}

	ui.Row().Style(
		s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0),
		s.Height(32),
		s.Background(bg),
		s.Align(s.Center), s.Justify(s.Center),
	).Children(func() {
		ui.Row().Style(
			s.Position(s.Absolute), s.Left(14),
			s.Height(s.Fill),
			s.Align(s.Center),
			s.Gap(8),
		).Children(func() {
			for _, l := range lights {
				ui.Box().Style(
					s.Size(12),
					s.Radius(6),
					s.Background(l.fill),
					s.BorderWidth(0.5),
					s.BorderColor(l.border),
				)
			}
		})
		ui.Text("AM Tagger").Style(
			s.FontSize(14),
			s.FontWeight(500),
			s.TextColor(titleColor),
			s.SingleLine(true),
		)
	})
}

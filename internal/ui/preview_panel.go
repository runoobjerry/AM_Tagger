package ui

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"am-tagger/internal/config"
	"am-tagger/internal/media"
	"am-tagger/internal/ui/lucide"
)

func (m *Model) toggleText(value bool) string {
	if value {
		return m.tr("on")
	}
	return m.tr("off")
}

func (m *Model) preview() {
	tab := ui.NewSignal(0)
	ui.Column().Style(card, s.Width(340), s.NoShrink(true), s.Height(s.Fill)).Children(func() {
		ui.Row().Style(row, s.Width(s.Fill)).Children(func() {
			ui.Text(m.tr("preview")).Style(grow, textEllipsis, textTitle)
			tool(m.tr("close"), lucide.X(), func() { m.Preview.Set(false) })
		})
		name := func() string { return m.Filename(false) }
		ui.Show(func() bool { return name() != "" }, func() {
			ui.Row().Style(row, s.Width(s.Fill), s.Background(fillTertiary), s.Padding(10), s.Radius(8)).Children(func() {
				ui.Text(m.tr("filename")).Style(s.Width(88), textCaption, toneSecondary)
				ui.Text(name).Style(grow, textEllipsis).Tooltip(name)
			})
		})
		segmented(tab, true, m.tr("metadata"), m.tr("lyricPreview"))
		ui.Dynamic(func() {
			slot := m.Current()
			if slot.Track == nil {
				key := "waiting"
				switch {
				case m.Album.Get() == nil:
					key = "needAlbum"
				case len(m.Files.Get()) == 0:
					key = "needFiles"
				case slot.File.Path != "":
					key = "unmatched"
				}
				ui.Column().Style(grow, s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(12)).Children(func() {
					ui.Icon(lucide.Disc3()).Style(s.Size(44), toneSecondary, s.Opacity(0.55))
					ui.Text(m.tr(key)).Style(textCaption, toneSecondary, s.MaxWidth(245), s.TextAlign(s.Center), s.LineHeight(1.5))
				})
				return
			}
			a := m.Album.Get()
			img := m.Cover.Get()
			lyrics := tab.Get() == 1
			ui.ScrollView().Style(grow, s.Width(s.Fill), s.Gap(6)).Children(func() {
				if lyrics {
					ui.Text(func() string {
						text := slot.Track.Lyrics.Render(m.Format.Get(), m.Precision.Get())
						if text == "" {
							return m.tr("noLyrics")
						}
						return text
					}).Style(s.Width(s.Fill), s.LineHeight(1.65), s.Padding(12), s.Background(fillTertiary), s.Radius(10))
					return
				}
				ui.Text(m.tr("general")).Style(textCaption, textStrong, toneSecondary, s.PaddingY(4))
				values := media.Values(a, slot.Track)
				entry := func(label, value, key string) {
					disabled := func() bool { return !m.Fields[key].Get() }
					ui.Row().Style(row, s.Width(s.Fill), s.Background(fillTertiary), s.Padding(10), s.Radius(8), s.When(disabled, s.Opacity(0.45))).Children(func() {
						ui.Text(label).Style(s.Width(88), textCaption, toneSecondary)
						if value == "" {
							value = "—"
						}
						ui.Text(value).Style(grow)
						if key == "cover" && img != nil {
							ui.Image(img).Style(s.Size(68), s.Radius(8)).OnClick(func() { m.Dialog.Set("cover") })
						}
					})
				}
				resolution := "—"
				if a.Artwork.Width > 0 && a.Artwork.Height > 0 {
					resolution = fmt.Sprintf("%d × %d", a.Artwork.Width, a.Artwork.Height)
				}
				entry(m.tr("cover"), resolution, "cover")
				for _, key := range config.Fields {
					if v, ok := values[key]; ok && key != "lyrics" {
						entry(m.tr(key), v, key)
					}
				}
				if len(slot.Track.Credits)+len(slot.Track.Lyrics.Writers) > 0 {
					ui.Text(m.tr("credits")).Style(textCaption, textStrong, toneSecondary, s.Padding(10, 0, 4, 0))
				}
				for _, role := range slices.Sorted(maps.Keys(slot.Track.Credits)) {
					entry(role, strings.Join(slot.Track.Credits[role], ", "), "credits")
				}
				if len(slot.Track.Lyrics.Writers) > 0 {
					entry(m.tr("lyricist"), strings.Join(slot.Track.Lyrics.Writers, ", "), "credits")
				}
			})
		})
	})
}

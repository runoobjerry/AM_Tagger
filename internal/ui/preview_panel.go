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
	"am-tagger/internal/ui/kit"
	"am-tagger/internal/ui/lucide"
)

type previewMode uint8

const (
	previewEmpty previewMode = iota
	previewMetadata
	previewLyrics
)

//nolint:gocyclo,funlen // declarative MyGo view mounts derived preview signals in a single pass
func (m *Model) preview() {
	tab := ui.NewSignal(0)
	previewFmt := ui.NewSignal(config.LyricsFormatLRC)
	current := ui.NewMemoFunc(func() media.Slot {
		return m.Current()
	}, func(a, b media.Slot) bool {
		return a.File.Path == b.File.Path && a.Track == b.Track
	})
	mode := func() previewMode {
		if current.Get().Track == nil {
			return previewEmpty
		}
		if tab.Get() == 1 {
			return previewLyrics
		}
		return previewMetadata
	}

	ui.Column().Style(kit.Card, s.Width(340), s.NoShrink(true), s.Height(s.Fill)).Children(func() {
		ui.Row().Style(kit.Row, s.Width(s.Fill)).Children(func() {
			ui.Text(m.tr("preview.title")).Style(kit.Grow, kit.TextEllipsis, kit.TextTitle)
			kit.IconButton(m.tr("common.close"), lucide.X(), func() { m.Preview.Set(false) })
		})
		name := func() string { return m.Filename(false) }
		ui.Show(func() bool { return name() != "" }, func() {
			ui.Row().Style(kit.Row, s.Width(s.Fill), s.Background(kit.FillTertiary), s.Padding(10), s.Radius(kit.Radius)).Children(func() {
				ui.Text(m.tr("field.filename")).Style(s.Width(88), kit.TextCaption, kit.ToneSecondary)
				ui.Text(name).Style(kit.Grow, kit.TextEllipsis).Tooltip(name)
			})
		})
		kit.Segmented(tab, true, []int{0, 1}, func(v int) string {
			if v == 1 {
				return m.tr("preview.lyrics")
			}
			return m.tr("preview.metadata")
		})
		ui.DynamicOn(mode, func(pm previewMode) {
			if pm == previewEmpty {
				kit.Empty(lucide.Disc3(), "", func() string {
					slot := current.Get()
					key := "preview.waiting"
					switch {
					case m.Album.Get() == nil:
						key = "preview.needAlbum"
					case len(m.Files.Get()) == 0:
						key = "preview.needFiles"
					case slot.File.Path != "":
						key = "preview.unmatched"
					}
					return m.tr(key)
				})
				return
			}
			ui.ScrollView().Style(kit.Grow, s.Width(s.Fill), s.Gap(6)).Children(func() {
				if pm == previewLyrics {
					ui.Show(func() bool { return m.Format.Get() == config.LyricsFormatBoth }, func() {
						kit.Segmented(previewFmt, true, []string{config.LyricsFormatLRC, config.LyricsFormatTTML}, func(v string) string {
							return m.tr("lyrics.format." + v)
						})
					})
					ui.Text(func() string {
						slot := current.Get()
						if slot.Track == nil {
							return ""
						}
						format := m.Format.Get()
						if format == config.LyricsFormatBoth {
							format = previewFmt.Get()
						}
						opts := media.LyricsRenderOptions(config.LyricsSettings{
							Format:   m.Format.Get(),
							Syllable: m.LyricsSyllable.Get(),
							Locale:   config.ResolveLyricsLocale(m.LyricsLocale.Get(), m.Locale.Get()),
							Extra:    m.LyricsExtra.Get(),
							Replace:  m.LyricsReplace.Get(),
						}, format)
						text := slot.Track.Lyrics.Render(opts)
						if text == "" {
							return m.tr("preview.noLyrics")
						}
						return text
					}).Style(s.Width(s.Fill), s.LineHeight(1.65), s.Padding(12), s.Background(kit.FillTertiary), s.Radius(kit.Radius))
					return
				}

				values := ui.NewMemoFunc(func() map[string]string {
					a := m.Album.Get()
					slot := current.Get()
					if a == nil || slot.Track == nil {
						return nil
					}
					return media.Values(a, slot.Track)
				}, nil)

				entry := func(label string, value func() string, key string, extra func()) {
					disabled := func() bool { return !m.Fields[key].Get() }
					ui.Row().Style(kit.Row, s.Width(s.Fill), s.Background(kit.FillTertiary), s.Padding(10), s.Radius(kit.Radius), s.When(disabled, s.Opacity(0.45))).Children(func() {
						ui.Text(label).Style(s.Width(88), kit.TextCaption, kit.ToneSecondary)
						ui.Text(func() string {
							if v := value(); v != "" {
								return v
							}
							return "—"
						}).Style(kit.Grow)
						if extra != nil {
							extra()
						}
					})
				}

				ui.Text(m.tr("preview.general")).Style(kit.TextCaption, kit.TextStrong, kit.ToneSecondary, s.PaddingY(4))
				entry(m.tr("field.cover"), func() string {
					a := m.Album.Get()
					if a != nil && a.Artwork.Width > 0 && a.Artwork.Height > 0 {
						return fmt.Sprintf("%d × %d", a.Artwork.Width, a.Artwork.Height)
					}
					return ""
				}, config.FieldCover, func() {
					ui.Show(func() bool { return m.Cover.Get() != nil }, func() {
						ui.Image(func() ui.ImageSource { return m.Cover.Get() }).Style(s.Size(68), s.Radius(kit.Radius)).OnClick(func() { m.Dialog.Set(dialogCover) })
					})
				})
				for _, key := range config.Fields {
					if key == config.FieldCover || key == config.FieldLyrics || key == config.FieldCredits || key == config.FieldITunesIDs {
						continue
					}
					fieldVal := ui.NewMemo(func() string {
						v := values.Get()[key]
						if key == config.FieldAdvisory {
							switch v {
							case "1":
								return "Explicit (1)"
							case "2":
								return "Clean (2)"
							}
						}
						return v
					})
					entry(m.tr("field."+key), fieldVal.Get, key, nil)
				}

				ui.Text(m.tr("field.itunes_ids")).Style(kit.TextCaption, kit.TextStrong, kit.ToneSecondary, s.Padding(10, 0, 4, 0))
				entry(m.tr("field.itunes_album_id"), func() string {
					if a := m.Album.Get(); a != nil {
						return a.ID
					}
					return ""
				}, config.FieldITunesIDs, nil)
				entry(m.tr("field.itunes_catalog_id"), func() string {
					if tr := current.Get().Track; tr != nil {
						return tr.ID
					}
					return ""
				}, config.FieldITunesIDs, nil)
				entry(m.tr("field.itunes_artist_id"), func() string {
					if tr := current.Get().Track; tr != nil {
						return tr.ArtistID
					}
					return ""
				}, config.FieldITunesIDs, nil)

				creditsMap := ui.NewMemoFunc(func() map[string]string {
					slot := current.Get()
					if slot.Track == nil {
						return nil
					}
					out := make(map[string]string, len(slot.Track.Credits))
					for role, people := range slot.Track.Credits {
						out[role] = strings.Join(people, ", ")
					}
					return out
				}, nil)
				creditKeys := ui.NewMemoFunc(func() []string {
					slot := current.Get()
					if slot.Track == nil {
						return nil
					}
					return slices.Sorted(maps.Keys(slot.Track.Credits))
				}, slices.Equal)

				ui.Show(func() bool { return len(creditKeys.Get()) > 0 }, func() {
					ui.Text(m.tr("field.credits")).Style(kit.TextCaption, kit.TextStrong, kit.ToneSecondary, s.Padding(10, 0, 4, 0))
				})
				ui.For(creditKeys, func(k string) string { return k }, func(roleKey string) {
					val := ui.NewMemo(func() string {
						return creditsMap.Get()[roleKey]
					})
					entry(roleKey, val.Get, config.FieldCredits, nil)
				})
			})
		})
	})
}

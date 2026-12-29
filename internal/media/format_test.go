package media

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"am-tagger/internal/applemusic"
	"am-tagger/internal/config"
)

func TestRegisteredFormatsContract(t *testing.T) {
	formats := SupportedFormats()
	if len(formats) == 0 {
		t.Fatal("expected at least one registered format")
	}
	// Mutating the returned slice must not affect the internal registry.
	formats[0].Extensions[0] = "corrupted"
	if !supported("track.m4a") || !supported("track.flac") || supported("track.wav") {
		t.Fatal("format registry lookup corrupted or inconsistent")
	}

	for _, f := range SupportedFormats() {
		for _, ext := range f.Extensions {
			t.Run(f.Name+"_"+ext, func(t *testing.T) {
				raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "silence."+ext))
				must(t, err)
				dir, err := filepath.EvalSymlinks(t.TempDir())
				must(t, err)
				p := filepath.Join(dir, "sample."+ext)
				must(t, os.WriteFile(p, raw, 0o644))

				files, err := Scan([]string{dir})
				must(t, err)
				if len(files) != 1 || files[0].Values[config.ColumnFormat] != f.Name {
					t.Fatalf("unexpected scan result: %+v", files)
				}

				s := config.Defaults()
				s.Lyrics.Locale = s.EffectiveLyricsLocale()
				album := &applemusic.Album{
					Name:      "Contract Album",
					Artist:    "Alpha & Beta",
					Label:     "Contract Label",
					UPC:       "0012345678901",
					Copyright: "2026 Test",
					Date:      "2026-05-01",
					Tracks: []applemusic.Track{{
						Title:    "First Track",
						Artist:   "Alpha, Beta",
						Composer: "Gamma & Delta",
						Genre:    "Electronic",
						Number:   2,
						Total:    10,
						Disc:     1,
						Discs:    2,
						ISRC:     "USXX12600002",
						Credits:  map[string][]string{"Producer": {"P1"}, "Title": {"RoleAlias"}},
					}},
				}

				// 1) Full write & rescan round-trip.
				b := Batch{Files: files, Album: album, Options: s.Write, Lyrics: s.Lyrics}
				rep := b.Write(t.Context(), nil)
				if rep.Success != 1 || rep.Failed != 0 {
					t.Fatalf("full write failed: %+v", rep)
				}
				refreshed := b.Refresh(rep)
				got := refreshed[0].Values
				want := map[string]string{
					config.FieldTitle:       "First Track",
					config.FieldArtist:      "Alpha, Beta",
					config.FieldAlbum:       "Contract Album",
					config.FieldAlbumArtist: "Alpha, Beta",
					config.FieldGenre:       "Electronic",
					config.ColumnYear:       "2026",
					config.FieldTrack:       "2",
					config.ColumnTrackTotal: "10",
					config.FieldDisc:        "1",
					config.ColumnDiscTotal:  "2",
					config.FieldUPC:         "0012345678901",
				}
				for k, w := range want {
					if got[k] != w {
						t.Fatalf("field %s = %q, want %q", k, got[k], w)
					}
				}
				rawTags := readTagsForTest(t, p)
				if !slices.Equal(rawTags["PRODUCER"], []string{"P1"}) || !slices.Equal(rawTags["CREDIT TITLE"], []string{"RoleAlias"}) {
					t.Fatalf("unexpected credits tags: %+v", rawTags)
				}

				// 2) Partial update must preserve unchecked fields.
				partial := s.Write
				partial.Fields = map[string]bool{config.FieldTitle: true}
				album.Tracks[0].Title = "Updated Title"
				b2 := Batch{Files: refreshed, Album: album, Options: partial, Lyrics: s.Lyrics}
				rep2 := b2.Write(t.Context(), nil)
				if rep2.Success != 1 || rep2.Failed != 0 {
					t.Fatalf("partial write failed: %+v", rep2)
				}
				refreshed2 := b2.Refresh(rep2)
				if refreshed2[0].Values[config.FieldTitle] != "Updated Title" {
					t.Fatalf("title not updated: %+v", refreshed2[0].Values)
				}
				if refreshed2[0].Values[config.FieldUPC] != "0012345678901" || refreshed2[0].Values[config.FieldAlbum] != "Contract Album" {
					t.Fatalf("unchecked fields were clobbered: %+v", refreshed2[0].Values)
				}

				// 3) Clear mode removes unchecked tags.
				clearOpts := s.Write
				clearOpts.Clear = true
				clearOpts.Fields = map[string]bool{config.FieldTitle: true}
				b3 := Batch{Files: refreshed2, Album: album, Options: clearOpts, Lyrics: s.Lyrics}
				rep3 := b3.Write(t.Context(), nil)
				if rep3.Success != 1 || rep3.Failed != 0 {
					t.Fatalf("clear write failed: %+v", rep3)
				}
				refreshed3 := b3.Refresh(rep3)
				if refreshed3[0].Values[config.FieldTitle] != "Updated Title" || refreshed3[0].Values[config.FieldAlbum] != "" || refreshed3[0].Values[config.FieldUPC] != "" {
					t.Fatalf("clear mode failed to remove unchecked tags: %+v", refreshed3[0].Values)
				}
			})
		}
	}
}

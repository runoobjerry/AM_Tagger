package media

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"am-tagger/internal/applemusic"
	"am-tagger/internal/config"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func sample(t *testing.T, files ...string) Batch {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	m4aRaw, err := os.ReadFile("../../testdata/silence.m4a")
	must(t, err)
	flacRaw, err := os.ReadFile("../../testdata/silence.flac")
	must(t, err)
	a := &applemusic.Album{Name: "专辑", Artist: "A & B", Label: "studio", UPC: "123", Copyright: "2026", Date: "2026-03-01"}
	l, err := applemusic.ParseLyrics(`<tt><songwriter>W</songwriter><p begin="2.345">歌</p></tt>`)
	must(t, err)
	for i, f := range files {
		raw := m4aRaw
		if strings.EqualFold(filepath.Ext(f), ".flac") {
			raw = flacRaw
		}
		must(t, os.WriteFile(filepath.Join(dir, f), raw, 0o644))
		a.Tracks = append(a.Tracks, applemusic.Track{Title: "春", Artist: "A, B", Composer: "C & D", Genre: "Pop", Number: i + 1, Total: len(files), Disc: 1, Discs: 1, ISRC: "XX", Lyrics: l, Credits: map[string][]string{"Guitar": {"Jim", "Ada"}, "Lyrics": {"L1"}}})
	}
	fs, err := Scan([]string{dir})
	must(t, err)
	s := config.Defaults()
	s.Lyrics.Locale = s.EffectiveLyricsLocale()
	return Batch{Files: fs, Album: a, Options: s.Write, Lyrics: s.Lyrics}
}

func TestScanMatchSort(t *testing.T) {
	b := sample(t, "10.m4a", "2.m4a", "b.m4a", "b.mp4", "other.wav")
	f := b.Files
	if len(f) != 3 || f[0].Values["filename"] != "2.m4a" {
		t.Fatal(f)
	}
	for _, k := range config.Columns {
		pair := []File{{Values: map[string]string{k: "10"}}, {Values: map[string]string{k: "2"}}}
		Sort(pair, k, false)
		if pair[0].Values[k] != "2" {
			t.Fatal(k)
		}
		Sort(pair, k, true)
		if pair[0].Values[k] != "10" {
			t.Fatal(k)
		}
	}
	f[0].Values["disc"] = "2"
	f[0].Values["track"] = "1"
	f[1].Values["disc"] = "1"
	f[1].Values["track"] = "10"
	Sort(f[:2], "track", false)
	if f[0].Values["track"] != "10" {
		t.Fatal("disc order")
	}
	b.Album.Tracks = b.Album.Tracks[:3]
	b.Album.Tracks[0].Video = true
	f[0].Checked = false
	slots := Match(f, b.Album, false)
	if slots[1].Track.Number != 3 || slots[1].TrackIndex != 2 || slots[2].Track != nil || slots[2].TrackIndex != 0 {
		t.Fatal(slots)
	}
	Move(f, 0, 1)
	slots = Match(f, b.Album, false)
	if slots[1].File.Checked || slots[0].Track.Number != 2 || slots[0].TrackIndex != 1 {
		t.Fatal(slots)
	}
	if r := b.Write(t.Context(), nil); r.Skipped != 2 || r.Success != 1 {
		t.Fatal(r)
	}
}

func TestMatchByTrack(t *testing.T) {
	// Single-disc album: skips videos, missing disc defaults to 1, duplicates claim 1-to-1 even if unchecked.
	single := &applemusic.Album{
		Name: "Single",
		Tracks: []applemusic.Track{
			{Title: "MV", Number: 1, Disc: 1, Discs: 1, Video: true},
			{Title: "T1", Number: 1, Disc: 1, Discs: 1},
			{Title: "T2", Number: 2, Disc: 1, Discs: 1},
		},
	}
	files := []File{
		{Path: "a.m4a", Checked: false, Values: map[string]string{config.FieldTrack: "02", config.FieldDisc: ""}},
		{Path: "b.m4a", Checked: true, Values: map[string]string{config.FieldTrack: "2", config.FieldDisc: "1"}},
		{Path: "c.m4a", Checked: true, Values: map[string]string{config.FieldTrack: "1", config.FieldDisc: "2"}},
		{Path: "d.m4a", Checked: true, Values: map[string]string{config.FieldTrack: "1", config.FieldDisc: ""}},
		{Path: "e.m4a", Checked: true, Values: map[string]string{config.FieldTrack: "", config.FieldDisc: "1"}},
	}
	slots := Match(files, single, true)
	if slots[0].Track == nil || slots[0].Track.Title != "T2" || slots[0].TrackIndex != 2 {
		t.Fatalf("slot 0 mismatch: %+v", slots[0])
	}
	if slots[1].Track != nil || slots[1].TrackIndex != 0 {
		t.Fatalf("duplicate slot 1 should stay unmatched: %+v", slots[1])
	}
	if slots[2].Track != nil || slots[2].TrackIndex != 0 {
		t.Fatalf("wrong disc slot 2 should stay unmatched: %+v", slots[2])
	}
	if slots[3].Track == nil || slots[3].Track.Title != "T1" || slots[3].TrackIndex != 1 {
		t.Fatalf("slot 3 mismatch: %+v", slots[3])
	}
	if slots[4].Track != nil || slots[4].TrackIndex != 0 {
		t.Fatalf("missing track slot 4 should stay unmatched: %+v", slots[4])
	}

	// Multi-disc album: missing disc must not match; matched TrackIndex is continuous across non-video tracks.
	multi := &applemusic.Album{
		Name: "Multi",
		Tracks: []applemusic.Track{
			{Title: "D1T1", Number: 1, Disc: 1, Discs: 2},
			{Title: "D1MV", Number: 2, Disc: 1, Discs: 2, Video: true},
			{Title: "D2T1", Number: 1, Disc: 2, Discs: 2},
		},
	}
	multiFiles := []File{
		{Path: "nodisc.m4a", Checked: true, Values: map[string]string{config.FieldTrack: "1", config.FieldDisc: ""}},
		{Path: "d2t1.m4a", Checked: true, Values: map[string]string{config.FieldTrack: "1", config.FieldDisc: "02"}},
	}
	multiSlots := Match(multiFiles, multi, true)
	if multiSlots[0].Track != nil || multiSlots[0].TrackIndex != 0 {
		t.Fatalf("missing disc in multi-disc album should stay unmatched: %+v", multiSlots[0])
	}
	if multiSlots[1].Track == nil || multiSlots[1].Track.Title != "D2T1" || multiSlots[1].TrackIndex != 2 {
		t.Fatalf("multi-disc slot 1 mismatch: %+v", multiSlots[1])
	}

	// Batch.Write uses Options.MatchByTrack and leaves unmatched files untouched.
	b := sample(t, "first.m4a", "second.m4a")
	b.Options.MatchByTrack = true
	b.Album.Tracks[0].Title = "Track One"
	b.Album.Tracks[1].Title = "Track Two"
	b.Files[0].Values[config.FieldTrack] = "2"
	b.Files[0].Values[config.FieldDisc] = ""
	b.Files[1].Values[config.FieldTrack] = "99"
	b.Files[1].Values[config.FieldDisc] = "1"
	beforeUnmatched, err := os.ReadFile(b.Files[1].Path)
	must(t, err)
	r := b.Write(t.Context(), nil)
	if r.Success != 1 || r.Skipped != 1 || r.Failed != 0 {
		t.Fatalf("unexpected write report: %+v", r)
	}
	tags := readTagsForTest(t, b.Files[0].Path)
	if !slices.Equal(tags["TITLE"], []string{"Track Two"}) {
		t.Fatalf("expected Track Two written to first.m4a, got %v", tags["TITLE"])
	}
	afterUnmatched, err := os.ReadFile(b.Files[1].Path)
	must(t, err)
	if !bytes.Equal(beforeUnmatched, afterUnmatched) {
		t.Fatal("unmatched file was modified")
	}
}

func TestRoundTrip(t *testing.T) {
	b := sample(t, "sample.m4a")
	p := b.Files[0].Path
	var coverBuf bytes.Buffer
	must(t, jpeg.Encode(&coverBuf, image.NewRGBA(image.Rect(0, 0, 3, 2)), nil))
	b.Cover = coverBuf.Bytes()
	var err error
	run := func() {
		r := b.Write(t.Context(), nil)
		must(t, r.Items[0].Err)
		b.Files, err = Scan([]string{p})
		must(t, err)
	}
	run()
	tags := readTagsForTest(t, p)
	for k, v := range map[string]string{"TITLE": "春", "ARTIST": "A, B", "COMPOSER": "C, D", "ALBUM": "专辑", "ALBUMARTIST": "A, B", "TRACKNUMBER": "1/1", "DISCNUMBER": "1/1", "DATE": "2026-03-01", "GENRE": "Pop", "UPC": "123", "ISRC": "XX", "LABEL": "studio", "COPYRIGHT": "2026", "GUITAR": "Jim|Ada", "LYRICS": "歌", "LYRICIST": "L1"} {
		if strings.Join(tags[k], "|") != v {
			t.Errorf("%s: %v", k, tags)
		}
	}
	if b.Files[0].Values["year"] != "2026" || b.Files[0].Values["track_total"] != "1" {
		t.Fatal(b.Files)
	}
	raw, err := os.ReadFile(p)
	must(t, err)
	for _, key := range []string{"----", "com.apple.iTunes", "GUITAR"} {
		if !bytes.Contains(raw, []byte(key)) {
			t.Error(key)
		}
	}
	cover, err := os.ReadFile(filepath.Join(filepath.Dir(p), "Cover.jpg"))
	must(t, err)
	if !bytes.Equal(cover, b.Cover) {
		t.Fatal("sidecar cover")
	}
	b.Options.Fields = map[string]bool{"credits": true}
	b.Album.Tracks[0].Credits = map[string][]string{"Guitar": {"J"}, "Artist": {"Z"}}
	b.Album.Tracks[0].Title = "Changed"
	run()
	got := readTagsForTest(t, p)
	if !slices.Equal(got["ARTIST"], tags["ARTIST"]) || !slices.Equal(got["TITLE"], tags["TITLE"]) || !slices.Equal(got["GUITAR"], []string{"J"}) || !slices.Equal(got["CREDIT ARTIST"], []string{"Z"}) {
		t.Fatal(got)
	}
	pics := readM4APicturesForTest(t, p)
	if len(pics) != 1 || !bytes.Equal(pics[0].data, b.Cover) {
		t.Fatal("lost cover")
	}
	b.Options.Clear = true
	run()
	got = readTagsForTest(t, p)
	pics = readM4APicturesForTest(t, p)
	if len(pics) > 0 || got["TITLE"] != nil || got["UPC"] != nil {
		t.Fatal(got)
	}
}

func TestLyricistMapping(t *testing.T) {
	b := sample(t, "no-credit.m4a")
	b.Album.Tracks[0].Credits = map[string][]string{"Guitar": {"Jim"}}
	got := mp4TagsFromUpdate(b.tagUpdate(&b.Album.Tracks[0], nil))
	if !slices.Equal(got["LYRICS"], []string{"歌"}) || len(got["LYRICIST"]) != 0 {
		t.Fatalf("expected lyrics text without lyricist from TTML, got %v", got)
	}

	b.Album.Tracks[0].Credits = map[string][]string{"Lyrics": {"L1, L2"}, "Lyricist": {"L2", "L3"}}
	got = mp4TagsFromUpdate(b.tagUpdate(&b.Album.Tracks[0], nil))
	if !slices.Equal(got["LYRICS"], []string{"歌"}) || !slices.Equal(got["LYRICIST"], []string{"L2", "L3", "L1"}) || len(got["CREDIT LYRICS"]) != 0 || len(got["CREDIT LYRICIST"]) != 0 {
		t.Fatalf("unexpected lyricist mapping: %v", got)
	}
}

func TestNamesAndLyrics(t *testing.T) {
	for _, format := range []string{"lrc", "ttml"} {
		b := sample(t, "song.m4a")
		b.Lyrics.Download = true
		b.Lyrics.Format = format
		b.Options.Rename = format == "lrc"
		s := Match(b.Files, b.Album, false)[0]
		s.Track.Title = "A:/?*"
		n, err := Filename(b.Options.Template, b.Album, s)
		must(t, err)
		if n != "01 - A____.m4a" {
			t.Fatal(n)
		}
		s.Track.Title = ""
		n, err = Filename("{title}", b.Album, s)
		must(t, err)
		if n != "song.m4a" {
			t.Fatal(n)
		}
		s.Track.Title = "CON"
		base := "song"
		if b.Options.Rename {
			base = "_CON"
		}
		b.Options.Template = "{title}"
		p := filepath.Join(s.File.Root, base+"."+format)
		must(t, os.WriteFile(p, []byte("old"), 0o644))
		r := b.Write(t.Context(), nil)
		must(t, r.Items[0].Err)
		data, err := os.ReadFile(p)
		must(t, err)
		if string(data) != s.Track.Lyrics.Render(LyricsRenderOptions(b.Lyrics, "")) {
			t.Fatal(string(data))
		}
		_ = readTagsForTest(t, filepath.Join(s.File.Root, base+".m4a"))
	}
}

func TestLyricsSidecarValidationAndReplacement(t *testing.T) {
	// Untimed TTML skips .ttml sidecar export while still embedding plain LYRICS tag.
	b := sample(t, "plain.m4a")
	plainLyrics, err := applemusic.ParseLyrics(`<tt xmlns:itunes="http://music.apple.com/lyric-ttml-internal" itunes:timing="None"><body><div><p>纯文本歌词</p></div></body></tt>`)
	must(t, err)
	b.Album.Tracks[0].Lyrics = plainLyrics
	b.Lyrics.Download = true
	b.Lyrics.Format = "ttml"
	r := b.Write(t.Context(), nil)
	must(t, r.Items[0].Err)
	if _, err := os.Stat(filepath.Join(b.Files[0].Root, "plain.ttml")); !os.IsNotExist(err) {
		t.Fatalf("expected invalid .ttml sidecar to be skipped, stat err=%v", err)
	}
	tags := readTagsForTest(t, b.Files[0].Path)
	if !slices.Equal(tags["LYRICS"], []string{"纯文本歌词"}) {
		t.Fatalf("expected embedded plain LYRICS, got %v", tags["LYRICS"])
	}

	// Replacement applies to embedded LYRICS while subtitle/transliteration stay external-only.
	b2 := sample(t, "loc.m4a")
	locLyrics, err := applemusic.ParseLyrics(`<tt xmlns="http://www.w3.org/ns/ttml" xmlns:itunes="http://music.apple.com/lyric-ttml-internal" itunes:timing="Word"><head><metadata><iTunesMetadata xmlns="http://music.apple.com/lyric-ttml-internal"><translations><translation type="subtitle" xml:lang="zh-Hans"><text for="L1">翻译行</text></translation><translation type="replacement" xml:lang="zh-Hans"><text for="L1">简体原文</text></translation></translations></iTunesMetadata></metadata></head><body><div><p begin="1.000" end="2.000" itunes:key="L1"><span begin="1.000" end="2.000">繁體原文</span></p></div></body></tt>`)
	must(t, err)
	b2.Album.Tracks[0].Lyrics = locLyrics
	b2.Lyrics.Download = true
	b2.Lyrics.Format = "lrc"
	b2.Lyrics.Extra = "translation"
	b2.Lyrics.Replace = true
	b2.Lyrics.Locale = "zh-Hans-CN"
	r2 := b2.Write(t.Context(), nil)
	must(t, r2.Items[0].Err)
	tags2 := readTagsForTest(t, b2.Files[0].Path)
	if !slices.Equal(tags2["LYRICS"], []string{"简体原文"}) {
		t.Fatalf("expected replaced embedded LYRICS without translation, got %v", tags2["LYRICS"])
	}
	lrcData, err := os.ReadFile(filepath.Join(b2.Files[0].Root, "loc.lrc"))
	must(t, err)
	if string(lrcData) != "[00:01.000]简体原文\n[00:01.000]翻译行" {
		t.Fatalf("unexpected lrc sidecar: %q", string(lrcData))
	}

	// TTML sidecar applies in-place replacement and filters extra tracks according to LyricsExtra.
	b3 := sample(t, "loc_ttml.m4a")
	ttmlLyrics, err := applemusic.ParseLyrics(`<tt xmlns="http://www.w3.org/ns/ttml" xmlns:itunes="http://music.apple.com/lyric-ttml-internal" itunes:timing="Line" xml:lang="zh-Hant"><head><metadata><iTunesMetadata xmlns="http://music.apple.com/lyric-ttml-internal"><translations><translation type="subtitle" xml:lang="zh-Hans"><text for="L1">翻译行</text></translation><translation type="replacement" xml:lang="zh-Hans"><text for="L1">简体原文</text></translation></translations><transliterations><transliteration xml:lang="zh-Latn-pinyin"><text for="L1">jian ti</text></transliteration></transliterations></iTunesMetadata></metadata></head><body><div><p begin="1.000" end="2.000" itunes:key="L1">繁體原文</p></div></body></tt>`)
	must(t, err)
	b3.Album.Tracks[0].Lyrics = ttmlLyrics
	b3.Lyrics.Download = true
	b3.Lyrics.Format = "ttml"
	b3.Lyrics.Extra = "translation"
	b3.Lyrics.Replace = true
	b3.Lyrics.Locale = "zh-Hans-CN"
	r3 := b3.Write(t.Context(), nil)
	must(t, r3.Items[0].Err)
	ttmlData, err := os.ReadFile(filepath.Join(b3.Files[0].Root, "loc_ttml.ttml"))
	must(t, err)
	gotTTML := string(ttmlData)
	if !strings.Contains(gotTTML, `xml:lang="zh-Hans"`) ||
		!strings.Contains(gotTTML, `<p begin="1.000" end="2.000" itunes:key="L1">简体原文</p>`) ||
		!strings.Contains(gotTTML, `<translation type="subtitle" xml:lang="zh-Hans"><text for="L1">翻译行</text></translation>`) ||
		strings.Contains(gotTTML, `type="replacement"`) ||
		strings.Contains(gotTTML, "<transliterations>") {
		t.Fatalf("unexpected ttml sidecar: %q", gotTTML)
	}

	// Format="both" exports both .lrc and .ttml for valid TTML, and exports only .lrc when TTML is untimed.
	b4 := sample(t, "both.m4a")
	b4.Album.Tracks[0].Lyrics = ttmlLyrics
	b4.Lyrics.Download = true
	b4.Lyrics.Format = "both"
	b4.Lyrics.Extra = "translation"
	b4.Lyrics.Replace = true
	b4.Lyrics.Locale = "zh-Hans-CN"
	r4 := b4.Write(t.Context(), nil)
	must(t, r4.Items[0].Err)
	bothLRC, err := os.ReadFile(filepath.Join(b4.Files[0].Root, "both.lrc"))
	must(t, err)
	bothTTML, err := os.ReadFile(filepath.Join(b4.Files[0].Root, "both.ttml"))
	must(t, err)
	if string(bothLRC) != "[00:01.000]简体原文\n[00:01.000]翻译行" || string(bothTTML) != gotTTML {
		t.Fatalf("unexpected both export:\nlrc=%q\nttml=%q", string(bothLRC), string(bothTTML))
	}

	b5 := sample(t, "both_plain.m4a")
	b5.Album.Tracks[0].Lyrics = plainLyrics
	b5.Lyrics.Download = true
	b5.Lyrics.Format = "both"
	r5 := b5.Write(t.Context(), nil)
	must(t, r5.Items[0].Err)
	plainLRC, err := os.ReadFile(filepath.Join(b5.Files[0].Root, "both_plain.lrc"))
	must(t, err)
	if string(plainLRC) != "纯文本歌词" {
		t.Fatalf("expected plain .lrc in both mode, got %q", string(plainLRC))
	}
	if _, err := os.Stat(filepath.Join(b5.Files[0].Root, "both_plain.ttml")); !os.IsNotExist(err) {
		t.Fatalf("expected invalid .ttml to be skipped in both mode, stat err=%v", err)
	}
}

func TestConflictAndPath(t *testing.T) {
	b := sample(t, "1.m4a", "2.m4a")
	b.Options.Rename = true
	b.Options.Template = "{title}"
	if r := b.Write(t.Context(), nil); r.Failed != 2 {
		t.Fatal(r)
	}
	b.Files = b.Files[:1]
	dest := filepath.Join(b.Files[0].Root, "春.m4a")
	must(t, os.WriteFile(dest, []byte("old"), 0o644))
	if r := b.Write(t.Context(), nil); !errors.Is(r.Items[0].Err, ErrConflict) {
		t.Fatal(r)
	}
	data, err := os.ReadFile(dest)
	must(t, err)
	if string(data) != "old" {
		t.Fatal("overwrite")
	}
	outside := sample(t, "3.m4a").Files[0]
	link := filepath.Join(b.Files[0].Root, "linked")
	if err = os.Symlink(outside.Root, link); err != nil {
		if runtime.GOOS != "windows" {
			t.Fatal(err)
		}
		must(t, exec.CommandContext(t.Context(), "cmd.exe", "/c", "mklink", "/J", link, outside.Root).Run())
	}
	outside.Path = filepath.Join(link, "3.m4a")
	outside.Root = b.Files[0].Root
	b.Files[0] = outside
	if r := b.Write(t.Context(), nil); !errors.Is(r.Items[0].Err, ErrPath) {
		t.Fatal(r)
	}
}

func TestCancelAndContinue(t *testing.T) {
	b := sample(t, "1.m4a", "2.m4a", "3.m4a")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := b.Write(ctx, func(p Progress) {
		if p.Done == 1 {
			cancel()
		}
	})
	if r.Success != 1 || r.Skipped != 2 || r.Items[1].Status != "cancelled" {
		t.Fatal(r)
	}
	tags := readTagsForTest(t, b.Files[0].Path)
	if tags["TITLE"][0] != "春" {
		t.Fatal(tags)
	}
	must(t, os.Remove(b.Files[1].Path))
	r = b.Write(t.Context(), nil)
	if r.Failed != 2 || r.Success != 1 || !errors.Is(r.Items[0].Err, ErrChanged) || !errors.Is(r.Items[1].Err, os.ErrNotExist) {
		t.Fatal(r)
	}
}

func TestReplacedWithSameAttributes(t *testing.T) {
	b := sample(t, "old.m4a")
	f := b.Files[0]
	raw, err := os.ReadFile(f.Path)
	must(t, err)
	must(t, os.Rename(f.Path, f.Path+".bak"))
	must(t, os.WriteFile(f.Path, raw, 0o644))
	must(t, os.Chtimes(f.Path, f.info.ModTime(), f.info.ModTime()))
	r := b.Write(t.Context(), nil)
	if !errors.Is(r.Items[0].Err, ErrChanged) {
		t.Fatal("replaced source accepted", r)
	}
}

func TestLyricsOnly(t *testing.T) {
	b := sample(t, "song.m4a")
	b.Options.Fields = map[string]bool{}
	b.Lyrics.Download = true
	f := b.Files[0]
	r := b.Write(t.Context(), nil)
	must(t, r.Items[0].Err)
	info, err := os.Stat(f.Path)
	must(t, err)
	if !os.SameFile(f.info, info) || !f.info.ModTime().Equal(info.ModTime()) {
		t.Fatal("audio replaced")
	}
	_, err = os.Stat(filepath.Join(f.Root, "song.lrc"))
	must(t, err)
}

func TestTempIdentityAndNoOverwrite(t *testing.T) {
	b := sample(t, "original.m4a")
	f := b.Files[0]
	replacement := filepath.Join(f.Root, "replacement.m4a")
	raw, err := os.ReadFile(f.Path)
	must(t, err)
	must(t, os.WriteFile(replacement, raw, 0o644))
	if err := checkTemp(f.Root, replacement, f.info); !errors.Is(err, ErrChanged) {
		t.Fatal(err)
	}
	b.Options.Rename = true
	b.Lyrics.Download = true
	name := "01 - 春"
	target := filepath.Join(f.Root, name+".m4a")
	lyrics := filepath.Join(f.Root, name+".lrc")
	must(t, os.WriteFile(lyrics, []byte("keep"), 0o644))
	if len(b.Preflight()) != 0 {
		t.Fatal("unexpected conflict")
	}
	r := b.Write(t.Context(), func(p Progress) {
		if p.Done == 0 {
			must(t, os.WriteFile(target, []byte("new target"), 0o644))
		}
	})
	if !errors.Is(r.Items[0].Err, ErrConflict) {
		t.Fatal(r)
	}
	for path, want := range map[string]string{target: "new target", lyrics: "keep", f.Path: string(raw)} {
		data, err := os.ReadFile(path)
		must(t, err)
		if string(data) != want {
			t.Fatal("unexpected change", path)
		}
	}
}

func TestOnlyClear(t *testing.T) {
	b := sample(t, "source.m4a")
	must(t, b.Write(t.Context(), nil).Items[0].Err)
	var err error
	b.Files, err = Scan([]string{b.Files[0].Path})
	must(t, err)
	b.Options.Clear = true
	b.Options.Fields = map[string]bool{}
	must(t, b.Write(t.Context(), nil).Items[0].Err)
	tags := readTagsForTest(t, b.Files[0].Path)
	pics := readM4APicturesForTest(t, b.Files[0].Path)
	if len(tags) != 0 || len(pics) != 0 {
		t.Fatal(tags)
	}
}

func TestScanLocalMatchTags(t *testing.T) {
	b := sample(t, "track.m4a")
	p := b.Files[0].Path
	injectRawIlstItems(t, p, []mp4RawBox{
		{typ: boxTypeFreeform, payload: encodeFreeformBox(mp4ITunesMean, "ITUNESALBUMID", []string{"1440857781"})[8:]},
		{typ: boxTypeFreeform, payload: encodeFreeformBox(mp4ITunesMean, "UPC", []string{"00602557056273"})[8:]},
		{typ: boxTypeAlbArt, payload: encodeDataAtom(mp4DataTypeUTF8, 0, []byte("Album Artist"))},
		{typ: boxTypeAlbum, payload: encodeDataAtom(mp4DataTypeUTF8, 0, []byte("Album Name"))},
	})
	files, err := Scan([]string{p})
	must(t, err)
	if len(files) != 1 {
		t.Fatalf("got %d files", len(files))
	}
	v := files[0].Values
	if v["itunes_album_id"] != "1440857781" || v["upc"] != "00602557056273" || v["album_artist"] != "Album Artist" || v["album"] != "Album Name" {
		t.Fatalf("unexpected scanned values: %+v", v)
	}
}

func TestUnsupportedLyricsFormatReturnsErrFormat(t *testing.T) {
	b := sample(t, "track.m4a")
	b.Lyrics.Download = true
	b.Lyrics.Format = "unknown"
	issues := b.Preflight()
	if len(issues) != 1 || !errors.Is(issues[0].Err, ErrFormat) || errors.Is(issues[0].Err, ErrPath) {
		t.Fatalf("expected ErrFormat from Preflight, got %+v", issues)
	}
	r := b.Write(t.Context(), nil)
	if r.Failed != 1 || !errors.Is(r.Items[0].Err, ErrFormat) {
		t.Fatalf("expected ErrFormat from Write, got %+v", r)
	}
}

func TestBatchRefreshRescansAndClearsMissingIdentity(t *testing.T) {
	b := sample(t, "source.m4a")
	b.Options.Rename = true
	b.Options.Template = "{track:02d} - {title}"
	r := b.Write(t.Context(), nil)
	if r.Success != 1 || !r.Items[0].Published {
		t.Fatalf("unexpected write report: %+v", r)
	}

	refreshed := b.Refresh(r)
	wantPath := filepath.Join(filepath.Dir(b.Files[0].Path), "01 - 春.m4a")
	if len(refreshed) != 1 || refreshed[0].Path != wantPath || !refreshed[0].Checked || refreshed[0].Values["title"] != "春" {
		t.Fatalf("unexpected refreshed file: %+v", refreshed)
	}
	if err := refreshed[0].check(); err != nil {
		t.Fatalf("expected refreshed file identity valid, got %v", err)
	}

	// Simulate published file disappearing before Refresh, then another file appearing at the same path:
	// Refresh must clear stale identity so check() rejects it with ErrChanged.
	must(t, os.Remove(wantPath))
	missing := b.Refresh(r)
	if len(missing) != 1 || missing[0].Path != wantPath || missing[0].Checked {
		t.Fatalf("unexpected missing refresh result: %+v", missing)
	}
	must(t, os.WriteFile(wantPath, []byte("replaced"), 0o644))
	if err := missing[0].check(); !errors.Is(err, ErrChanged) {
		t.Fatalf("expected stale identity cleared (ErrChanged), got %v", err)
	}
}

func TestScanDeduplicatesCaseInsensitivePaths(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		t.Skip("case-insensitive deduplication applies to Windows and macOS")
	}
	b := sample(t, "Track.m4a")
	p := b.Files[0].Path
	alt := filepath.Join(filepath.Dir(p), strings.ToUpper(filepath.Base(p)))
	files, err := Scan([]string{p, alt})
	must(t, err)
	if len(files) != 1 {
		t.Fatalf("expected 1 deduplicated file, got %d: %+v", len(files), files)
	}
}

func TestFLACRoundTrip(t *testing.T) {
	b := sample(t, "sample.flac")
	p := b.Files[0].Path
	b.Album.Tracks[0].Number = 2
	b.Album.Tracks[0].Total = 10
	b.Album.Tracks[0].Disc = 1
	b.Album.Tracks[0].Discs = 2
	var coverBuf bytes.Buffer
	must(t, jpeg.Encode(&coverBuf, image.NewRGBA(image.Rect(0, 0, 3, 2)), nil))
	b.Cover = coverBuf.Bytes()

	r := b.Write(t.Context(), nil)
	must(t, r.Items[0].Err)

	tags := readTagsForTest(t, p)
	for k, v := range map[string]string{
		"TITLE":       "春",
		"ARTIST":      "A|B",
		"COMPOSER":    "C|D",
		"ALBUM":       "专辑",
		"ALBUMARTIST": "A|B",
		"TRACKNUMBER": "2",
		"TRACKTOTAL":  "10",
		"DISCNUMBER":  "1",
		"DISCTOTAL":   "2",
		"DATE":        "2026-03-01",
		"GENRE":       "Pop",
		"BARCODE":     "123",
		"ISRC":        "XX",
		"LABEL":       "studio",
		"COPYRIGHT":   "2026",
		"GUITAR":      "Jim|Ada",
		"LYRICS":      "歌",
		"LYRICIST":    "L1",
	} {
		if strings.Join(tags[k], "|") != v {
			t.Errorf("%s: got %v, want %q", k, tags[k], v)
		}
	}
	if len(tags["UPC"]) != 0 || len(tags["TOTALTRACKS"]) != 0 || len(tags["TOTALDISCS"]) != 0 {
		t.Fatalf("unexpected alias tags written to FLAC: %v", tags)
	}

	pics, _ := readFLACPicturesForTest(t, p)
	if len(pics) != 1 || pics[0].desc != "" || pics[0].mime != "image/jpeg" || pics[0].width != 3 || pics[0].height != 2 || !bytes.Equal(pics[0].data, b.Cover) {
		t.Fatalf("unexpected FLAC image metadata: %+v", pics)
	}

	scanned, err := Scan([]string{p})
	must(t, err)
	v := scanned[0].Values
	if v[config.ColumnFormat] != "FLAC" || v[config.FieldTrack] != "2" || v[config.ColumnTrackTotal] != "10" ||
		v[config.FieldDisc] != "1" || v[config.ColumnDiscTotal] != "2" || v[config.FieldUPC] != "123" || v[config.ColumnYear] != "2026" {
		t.Fatalf("unexpected scanned FLAC values: %+v", v)
	}

	b.Files = scanned
	b.Options.Fields = map[string]bool{}
	b.Options.Clear = true
	b.Cover = nil
	r = b.Write(t.Context(), nil)
	must(t, r.Items[0].Err)
	cleared := readTagsForTest(t, p)
	pics, _ = readFLACPicturesForTest(t, p)
	if len(cleared) != 0 || len(pics) != 0 {
		t.Fatalf("expected cleared FLAC tags and cover, got tags=%v pics=%d", cleared, len(pics))
	}
}

func TestFLACMergeSynonymCleanupAndPreservation(t *testing.T) {
	b := sample(t, "legacy.flac")
	p := b.Files[0].Path
	writeFLACFixture(t, p, map[string][]string{
		"TITLE":       {"Old Title"},
		"YEAR":        {"2020"},
		"TRACKNUMBER": {"1"},
		"TOTALTRACKS": {"9"},
		"DISCNUMBER":  {"1"},
		"TOTALDISCS":  {"4"},
		"UPC":         {"999"},
		"COMMENT":     {"keep me"},
	}, nil)

	scanned, err := Scan([]string{p})
	must(t, err)
	v := scanned[0].Values
	if v[config.ColumnYear] != "2020" || v[config.ColumnTrackTotal] != "9" || v[config.ColumnDiscTotal] != "4" || v[config.FieldUPC] != "999" {
		t.Fatalf("expected legacy FLAC aliases to scan cleanly, got %+v", v)
	}

	b.Files = scanned
	b.Album.Tracks[0].Number = 2
	b.Album.Tracks[0].Total = 12
	b.Album.UPC = "888"
	b.Options.Clear = false
	b.Options.Fields = map[string]bool{
		config.FieldTrack: true,
		config.FieldUPC:   true,
	}
	r := b.Write(t.Context(), nil)
	must(t, r.Items[0].Err)

	got := readTagsForTest(t, p)
	if !slices.Equal(got["TRACKNUMBER"], []string{"2"}) || !slices.Equal(got["TRACKTOTAL"], []string{"12"}) || len(got["TOTALTRACKS"]) != 0 {
		t.Fatalf("expected TRACKTOTAL written and TOTALTRACKS removed, got %v", got)
	}
	if !slices.Equal(got["BARCODE"], []string{"888"}) || len(got["UPC"]) != 0 {
		t.Fatalf("expected BARCODE written and UPC removed, got %v", got)
	}
	if !slices.Equal(got["TOTALDISCS"], []string{"4"}) || !slices.Equal(got["TITLE"], []string{"Old Title"}) || !slices.Equal(got["COMMENT"], []string{"keep me"}) {
		t.Fatalf("unchecked fields must be preserved, got %v", got)
	}
}

func TestFLACCreditsValidationAndReservedKeys(t *testing.T) {
	b := sample(t, "credits.flac")
	b.Album.Tracks[0].Number = 1
	b.Album.Tracks[0].Total = 8
	b.Album.Tracks[0].Credits = map[string][]string{
		"Mixing Engineer":        {"Alice"},
		"作曲":                     {"Bob"},
		"Bad=Key":                {"Carol"},
		"Tilde~Key":              {"Dave"},
		"TrackTotal":             {"Eve"},
		"Barcode":                {"Frank"},
		"Metadata_Block_Picture": {"Grace"},
	}
	b.Options.Fields = map[string]bool{
		config.FieldTrack:   true,
		config.FieldUPC:     true,
		config.FieldCredits: true,
	}
	r := b.Write(t.Context(), nil)
	must(t, r.Items[0].Err)

	got := readTagsForTest(t, b.Files[0].Path)
	if !slices.Equal(got["MIXING ENGINEER"], []string{"Alice"}) {
		t.Fatalf("expected valid space credit key preserved, got %v", got)
	}
	for _, bad := range []string{"作曲", "BAD=KEY", "TILDE~KEY"} {
		if len(got[bad]) != 0 {
			t.Fatalf("expected illegal Vorbis key %q skipped, got %v", bad, got[bad])
		}
	}
	if !slices.Equal(got["TRACKTOTAL"], []string{"8"}) || !slices.Equal(got["CREDIT TRACKTOTAL"], []string{"Eve"}) {
		t.Fatalf("expected TRACKTOTAL collision avoided, got %v", got)
	}
	if !slices.Equal(got["BARCODE"], []string{"123"}) || !slices.Equal(got["CREDIT BARCODE"], []string{"Frank"}) {
		t.Fatalf("expected BARCODE collision avoided, got %v", got)
	}
	if !slices.Equal(got["CREDIT METADATA_BLOCK_PICTURE"], []string{"Grace"}) {
		t.Fatalf("expected METADATA_BLOCK_PICTURE collision avoided, got %v", got)
	}
}

func TestMixedM4AAndFLACDirectory(t *testing.T) {
	b := sample(t, "01.flac", "01.m4a")
	if len(b.Files) != 2 {
		t.Fatalf("expected 2 mixed files scanned, got %d", len(b.Files))
	}
	if b.Files[0].Values[config.ColumnFormat] != "FLAC" || b.Files[1].Values[config.ColumnFormat] != "M4A" {
		t.Fatalf("unexpected formats: %+v", b.Files)
	}

	b.Lyrics.Download = true
	issues := b.Preflight()
	if len(issues) != 2 || !errors.Is(issues[0].Err, ErrConflict) || !errors.Is(issues[1].Err, ErrConflict) {
		t.Fatalf("expected same-stem sidecar lyrics conflict, got %+v", issues)
	}

	b.Lyrics.Download = false
	b.Options.Rename = true
	b.Options.Template = "{track:02d} - {title}"
	r := b.Write(t.Context(), nil)
	if r.Success != 2 || r.Failed != 0 {
		t.Fatalf("expected mixed batch write success, got %+v", r)
	}
	dir := filepath.Dir(b.Files[0].Path)
	flacTags := readTagsForTest(t, filepath.Join(dir, "01 - 春.flac"))
	m4aTags := readTagsForTest(t, filepath.Join(dir, "02 - 春.m4a"))
	if !slices.Equal(flacTags["TRACKNUMBER"], []string{"1"}) || !slices.Equal(flacTags["TRACKTOTAL"], []string{"2"}) || !slices.Equal(flacTags["BARCODE"], []string{"123"}) {
		t.Fatalf("unexpected FLAC tags in mixed batch: %v", flacTags)
	}
	if !slices.Equal(m4aTags["TRACKNUMBER"], []string{"2/2"}) || !slices.Equal(m4aTags["UPC"], []string{"123"}) {
		t.Fatalf("unexpected M4A tags in mixed batch: %v", m4aTags)
	}
}

func TestFLACRejectsID3v2AndTruncated(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	raw, err := os.ReadFile("../../testdata/silence.flac")
	must(t, err)

	// Non-standard FLAC with legacy ID3v2 prefix must be rejected.
	id3Path := filepath.Join(dir, "legacy-id3.flac")
	id3Data := append([]byte("ID3\x03\x00\x00\x00\x00\x00\x00"), raw...)
	must(t, os.WriteFile(id3Path, id3Data, 0o644))
	files, scanErr := Scan([]string{id3Path})
	if len(files) != 0 || !errors.Is(scanErr, ErrInvalidFLAC) {
		t.Fatalf("expected ErrInvalidFLAC for ID3v2-prefixed FLAC, got files=%d err=%v", len(files), scanErr)
	}

	// Truncated FLAC header must be rejected cleanly.
	truncPath := filepath.Join(dir, "truncated.flac")
	must(t, os.WriteFile(truncPath, raw[:12], 0o644))
	if _, err := readFLACTags(truncPath); !errors.Is(err, ErrInvalidFLAC) {
		t.Fatalf("expected ErrInvalidFLAC for truncated FLAC, got %v", err)
	}
}

func TestFLACPreservesAudioFramesAndSecondaryPictures(t *testing.T) {
	b := sample(t, "multi-pic.flac")
	p := b.Files[0].Path

	// Capture original raw audio stream bytes after metadata blocks.
	origRaw, err := os.ReadFile(p)
	must(t, err)
	origReader := bytes.NewReader(origRaw)
	_, err = parseFLACHeader(origReader)
	must(t, err)
	origAudio, err := io.ReadAll(origReader)
	must(t, err)
	if len(origAudio) == 0 {
		t.Fatal("expected non-empty FLAC audio frames")
	}

	var img1, img2, newFront bytes.Buffer
	must(t, jpeg.Encode(&img1, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil))
	must(t, jpeg.Encode(&img2, image.NewRGBA(image.Rect(0, 0, 5, 4)), nil))
	must(t, jpeg.Encode(&newFront, image.NewRGBA(image.Rect(0, 0, 7, 6)), nil))
	writeFLACFixture(t, p, nil, [][]byte{
		encodeTestFLACPictureBlock(pictureTypeFront, "image/jpeg", "old", img1.Bytes()),
		encodeTestFLACPictureBlock(4, "image/jpeg", "back", img2.Bytes()),
	})

	b.Files, err = Scan([]string{p})
	must(t, err)
	b.Cover = newFront.Bytes()
	b.Options.Clear = false
	r := b.Write(t.Context(), nil)
	must(t, r.Items[0].Err)

	// Verify audio frames are byte-for-byte identical.
	afterRaw, err := os.ReadFile(p)
	must(t, err)
	afterReader := bytes.NewReader(afterRaw)
	afterHdr, err := parseFLACHeader(afterReader)
	must(t, err)
	afterAudio, err := io.ReadAll(afterReader)
	must(t, err)
	if !bytes.Equal(origAudio, afterAudio) {
		t.Fatal("FLAC audio frames changed after metadata rewrite")
	}

	// Verify front picture replaced with real dimensions while secondary picture and STREAMINFO are preserved.
	if len(afterHdr.pictures) != 2 {
		t.Fatalf("expected 2 pictures preserved, got %d", len(afterHdr.pictures))
	}
	pics, sampleRate := readFLACPicturesForTest(t, p)
	if len(pics) != 2 || pics[0].desc != "" || pics[0].width != 7 || pics[0].height != 6 || pics[1].desc != "back" || sampleRate != 44100 {
		t.Fatalf("unexpected FLAC binary picture/stream metadata after rewrite: pics=%+v sampleRate=%d", pics, sampleRate)
	}
	if !bytes.Equal(pics[0].data, newFront.Bytes()) || !bytes.Equal(pics[1].data, img2.Bytes()) {
		t.Fatal("FLAC picture replacement/preservation mismatch")
	}
}

func TestFLACRejectsOversizedCoverBlock(t *testing.T) {
	oversized := make([]byte, vorbisMaxBlockSize)
	if _, err := encodeFLACPicture(oversized); err == nil {
		t.Fatal("expected error for FLAC picture exceeding 24-bit block length limit")
	}
}

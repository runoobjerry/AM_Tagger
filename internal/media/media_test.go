package media

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"go.senan.xyz/taglib"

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
	raw, err := os.ReadFile("../../testdata/silence.m4a")
	must(t, err)
	a := &applemusic.Album{Name: "专辑", Artist: "A & B", Label: "studio", UPC: "123", Copyright: "2026", Date: "2026-03-01"}
	l, err := applemusic.ParseLyrics(`<tt><songwriter>W</songwriter><p begin="2.345">歌</p></tt>`)
	must(t, err)
	for i, f := range files {
		must(t, os.WriteFile(filepath.Join(dir, f), raw, 0o644))
		a.Tracks = append(a.Tracks, applemusic.Track{Title: "春", Artist: "A, B", Composer: "C & D", Genre: "Pop", Number: i + 1, Total: len(files), Disc: 1, Discs: 1, ISRC: "XX", Lyrics: l, Credits: map[string][]string{"Guitar": {"Jim", "Ada"}, "Lyrics": {"L1"}}})
	}
	fs, err := Scan([]string{dir})
	must(t, err)
	return Batch{Files: fs, Album: a, Settings: config.Defaults()}
}

func TestScanMatchSort(t *testing.T) {
	b := sample(t, "10.m4a", "2.m4a", "b.mp4", "Cover.mp4", "other.flac")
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
	slots := Match(f, b.Album)
	if slots[1].Track.Number != 3 || slots[2].Track != nil {
		t.Fatal(slots)
	}
	Move(f, 0, 1)
	slots = Match(f, b.Album)
	if slots[1].File.Checked || slots[0].Track.Number != 2 {
		t.Fatal(slots)
	}
	if r := b.Write(t.Context(), nil); r.Skipped != 2 || r.Success != 1 {
		t.Fatal(r)
	}
}

func TestRoundTrip(t *testing.T) {
	b := sample(t, "sample.m4a")
	p := b.Files[0].Path
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/3x2.jpg" {
			t.Error(r.URL)
		}
		if err := jpeg.Encode(w, image.NewRGBA(image.Rect(0, 0, 3, 2)), nil); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	var err error
	b.Cover, err = DownloadCover(t.Context(), applemusic.Artwork{URL: server.URL + "/{w}x{h}.{f}", Width: 3, Height: 2})
	must(t, err)
	run := func() {
		r := b.Write(t.Context(), nil)
		must(t, r.Items[0].Err)
		b.Files, err = Scan([]string{p})
		must(t, err)
	}
	run()
	tags, err := taglib.ReadTags(p)
	must(t, err)
	for k, v := range map[string]string{"TITLE": "春", "ARTIST": "A|B", "COMPOSER": "C|D", "ALBUM": "专辑", "ALBUMARTIST": "A|B", "TRACKNUMBER": "1/1", "DISCNUMBER": "1/1", "DATE": "2026-03-01", "GENRE": "Pop", "UPC": "123", "ISRC": "XX", "LABEL": "studio", "COPYRIGHT": "2026", "GUITAR": "Jim|Ada", "LYRICS": "歌", "LYRICIST": "L1"} {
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
	b.Settings.Fields = map[string]bool{"credits": true}
	b.Album.Tracks[0].Credits = map[string][]string{"Guitar": {"J"}, "Artist": {"Z"}}
	b.Album.Tracks[0].Title = "Changed"
	run()
	got, err := taglib.ReadTags(p)
	must(t, err)
	if !slices.Equal(got["ARTIST"], tags["ARTIST"]) || !slices.Equal(got["TITLE"], tags["TITLE"]) || !slices.Equal(got["GUITAR"], []string{"J"}) {
		t.Fatal(got)
	}
	im, err := taglib.ReadImage(p)
	must(t, err)
	if !bytes.Equal(im, b.Cover) {
		t.Fatal("lost cover")
	}
	b.Settings.Clear = true
	run()
	got, err = taglib.ReadTags(p)
	must(t, err)
	im, err = taglib.ReadImage(p)
	must(t, err)
	if len(im) > 0 || got["TITLE"] != nil || got["UPC"] != nil {
		t.Fatal(got)
	}
}

func TestLyricistMapping(t *testing.T) {
	b := sample(t, "no-credit.m4a")
	b.Album.Tracks[0].Credits = map[string][]string{"Guitar": {"Jim"}}
	got := tagsFor(b.Album, &b.Album.Tracks[0], b.Settings)
	if !slices.Equal(got["LYRICS"], []string{"歌"}) || len(got["LYRICIST"]) != 0 {
		t.Fatalf("expected lyrics text without lyricist from TTML, got %v", got)
	}

	b.Album.Tracks[0].Credits = map[string][]string{"Lyrics": {"L1, L2"}, "Lyricist": {"L2", "L3"}}
	got = tagsFor(b.Album, &b.Album.Tracks[0], b.Settings)
	if !slices.Equal(got["LYRICS"], []string{"歌"}) || !slices.Equal(got["LYRICIST"], []string{"L2", "L3", "L1"}) || len(got["CREDIT LYRICS"]) != 0 || len(got["CREDIT LYRICIST"]) != 0 {
		t.Fatalf("unexpected lyricist mapping: %v", got)
	}
}

func TestNamesAndLyrics(t *testing.T) {
	for _, format := range []string{"lrc", "ttml"} {
		b := sample(t, "song.m4a")
		b.Settings.Download = true
		b.Settings.Format = format
		b.Settings.Rename = format == "lrc"
		s := Match(b.Files, b.Album)[0]
		s.Track.Title = "A:/?*"
		n, err := Filename(b.Settings.Template, b.Album, s)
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
		if b.Settings.Rename {
			base = "_CON"
		}
		b.Settings.Template = "{title}"
		p := filepath.Join(s.File.Root, base+"."+format)
		must(t, os.WriteFile(p, []byte("old"), 0o644))
		r := b.Write(t.Context(), nil)
		must(t, r.Items[0].Err)
		data, err := os.ReadFile(p)
		must(t, err)
		if string(data) != s.Track.Lyrics.Render(lyricsRenderOptions(b.Settings)) {
			t.Fatal(string(data))
		}
		_, err = taglib.ReadTags(filepath.Join(s.File.Root, base+".m4a"))
		must(t, err)
	}
}

func TestLyricsSidecarValidationAndReplacement(t *testing.T) {
	// Untimed TTML skips .ttml sidecar export while still embedding plain LYRICS tag.
	b := sample(t, "plain.m4a")
	plainLyrics, err := applemusic.ParseLyrics(`<tt xmlns:itunes="http://music.apple.com/lyric-ttml-internal" itunes:timing="None"><body><div><p>纯文本歌词</p></div></body></tt>`)
	must(t, err)
	b.Album.Tracks[0].Lyrics = plainLyrics
	b.Settings.Download = true
	b.Settings.Format = "ttml"
	r := b.Write(t.Context(), nil)
	must(t, r.Items[0].Err)
	if _, err := os.Stat(filepath.Join(b.Files[0].Root, "plain.ttml")); !os.IsNotExist(err) {
		t.Fatalf("expected invalid .ttml sidecar to be skipped, stat err=%v", err)
	}
	tags, err := taglib.ReadTags(b.Files[0].Path)
	must(t, err)
	if !slices.Equal(tags["LYRICS"], []string{"纯文本歌词"}) {
		t.Fatalf("expected embedded plain LYRICS, got %v", tags["LYRICS"])
	}

	// Replacement applies to embedded LYRICS while subtitle/transliteration stay external-only.
	b2 := sample(t, "loc.m4a")
	locLyrics, err := applemusic.ParseLyrics(`<tt xmlns="http://www.w3.org/ns/ttml" xmlns:itunes="http://music.apple.com/lyric-ttml-internal" itunes:timing="Word"><head><metadata><iTunesMetadata xmlns="http://music.apple.com/lyric-ttml-internal"><translations><translation type="subtitle" xml:lang="zh-Hans"><text for="L1">翻译行</text></translation><translation type="replacement" xml:lang="zh-Hans"><text for="L1">简体原文</text></translation></translations></iTunesMetadata></metadata></head><body><div><p begin="1.000" end="2.000" itunes:key="L1"><span begin="1.000" end="2.000">繁體原文</span></p></div></body></tt>`)
	must(t, err)
	b2.Album.Tracks[0].Lyrics = locLyrics
	b2.Settings.Download = true
	b2.Settings.Format = "lrc"
	b2.Settings.LyricsExtra = "translation"
	b2.Settings.LyricsReplace = true
	b2.Settings.Locale = "zh-Hans-CN"
	r2 := b2.Write(t.Context(), nil)
	must(t, r2.Items[0].Err)
	tags2, err := taglib.ReadTags(b2.Files[0].Path)
	must(t, err)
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
	b3.Settings.Download = true
	b3.Settings.Format = "ttml"
	b3.Settings.LyricsExtra = "translation"
	b3.Settings.LyricsReplace = true
	b3.Settings.Locale = "zh-Hans-CN"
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
	b4.Settings.Download = true
	b4.Settings.Format = "both"
	b4.Settings.LyricsExtra = "translation"
	b4.Settings.LyricsReplace = true
	b4.Settings.Locale = "zh-Hans-CN"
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
	b5.Settings.Download = true
	b5.Settings.Format = "both"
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
	b.Settings.Rename = true
	b.Settings.Template = "{title}"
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
	tags, err := taglib.ReadTags(b.Files[0].Path)
	must(t, err)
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
	b.Settings.Fields = map[string]bool{}
	b.Settings.Download = true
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
	b.Settings.Rename = true
	b.Settings.Download = true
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
	b := sample(t, "source.mp4")
	must(t, b.Write(t.Context(), nil).Items[0].Err)
	var err error
	b.Files, err = Scan([]string{b.Files[0].Path})
	must(t, err)
	b.Settings.Clear = true
	b.Settings.Fields = map[string]bool{}
	must(t, b.Write(t.Context(), nil).Items[0].Err)
	tags, err := taglib.ReadTags(b.Files[0].Path)
	must(t, err)
	if len(tags) != 0 {
		t.Fatal(tags)
	}
}

func TestDownloadCoverSized(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if err := jpeg.Encode(w, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	tpl := server.URL + "/{w}x{h}.{f}"
	for _, tc := range []struct {
		w, h, maxSide int
		want          string
	}{
		{3000, 3000, 640, "/640x640.jpg"},
		{3000, 2000, 640, "/640x426.jpg"},
		{2000, 3000, 640, "/426x640.jpg"},
		{400, 300, 640, "/400x300.jpg"},
		{3000, 2000, 0, "/3000x2000.jpg"},
	} {
		if _, err := DownloadCoverSized(t.Context(), applemusic.Artwork{URL: tpl, Width: tc.w, Height: tc.h}, tc.maxSide); err != nil {
			t.Fatal(err)
		}
		if got := paths[len(paths)-1]; got != tc.want {
			t.Fatalf("got %s, want %s", got, tc.want)
		}
	}
}

func TestScanLocalMatchTags(t *testing.T) {
	b := sample(t, "track.m4a")
	p := b.Files[0].Path
	must(t, taglib.WriteTags(p, map[string][]string{
		"ITUNESALBUMID": {"1440857781"},
		"UPC":           {"00602557056273"},
		"ALBUMARTIST":   {"Album Artist"},
		"ALBUM":         {"Album Name"},
	}, 0))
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

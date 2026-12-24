package ui

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"am-tagger/internal/applemusic"
	"am-tagger/internal/config"
)

func mounted(t *testing.T) (*Model, *ui.Tester, func()) {
	t.Helper()
	queue := make(chan func())
	m := New(config.Defaults(), filepath.Join(t.TempDir(), "config.yaml"), "0.1.0", applemusic.NewClient(""), func(fn func()) { queue <- fn })
	tt := ui.NewTester(m.View, 1280, 800)
	t.Cleanup(func() {
		defer tt.Close()
		tt.Frame()
		if len(tt.Untracked())+len(tt.StaticEffects())+len(tt.OwnedWrites())+len(tt.StoreWrites()) > 0 {
			t.Errorf("untracked %v static %v owned %v store %v", tt.Untracked(), tt.StaticEffects(), tt.OwnedWrites(), tt.StoreWrites())
		}
	})
	return m, tt, func() {
		select {
		case fn := <-queue:
			fn()
			tt.Frame()
		case <-time.After(10 * time.Second):
			t.Fatal("no UI callback")
		}
	}
}

func tracks(t *testing.T, m *Model, step func()) {
	t.Helper()
	raw, err := os.ReadFile("../../testdata/silence.m4a")
	if err != nil {
		t.Fatal(err)
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"2.m4a", "10.m4a", "1.m4a"} {
		if err = os.WriteFile(filepath.Join(dir, n), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m.Import([]string{dir})
	step()
	m.Album.Set(&applemusic.Album{Tracks: []applemusic.Track{{Title: "A", Number: 1}, {Title: "B", Number: 2}, {Title: "C", Number: 3}}})
}

func TestWorkspace(t *testing.T) {
	m, tt, step := mounted(t)
	tracks(t, m, step)
	m.Sort("track")
	m.Sort("filename")
	m.Sort("filename")
	if !m.Desc.Peek() || m.Files.Peek()[0].Values["filename"] != "10.m4a" {
		t.Fatal("sort")
	}
	m.Move(2, 1)
	m.Check(0, false)
	m.Rename.Set(true)
	m.Template.Set("{title}")
	if m.Filename(false) != "B.m4a" || m.Count() != 2 {
		t.Fatal(m.Filename(false))
	}
	m.Fields["title"].Set(false)
	m.Columns["year"].Set(true)
	tt.Frame()
	if m.snapshot().Fields["title"] || !m.snapshot().Columns["year"] {
		t.Fatal("options")
	}
	m.Preview.Set(false)
	tt.Frame()
	if _, ok := tt.Find(m.tr("open")); !ok {
		t.Fatal("no preview control")
	}
	m.Preview.Set(true)
	for _, key := range []string{"fields", "template", "lyrics", "confirm"} {
		m.Dialog.Set(key)
		tt.Frame()
		m.Dialog.Set("")
		tt.Frame()
	}
}

func TestEditLinkDropsAlbum(t *testing.T) {
	m, tt, step := mounted(t)
	tracks(t, m, step)
	tt.Frame()
	if err := tt.Click(m.tr("url")); err != nil {
		t.Fatal(err)
	}
	tt.Type("https://music.apple.com/us/album/2")
	tt.Frame()
	if m.Count() != 0 || m.Album.Peek() != nil {
		t.Fatal("stale preview")
	}
}

func TestFetch(t *testing.T) {
	m, tt, step := mounted(t)
	for _, tc := range []struct {
		key      string
		download bool
	}{
		{"fetched", false},
		{"fetchedWithLyrics", true},
		{"lyricsError", true},
		{"creditsError", false},
		{"linkError", false},
	} {
		calls := 0
		m.Download.Set(tc.download)
		m.fetch = func(_ context.Context, r applemusic.Request) (*applemusic.Album, error) {
			calls++
			if r.Lyrics != tc.download {
				t.Errorf("%s: got Lyrics=%v, want %v", tc.key, r.Lyrics, tc.download)
			}
			if tc.key == "linkError" {
				return nil, applemusic.ErrLink
			}
			a := &applemusic.Album{ID: "123", Name: "Test", Artist: "Singer"}
			if tc.key == "lyricsError" {
				a.LyricsUnavailable = true
			}
			if tc.key == "creditsError" {
				a.CreditsUnavailable = true
			}
			return a, nil
		}
		m.Fetch()
		m.Fetch()
		tt.Frame()
		if _, ok := tt.Find(m.tr("fetching")); !ok || !m.Fetching.Peek() {
			t.Fatal("fetching")
		}
		step()
		n := m.Notice.Peek()
		if n.Key != tc.key || calls != 1 || m.Fetching.Peek() || tc.key != "linkError" && n.Detail != "123 · Test · Singer" {
			t.Fatal(n)
		}
		if _, ok := tt.Find(m.tr("fetching")); ok {
			t.Fatal("still loading")
		}
	}
}

func TestWrite(t *testing.T) {
	m, tt, step := mounted(t)
	tracks(t, m, step)
	m.RequestWrite()
	tt.Frame()
	if m.Dialog.Peek() != "confirm" {
		t.Fatal("no confirmation")
	}
	m.Confirm(true)
	tt.Frame()
	if !m.Writing.Peek() || m.Dialog.Peek() != "write" {
		t.Fatal("no progress")
	}
	m.Dialog.Set("")
	tt.Frame()
	if m.Dialog.Peek() != "write" {
		t.Fatal("dismissed")
	}
	step()
	m.Cancel()
	for m.Writing.Peek() {
		step()
	}
	if m.Report.Peek().Skipped < 1 {
		t.Fatal("no cancellation")
	}
	if m.Dialog.Peek() != "" {
		t.Fatalf("expected dialog closed on error-free write, got %q", m.Dialog.Peek())
	}
	n := m.Notice.Peek()
	if n == nil || n.Key != "writeDoneSkipped" {
		t.Fatalf("expected writeDoneSkipped toast, got %+v", n)
	}
	if _, ok := tt.Find(m.trf("writeDoneSkipped", n.Args)); !ok {
		t.Fatal("missing writeDoneSkipped toast text")
	}
	m.Album.Set(&applemusic.Album{Tracks: []applemusic.Track{{Title: "A"}, {Title: "B"}, {Title: "C"}}})
	m.RequestWrite()
	if !m.Writing.Peek() {
		t.Fatal("skip confirm")
	}
	for m.Writing.Peek() {
		step()
	}
	if m.Report.Peek().Failed != 0 || m.Report.Peek().Skipped != 0 || m.Report.Peek().Success != 3 {
		t.Fatalf("unexpected all-success report: %+v", m.Report.Peek())
	}
	if m.Dialog.Peek() != "" {
		t.Fatalf("expected dialog closed on all-success write, got %q", m.Dialog.Peek())
	}
	n = m.Notice.Peek()
	if n == nil || n.Key != "writeDone" {
		t.Fatalf("expected writeDone toast, got %+v", n)
	}
	if _, ok := tt.Find(m.trf("writeDone", n.Args)); !ok {
		t.Fatal("missing writeDone toast text")
	}
	removed := filepath.Base(m.Files.Peek()[2].Path)
	kept := filepath.Base(m.Files.Peek()[0].Path)
	if err := os.Remove(m.Files.Peek()[2].Path); err != nil {
		t.Fatal(err)
	}
	m.Album.Set(&applemusic.Album{Tracks: []applemusic.Track{{Title: "A"}, {Title: "B"}, {Title: "C"}}})
	m.RequestWrite()
	for m.Writing.Peek() {
		step()
	}
	if m.Report.Peek().Failed != 1 || m.Report.Peek().Success != 2 || m.Progress.Peek().Done != 3 {
		t.Fatal(m.Report.Peek())
	}
	if m.Dialog.Peek() != "write" {
		t.Fatalf("expected error modal to stay open, got %q", m.Dialog.Peek())
	}
	if _, ok := tt.Find(m.tr("writeErrorTitle")); !ok {
		t.Fatal("no error modal title")
	}
	if _, ok := tt.Find(m.tr("writeErrorDesc")); !ok {
		t.Fatal("no error modal description")
	}
	if _, ok := tt.Find("[" + removed + "]"); !ok {
		t.Fatal("missing failed filename in error modal")
	}
	if _, ok := tt.Find(m.tr("missing")); !ok {
		t.Fatal("missing failure reason in error modal")
	}
	if _, ok := tt.Find("[" + kept + "]"); ok {
		t.Fatal("unexpected succeeded filename in error modal")
	}
}

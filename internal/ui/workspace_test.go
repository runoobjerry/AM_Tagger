package ui

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"am-tagger/internal/applemusic"
)

func TestAlbumLinkSubmit(t *testing.T) {
	m, tt, step := mounted(t)
	const url = "https://music.apple.com/us/album/example/123"
	m.fetch = func(_ context.Context, req applemusic.Request) (*applemusic.Album, error) {
		return &applemusic.Album{ID: "123", Name: req.URL}, nil
	}
	if _, ok := tt.Find(m.tr("needAlbum")); !ok {
		t.Fatal("missing album hint")
	}
	if err := tt.Focus(m.tr("url")); err != nil {
		t.Fatal(err)
	}
	tt.Type(url)
	tt.Key(0, ui.KeyEnter)
	if !m.Fetching.Peek() {
		t.Fatal("Enter did not start a fetch")
	}
	step()
	if a := m.Album.Peek(); a == nil || a.Name != url {
		t.Fatal("submitted link mismatch")
	}
	if _, ok := tt.Find(m.tr("needFiles")); !ok {
		t.Fatal("missing import hint")
	}
}

func TestTableAtMinimumSize(t *testing.T) {
	m, tt, step := mounted(t)
	tt.Resize(1120, 680)
	m.Language.Set("en-US")
	tracks(t, m, step)
	for _, column := range m.Columns {
		column.Set(true)
	}
	tt.Frame()
	tt.Advance(time.Second)
	name, ok := tt.Find(m.tr("filename"))
	if !ok {
		t.Fatal("no filename header")
	}
	tt.Scroll(ui.Point{X: name.X + 5, Y: name.Y + 5}, 2000, 0)
	if err := tt.Click(m.tr("disc_total")); err != nil {
		t.Fatal(err)
	}
	if m.SortKey.Peek() != "disc_total" {
		t.Fatal("last column is not reachable")
	}
	if err := tt.Click(m.tr("close")); err != nil {
		t.Fatal(err)
	}
	if m.Preview.Peek() {
		t.Fatal("preview did not collapse")
	}
	if err := tt.Click(m.tr("open")); err != nil {
		t.Fatal(err)
	}
	if !m.Preview.Peek() {
		t.Fatal("preview did not reopen")
	}
}

func TestPreviewSegments(t *testing.T) {
	m, tt, step := mounted(t)
	tracks(t, m, step)
	tt.Frame()
	if err := tt.Click(m.tr("lyricPreview")); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find(m.tr("noLyrics")); !ok {
		t.Fatal("lyrics panel missing")
	}
	tt.Key(0, ui.KeyLeft)
	if _, ok := tt.Find(m.tr("general")); !ok {
		t.Fatal("left arrow did not restore metadata")
	}
	if _, ok := tt.Find(m.tr("noLyrics")); ok {
		t.Fatal("lyrics panel still visible")
	}
}

func TestWorkspaceControls(t *testing.T) {
	m, tt, step := mounted(t)
	tracks(t, m, step)
	m.Check(0, false)
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click(m.tr("all"))
	if m.Count() != 3 {
		t.Fatal("mixed checkbox did not select all")
	}
	click(m.tr("all"))
	if m.Count() != 0 {
		t.Fatal("select all did not clear")
	}
	click(m.tr("rename"))
	if !m.Rename.Peek() {
		t.Fatal("rename not toggled")
	}
	click("SG")
	tt.Key(0, ui.KeyEnd)
	tt.Key(0, ui.KeyEnter)
	if m.Region.Peek() != "vn" || m.Album.Peek() != nil {
		t.Fatal("region selection did not invalidate preview")
	}
	click("VN")
	tt.Key(0, ui.KeyHome)
	tt.Key(0, ui.KeyEscape)
	if m.Region.Peek() != "vn" {
		t.Fatal("escape changed selection")
	}
}

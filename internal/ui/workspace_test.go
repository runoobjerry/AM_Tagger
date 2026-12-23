package ui

import (
	"context"
	"testing"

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
	click(m.tr("editFields"))
	if m.Dialog.Peek() != "fields" {
		t.Fatal("editFields button did not open fields dialog when count is 0")
	}
	m.Dialog.Set("")
	tt.Frame()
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

func TestClearFilesButton(t *testing.T) {
	m, tt, step := mounted(t)
	tracks(t, m, step)
	m.Sort("filename")
	m.Sort("filename")
	tt.Frame()
	if err := tt.Click(m.tr("clearFiles")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(m.Files.Peek()) != 0 || m.Selected.Peek() != "" || m.SortKey.Peek() != "" || m.Desc.Peek() {
		t.Fatalf("expected cleared file state, got files=%d selected=%q sort=%q desc=%v", len(m.Files.Peek()), m.Selected.Peek(), m.SortKey.Peek(), m.Desc.Peek())
	}
	if m.Album.Peek() == nil {
		t.Fatal("clearing files dropped fetched album")
	}
	if _, ok := tt.Find(m.tr("empty")); !ok {
		t.Fatal("missing empty state after clearing files")
	}
}

func TestEmptyTrackListCentered(t *testing.T) {
	m, tt, _ := mounted(t)
	tt.Frame()
	emptyRect, ok := tt.Find(m.tr("empty"))
	if !ok {
		t.Fatal("missing empty state text")
	}
	headerRect, ok := tt.Find(m.tr("index"))
	if !ok {
		t.Fatal("missing table index header")
	}
	// Table body starts below header (~headerRect.Y + 42) and extends near bottom of 800px window.
	// Empty text should be centered well below the header (not pinned near the top).
	if emptyRect.Y < headerRect.Y+150 {
		t.Fatalf("empty state not vertically centered: empty=%+v header=%+v", emptyRect, headerRect)
	}
	// Table occupies left pane (~900px wide when preview is open); empty text should be horizontally centered (~400-500px).
	centerX := emptyRect.X + emptyRect.W/2
	if centerX < 350 || centerX > 550 {
		t.Fatalf("empty state not horizontally centered: centerX=%.1f empty=%+v", centerX, emptyRect)
	}
}

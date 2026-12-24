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
	if _, ok := tt.Find(m.tr("preview.needAlbum")); !ok {
		t.Fatal("missing album hint")
	}
	if err := tt.Focus(m.tr("toolbar.url")); err != nil {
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
	if _, ok := tt.Find(m.tr("preview.needFiles")); !ok {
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
	click(m.tr("common.all"))
	if m.Count() != 3 {
		t.Fatal("mixed checkbox did not select all")
	}
	click(m.tr("common.all"))
	if m.Count() != 0 {
		t.Fatal("select all did not clear")
	}
	click(m.tr("toolbar.editFields"))
	if m.Dialog.Peek() != "fields" {
		t.Fatal("editFields button did not open fields dialog when count is 0")
	}
	m.Dialog.Set("")
	tt.Frame()
	click(m.tr("toolbar.rename"))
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
	if err := tt.Click(m.tr("files.clear")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(m.Files.Peek()) != 0 || m.Selected.Peek() != "" || m.SortKey.Peek() != "" || m.Desc.Peek() {
		t.Fatalf("expected cleared file state, got files=%d selected=%q sort=%q desc=%v", len(m.Files.Peek()), m.Selected.Peek(), m.SortKey.Peek(), m.Desc.Peek())
	}
	if m.Album.Peek() == nil {
		t.Fatal("clearing files dropped fetched album")
	}
	if _, ok := tt.Find(m.tr("files.empty")); !ok {
		t.Fatal("missing empty state after clearing files")
	}
}

package ui

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"am-tagger/internal/applemusic"
	"am-tagger/internal/config"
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

func TestTemplateUndoPersistence(t *testing.T) {
	m, tt, _ := mounted(t)
	if err := tt.Click(m.tr("toolbar.template")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	initial := config.Defaults().Write.Template
	for _, field := range tt.AccessAll() {
		if field.Role == ui.RoleTextField && !field.Offscreen && field.Value == initial {
			tt.ClickAt(field.Bounds.Center())
			break
		}
	}
	check := func(step, want string) {
		t.Helper()
		tt.Frame()
		saved, err := config.Load(m.path)
		if err != nil {
			t.Fatal(err)
		}
		for _, field := range tt.AccessAll() {
			if field.Role == ui.RoleTextField && field.Focused {
				if field.Value != want || saved.Write.Template != want {
					t.Fatalf("%s: input %q, saved %q, want %q", step, field.Value, saved.Write.Template, want)
				}
				return
			}
		}
		t.Fatalf("%s: template input not focused", step)
	}
	tt.Key(0, ui.KeyEnd)
	tt.Type("X")
	check("edit", initial+"X")
	tt.Key(ui.Cmd, ui.KeyZ)
	check("undo", initial)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	check("redo", initial+"X")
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

func TestFileListRowReorder(t *testing.T) {
	m, tt, step := mounted(t)
	tracks(t, m, step)
	m.Sort(config.ColumnFilename)
	tt.Frame()

	first := m.Files.Peek()[0].Values[config.ColumnFilename]
	last := m.Files.Peek()[2].Values[config.ColumnFilename]
	from, ok := tt.Find(last)
	if !ok {
		t.Fatalf("missing row %q", last)
	}
	to, ok := tt.Find(first)
	if !ok {
		t.Fatalf("missing row %q", first)
	}

	// Whole-row native drag moves the last row above the first row and clears SortKey.
	tt.Drag(from.Center(), ui.Point{X: to.X + 4, Y: to.Y - 6})
	tt.Frame()
	if got := m.Files.Peek()[0].Values[config.ColumnFilename]; got != last {
		t.Fatalf("expected reordered first row %q, got %q", last, got)
	}
	if m.SortKey.Peek() != "" {
		t.Fatalf("reordering rows kept SortKey %q", m.SortKey.Peek())
	}
}

func TestFileListDeleteSelectedRow(t *testing.T) {
	m, tt, step := mounted(t)
	tracks(t, m, step)
	m.Sort(config.ColumnFilename)
	tt.Frame()

	// Files sorted ascending by filename: 1.m4a, 2.m4a, 10.m4a.
	files := m.Files.Peek()
	if len(files) != 3 {
		t.Fatalf("got %d files, want 3", len(files))
	}
	if err := tt.Click(files[1].Values[config.ColumnFilename]); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if m.Selected.Peek() != files[1].Path {
		t.Fatalf("selected = %q, want %q", m.Selected.Peek(), files[1].Path)
	}

	// Writing guard blocks deletion.
	m.Writing.Set(true)
	tt.Key(0, ui.KeyDelete)
	tt.Frame()
	if len(m.Files.Peek()) != 3 {
		t.Fatalf("Delete removed row while writing: got %d files", len(m.Files.Peek()))
	}
	m.Writing.Set(false)

	// Delete middle row -> selects next row (index 1, originally files[2]).
	tt.Key(0, ui.KeyDelete)
	tt.Frame()
	if len(m.Files.Peek()) != 2 || m.Selected.Peek() != files[2].Path {
		t.Fatalf("after Delete: files=%d selected=%q want %q", len(m.Files.Peek()), m.Selected.Peek(), files[2].Path)
	}

	// Backspace on last row -> selects previous row (originally files[0]).
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if len(m.Files.Peek()) != 1 || m.Selected.Peek() != files[0].Path {
		t.Fatalf("after Backspace: files=%d selected=%q want %q", len(m.Files.Peek()), m.Selected.Peek(), files[0].Path)
	}

	// Delete final row -> clears selection and sort state, keeps fetched album.
	tt.Key(0, ui.KeyDelete)
	tt.Frame()
	if len(m.Files.Peek()) != 0 || m.Selected.Peek() != "" || m.SortKey.Peek() != "" || m.Desc.Peek() {
		t.Fatalf("after deleting last row: files=%d selected=%q sort=%q desc=%v", len(m.Files.Peek()), m.Selected.Peek(), m.SortKey.Peek(), m.Desc.Peek())
	}
	if m.Album.Peek() == nil {
		t.Fatal("deleting rows dropped fetched album")
	}
}

func TestMatchByTrackToolbarAndConfirm(t *testing.T) {
	m, tt, step := mounted(t)
	tracks(t, m, step)

	files := m.Files.Peek()
	files[0].Values[config.FieldTrack] = "3"
	files[0].Values[config.FieldDisc] = ""
	files[1].Values[config.FieldTrack] = "99"
	files[1].Values[config.FieldDisc] = "1"
	files[2].Values[config.FieldTrack] = "1"
	files[2].Values[config.FieldDisc] = "1"
	m.Files.Set(files)
	m.Selected.Set(files[1].Path)
	tt.Frame()

	// Default order mode shows list order in confirmation dialog.
	m.RequestWrite()
	tt.Frame()
	if _, ok := tt.Find(m.tr("write.matchMode")); !ok {
		t.Fatal("missing match mode label in confirm dialog")
	}
	if _, ok := tt.Find(m.tr("write.matchMode.order")); !ok {
		t.Fatal("missing order mode value in confirm dialog")
	}
	step()
	m.Dialog.Set("")
	tt.Frame()

	// Clicking toolbar checkbox enables track/disc pairing, persists config, and updates slots immediately.
	if err := tt.Click(m.tr("toolbar.matchByTrack")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !m.MatchByTrack.Peek() {
		t.Fatal("matchByTrack not toggled")
	}
	saved, err := config.Load(m.path)
	if err != nil || !saved.Write.MatchByTrack {
		t.Fatalf("matchByTrack not persisted: err=%v saved=%+v", err, saved.Write)
	}
	if m.Count() != 2 {
		t.Fatalf("expected 2 matched files, got %d", m.Count())
	}
	if _, ok := tt.Find(m.tr("preview.unmatched")); !ok {
		t.Fatal("expected selected unmatched file to show preview.unmatched")
	}
	slots := m.Slots.Get()
	if slots[0].Track == nil || slots[0].Track.Title != "C" || slots[0].TrackIndex != 3 {
		t.Fatalf("unexpected slot 0: %+v", slots[0])
	}
	if slots[1].Track != nil || slots[2].Track == nil || slots[2].Track.Title != "A" || slots[2].TrackIndex != 1 {
		t.Fatalf("unexpected slots 1/2: %+v %+v", slots[1], slots[2])
	}

	m.RequestWrite()
	tt.Frame()
	if _, ok := tt.Find(m.tr("write.matchMode.track")); !ok {
		t.Fatal("missing track/disc mode value in confirm dialog")
	}
	step()
}

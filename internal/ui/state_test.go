package ui

import (
	"bytes"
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
	if m.snapshot().Write.Fields["title"] || !m.snapshot().UI.Columns["year"] {
		t.Fatal("options")
	}
	m.Preview.Set(false)
	tt.Frame()
	if _, ok := tt.Find(m.tr("files.openPreview")); !ok {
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

func TestFetch(t *testing.T) {
	m, tt, step := mounted(t)
	for _, tc := range []struct {
		key      string
		download bool
	}{
		{"toast.fetched", false},
		{"toast.fetchedWithLyrics", true},
		{"toast.lyricsError", true},
		{"toast.creditsError", false},
		{"toast.linkError", false},
	} {
		calls := 0
		m.Download.Set(tc.download)
		m.fetch = func(_ context.Context, r applemusic.Request) (*applemusic.Album, error) {
			calls++
			if r.Lyrics != tc.download {
				t.Errorf("%s: got Lyrics=%v, want %v", tc.key, r.Lyrics, tc.download)
			}
			if tc.key == "toast.linkError" {
				return nil, applemusic.ErrLink
			}
			a := &applemusic.Album{ID: "123", Name: "Test", Artist: "Singer"}
			if tc.key == "toast.lyricsError" {
				a.LyricsUnavailable = true
			}
			if tc.key == "toast.creditsError" {
				a.CreditsUnavailable = true
			}
			return a, nil
		}
		m.Fetch()
		m.Fetch()
		tt.Frame()
		if _, ok := tt.Find(m.tr("toolbar.fetching")); !ok || !m.Fetching.Peek() {
			t.Fatal("fetching")
		}
		step()
		n := m.Notice.Peek()
		if n.Key != tc.key || calls != 1 || m.Fetching.Peek() || tc.key != "toast.linkError" && n.Detail != "123 · Test · Singer" {
			t.Fatal(n)
		}
		if _, ok := tt.Find(m.tr("toolbar.fetching")); ok {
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
	if n == nil || n.Key != "toast.writeDoneSkipped" {
		t.Fatalf("expected toast.writeDoneSkipped toast, got %+v", n)
	}
	if _, ok := tt.Find(m.trf("toast.writeDoneSkipped", n.Args)); !ok {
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
	if n == nil || n.Key != "toast.writeDone" {
		t.Fatalf("expected toast.writeDone toast, got %+v", n)
	}
	if _, ok := tt.Find(m.trf("toast.writeDone", n.Args)); !ok {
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
	if _, ok := tt.Find(m.tr("write.errorTitle")); !ok {
		t.Fatal("no error modal title")
	}
	if _, ok := tt.Find(m.tr("write.errorDesc")); !ok {
		t.Fatal("no error modal description")
	}
	if _, ok := tt.Find("[" + removed + "]"); !ok {
		t.Fatal("missing failed filename in error modal")
	}
	if _, ok := tt.Find(m.tr("error.missing")); !ok {
		t.Fatal("missing failure reason in error modal")
	}
	if _, ok := tt.Find("[" + kept + "]"); ok {
		t.Fatal("unexpected succeeded filename in error modal")
	}
}

func TestMatchLocal(t *testing.T) {
	m, tt, step := mounted(t)
	tracks(t, m, step)
	files := m.Files.Peek()
	files[0].Values["itunes_album_id"] = "111"
	files[1].Values["upc"] = "00602445868162"
	files[1].Values["album_artist"] = "Selected Artist"
	files[1].Values["artist"] = "Track Artist"
	files[1].Values["album"] = "Selected Album"
	m.Files.Set(files)
	m.Selected.Set(files[1].Path)
	tt.Frame()

	var gotQuery applemusic.MatchQuery
	m.match = func(_ context.Context, _ applemusic.Request, q applemusic.MatchQuery) (*applemusic.Album, error) {
		gotQuery = q
		return &applemusic.Album{ID: "987654", Name: "Selected Album", Artist: "Selected Artist"}, nil
	}
	if err := tt.Click(m.tr("toolbar.matchLocal")); err != nil {
		t.Fatal(err)
	}
	if !m.Fetching.Peek() {
		t.Fatal("matchLocal did not start fetching")
	}
	step()
	if gotQuery.AlbumID != "" || gotQuery.UPC != "00602445868162" || gotQuery.Artist != "Selected Artist" || gotQuery.Album != "Selected Album" || gotQuery.TrackCount != 3 {
		t.Fatalf("unexpected match query: %+v", gotQuery)
	}
	if m.URL.Peek() != "987654" {
		t.Fatalf("expected URL auto-filled with 987654, got %q", m.URL.Peek())
	}
	if m.Album.Peek() == nil || m.Album.Peek().ID != "987654" {
		t.Fatalf("unexpected album: %+v", m.Album.Peek())
	}

	m.match = func(_ context.Context, _ applemusic.Request, _ applemusic.MatchQuery) (*applemusic.Album, error) {
		return nil, applemusic.ErrMatchNotFound
	}
	m.MatchLocal()
	step()
	if n := m.Notice.Peek(); n == nil || n.Key != "toast.matchError" {
		t.Fatalf("expected toast.matchError, got %+v", n)
	}
}

func TestWriteCoverDownloadBlocksWrite(t *testing.T) {
	m, tt, step := mounted(t)
	tracks(t, m, step)
	album := &applemusic.Album{
		ID:      "100",
		Name:    "Album",
		Artwork: applemusic.Artwork{URL: "https://example.invalid/{w}x{h}.{f}", Width: 1000, Height: 1000},
		Tracks:  []applemusic.Track{{Title: "A"}, {Title: "B"}, {Title: "C"}},
	}
	m.Album.Set(album)
	firstPath := m.Files.Peek()[0].Path
	before, err := os.ReadFile(firstPath)
	if err != nil {
		t.Fatal(err)
	}

	m.cover = func(_ context.Context, _ applemusic.Artwork, maxSide int) ([]byte, error) {
		if maxSide != 0 {
			t.Errorf("expected full-size cover request (maxSide=0), got %d", maxSide)
		}
		return nil, applemusic.ErrCover
	}
	m.Confirm(false)
	for m.Writing.Peek() {
		step()
	}
	if m.Dialog.Peek() != "" {
		t.Fatalf("expected write dialog closed on cover failure, got %q", m.Dialog.Peek())
	}
	if m.Report.Peek() != nil {
		t.Fatalf("expected nil report when write is blocked, got %+v", m.Report.Peek())
	}
	if m.Album.Peek() != album {
		t.Fatal("expected album preview preserved for retry after cover failure")
	}
	n := m.Notice.Peek()
	if n == nil || n.Key != "toast.writeCoverError" {
		t.Fatalf("expected toast.writeCoverError, got %+v", n)
	}
	if _, ok := tt.Find(m.tr("toast.writeCoverError")); !ok {
		t.Fatal("missing writeCoverError toast text")
	}
	after, err := os.ReadFile(firstPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("audio file was modified despite cover download failure")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(firstPath), "Cover.jpg")); !os.IsNotExist(err) {
		t.Fatalf("unexpected Cover.jpg created: %v", err)
	}

	m.Notice.Set(nil)
	started := make(chan struct{})
	m.cover = func(ctx context.Context, _ applemusic.Artwork, _ int) ([]byte, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	m.Confirm(false)
	<-started
	m.Cancel()
	for m.Writing.Peek() {
		step()
	}
	if m.Dialog.Peek() != "" || m.Report.Peek() != nil {
		t.Fatalf("expected clean abort on cancel: dialog=%q report=%+v", m.Dialog.Peek(), m.Report.Peek())
	}
	if m.Notice.Peek() != nil {
		t.Fatalf("unexpected toast on user cancel: %+v", m.Notice.Peek())
	}
}

func TestRequestWritePreflightAsync(t *testing.T) {
	m, tt, step := mounted(t)
	tracks(t, m, step)
	m.Rename.Set(true)
	m.Template.Set("same")
	m.RequestWrite()
	tt.Frame()
	if m.Dialog.Peek() != "confirm" {
		t.Fatalf("expected confirm dialog, got %q", m.Dialog.Peek())
	}
	step()
	issues := m.PreflightIssues.Peek()
	if len(issues) == 0 {
		t.Fatal("expected async preflight conflict issues")
	}
	wantText := filepath.Base(issues[0].Source) + " · " + m.tr("error.conflict")
	if _, ok := tt.Find(wantText); !ok {
		t.Fatalf("expected conflict issue %q rendered in confirm dialog", wantText)
	}
}

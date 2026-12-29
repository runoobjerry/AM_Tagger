package ui_test

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/abema/go-mp4"
	native "github.com/egoist/mygo/ui"

	"am-tagger/internal/applemusic"
	"am-tagger/internal/config"
	"am-tagger/internal/media"
	"am-tagger/internal/ui"
)

func readMP4IlstData(t *testing.T, path string, atom mp4.BoxType) []byte {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	ilstBoxes, err := mp4.ExtractBox(f, nil, mp4.BoxPath{mp4.BoxTypeMoov(), mp4.BoxTypeUdta(), mp4.BoxTypeMeta(), mp4.BoxTypeIlst()})
	if err != nil || len(ilstBoxes) == 0 {
		t.Fatalf("missing ilst box: boxes=%d err=%v", len(ilstBoxes), err)
	}
	bi := ilstBoxes[0]
	if _, err := bi.SeekToPayload(f); err != nil {
		t.Fatal(err)
	}
	end := bi.Offset + bi.Size
	for {
		cur, err := f.Seek(0, io.SeekCurrent)
		if err != nil {
			t.Fatal(err)
		}
		if uint64(cur) >= end {
			break
		}
		item, err := mp4.ReadBoxInfo(f)
		if err != nil {
			t.Fatal(err)
		}
		if item.Type == atom {
			dataBox, err := mp4.ReadBoxInfo(f)
			if err != nil {
				t.Fatal(err)
			}
			payload := make([]byte, dataBox.Size-dataBox.HeaderSize)
			if _, err := io.ReadFull(f, payload); err != nil {
				t.Fatal(err)
			}
			if len(payload) < 8 {
				t.Fatalf("truncated data atom for %s", atom.String())
			}
			return payload[8:]
		}
		if _, err := item.SeekToEnd(f); err != nil {
			t.Fatal(err)
		}
	}
	return nil
}

// Route every outgoing request in this test binary to the local fixture.
type localTransport struct {
	endpoint  *url.URL
	transport http.RoundTripper
}

func (l localTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	req := r.Clone(r.Context())
	req.URL.Scheme = l.endpoint.Scheme
	req.URL.Host = l.endpoint.Host
	return l.transport.RoundTrip(req)
}

func TestAlbumToDisk(t *testing.T) {
	var previewCover, fullCover bytes.Buffer
	if err := jpeg.Encode(&previewCover, image.NewRGBA(image.Rect(0, 0, 4, 3)), nil); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&fullCover, image.NewRGBA(image.Rect(0, 0, 8, 6)), nil); err != nil {
		t.Fatal(err)
	}
	var previewDownloads, fullDownloads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/us/browse":
			_, _ = fmt.Fprint(w, `<script src="/index.js"></script>`)
		case "/index.js":
			_, _ = fmt.Fprint(w, "eyJ0eXAiTest.fixture.only")
		case "/v1/me/storefront":
			_, _ = fmt.Fprint(w, `{"data":[{"id":"jp"}]}`)
		case "/v1/storefronts/sg":
			_, _ = fmt.Fprint(w, `{"data":[{"id":"sg","attributes":{"defaultLanguageTag":"en-GB","supportedLanguageTags":["en-GB","zh-Hans-CN"]}}]}`)
		case "/v1/catalog/sg/albums/123":
			_, _ = fmt.Fprint(w, `{"data":[{"id":"123","attributes":{"name":"专辑","artistName":"歌手","artwork":{"url":"https://art.invalid/{w}x{h}.jpg","width":1200,"height":900}},"relationships":{"tracks":{"data":[{"id":"1","type":"songs","attributes":{"name":"月光","artistName":"歌手","trackNumber":1,"discNumber":1}}]}}}]}`)
		case "/v1/catalog/jp/albums/123":
			_, _ = fmt.Fprint(w, `{"data":[{"id":"123","relationships":{"tracks":{"data":[{"id":"1","type":"songs","relationships":{"syllable-lyrics":{"data":[{"attributes":{"ttmlLocalizations":"<tt xmlns:itunes='http://music.apple.com/lyric-ttml-internal' itunes:timing='Word'><head><metadata><iTunesMetadata xmlns='http://music.apple.com/lyric-ttml-internal'><translations><translation type='subtitle' xml:lang='zh-Hans'><text for='L1'>月光翻译</text></translation></translations></iTunesMetadata></metadata></head><body><div><p begin='2.345' end='3.000' itunes:key='L1'><span begin='2.345' end='2.600'>月</span><span begin='2.600' end='3.000'>光</span></p></div></body></tt>"}}]}}}]}}}]}`)
		case "/632x474.jpg":
			previewDownloads.Add(1)
			_, _ = w.Write(previewCover.Bytes())
		case "/1200x900.jpg":
			fullDownloads.Add(1)
			_, _ = w.Write(fullCover.Bytes())
		default:
			t.Error("unexpected path", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	endpoint, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	http.DefaultTransport = localTransport{endpoint, server.Client().Transport}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	in := filepath.Join(root, "original.m4a")
	raw, err := os.ReadFile("../../testdata/silence.m4a")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(in, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	settings := config.Defaults()
	settings.AppleMusic.MediaUserToken = "fiction"
	settings.Lyrics.Download = true
	settings.Write.Rename = true
	q := make(chan func())
	m := ui.New(settings, filepath.Join(root, "config.yaml"), "dev", applemusic.NewClient(filepath.Join(root, "token_cache.json")), func(fn func()) { q <- fn })
	tt := native.NewTester(m.View, 1280, 800)
	defer tt.Close()
	step := func() {
		t.Helper()
		select {
		case fn := <-q:
			fn()
			tt.Frame()
		case <-time.After(10 * time.Second):
			t.Fatal("no update")
		}
	}
	m.Import([]string{in})
	step()
	m.URL.Set("https://music.apple.com/sg/album/123")
	m.Fetch()
	step()
	if m.Filename(false) != "01 - 月光.m4a" || m.Cover.Peek() == nil {
		t.Fatal(m.Notice.Peek())
	}
	if previewDownloads.Load() != 1 || fullDownloads.Load() != 0 {
		t.Fatalf("expected 1 preview download and 0 full downloads, got %d / %d", previewDownloads.Load(), fullDownloads.Load())
	}
	m.Fetch()
	step()
	if previewDownloads.Load() != 1 || fullDownloads.Load() != 0 {
		t.Fatal("cover was downloaded again on cache hit")
	}
	before, err := os.ReadFile(in)
	if err != nil || !bytes.Equal(before, raw) {
		t.Fatal("preview modified media")
	}
	m.RequestWrite()
	tt.Frame()
	m.Confirm(false)
	for m.Writing.Peek() {
		step()
	}
	out := filepath.Join(root, "01 - 月光.m4a")
	if m.Report.Peek().Success != 1 || m.Files.Peek()[0].Path != out || m.Cover.Peek() != nil || previewDownloads.Load() != 1 || fullDownloads.Load() != 1 {
		t.Fatal(m.Report.Peek())
	}
	if _, err := os.Stat(in); !os.IsNotExist(err) {
		t.Fatal("original still present")
	}
	scanned, err := media.Scan([]string{out})
	if err != nil || len(scanned) != 1 || scanned[0].Values[config.FieldTitle] != "月光" || scanned[0].Values[config.FieldAlbum] != "专辑" {
		t.Fatal(scanned, err)
	}
	if gotLyrics := string(readMP4IlstData(t, out, mp4.BoxType{0xA9, 'l', 'y', 'r'})); gotLyrics != "月光" {
		t.Fatalf("lyrics mismatch: %q", gotLyrics)
	}
	if img := readMP4IlstData(t, out, mp4.StrToBoxType("covr")); !bytes.Equal(img, fullCover.Bytes()) {
		t.Fatal("cover mismatch")
	}
	for name, want := range map[string]string{
		"Cover.jpg":   fullCover.String(),
		"01 - 月光.lrc": "[00:02.345]<00:02.345>月<00:02.600>光<00:03.000>\n[00:02.345]月光翻译",
	} {
		b, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || string(b) != want {
			t.Fatal(name, string(b), err)
		}
	}
	if len(tt.Untracked())+len(tt.StaticEffects())+len(tt.OwnedWrites())+len(tt.StoreWrites()) != 0 {
		t.Fatal(tt.Untracked(), tt.StaticEffects(), tt.OwnedWrites(), tt.StoreWrites())
	}
}

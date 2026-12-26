package ui_test

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	native "github.com/egoist/mygo/ui"
	"go.senan.xyz/taglib"

	"am-tagger/internal/applemusic"
	"am-tagger/internal/config"
	"am-tagger/internal/ui"
)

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
		case "/640x480.jpg":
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
	tags, err := taglib.ReadTags(out)
	if err != nil || tags["TITLE"][0] != "月光" || tags["LYRICS"][0] != "月光" || tags["ALBUM"][0] != "专辑" {
		t.Fatal(tags, err)
	}
	img, err := taglib.ReadImage(out)
	if err != nil || !bytes.Equal(img, fullCover.Bytes()) {
		t.Fatal("cover", err)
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

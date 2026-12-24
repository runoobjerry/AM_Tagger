package applemusic

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestLyrics(t *testing.T) {
	raw := `<tt><songwriter>A</songwriter><p begin="01:02.345">Hi</p><p><span begin="4.56s">春</span><span begin="5">天</span></p></tt>`
	l, err := ParseLyrics(raw)
	if err != nil || l.Render("ttml", 2) != raw || l.Render("txt", 2) != "Hi\n春天" || l.Render("lrc", 2) != "[01:02.34]Hi\n[00:04.56]春天" || l.Render("lrc", 3) != "[01:02.345]Hi\n[00:04.560]春天" {
		t.Fatal(l, err)
	}
	if l, err := ParseLyrics(""); err != nil || l.Text != "" {
		t.Fatal(err)
	}
}

func TestLinks(t *testing.T) {
	for _, p := range []string{"artist/a/1", "playlist/a/1", "album/x", "album/1/2/3"} {
		if _, _, err := ParseURL(website + "/sg/" + p); err == nil {
			t.Fatal(p)
		}
	}
	if _, _, err := ParseURL("https://music.apple.com.example/sg/album/1"); err == nil {
		t.Fatal("host")
	}
	if sf, id, err := ParseURL("https://beta.music.apple.com/cn/album/test/123"); err != nil || sf != "cn" || id != "123" {
		t.Fatal(sf, id, err)
	}
}

func TestAuth(t *testing.T) {
	var scripts atomic.Int32
	const fake = "fake-private-input"
	var output bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&output)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/us/browse":
			_, _ = fmt.Fprint(w, `<script type="module" src="/index.js"></script>`)
		case "/index.js":
			if scripts.Add(1) == 1 {
				_, _ = fmt.Fprint(w, "eyJhABC.fake.sig")
			} else {
				_, _ = fmt.Fprint(w, "eyJ0eXAiABC.fake.sig")
			}
		case "/v1/me/storefront":
			if strings.Contains(r.Header.Get("Authorization"), "eyJh") {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if r.Header.Get("Media-User-Token") == fake {
				http.Error(w, fake, http.StatusForbidden)
				return
			}
			_, _ = fmt.Fprint(w, `{"data":[{"id":"jp"}]}`)
		default:
			http.Error(w, fake, http.StatusInternalServerError)
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	c := NewClient(dir)
	c.web = server.URL
	c.api = server.URL
	ctx := t.Context()
	if sf, err := c.Validate(ctx, ""); sf != "" || err != nil || scripts.Load() != 0 {
		t.Fatal(err)
	}
	if v, err := c.public(ctx); v != "eyJhABC.fake.sig" || err != nil {
		t.Fatal(err)
	}
	c = NewClient(dir)
	c.web = server.URL
	c.api = server.URL
	if v, err := c.public(ctx); v != "eyJhABC.fake.sig" || err != nil || scripts.Load() != 1 {
		t.Fatal(v, err, scripts.Load())
	}
	if sf, err := c.Validate(ctx, "fiction"); sf != "jp" || err != nil || scripts.Load() != 2 {
		t.Fatal(sf, err, scripts.Load())
	}
	if sf, err := c.Validate(ctx, fake); sf != "" || err != nil {
		t.Fatal("downgrade")
	}
	if _, err := c.get(ctx, c.api+"/error", "", fake); err == nil || strings.Contains(err.Error(), fake) {
		t.Fatal("unsafe error")
	}
	if strings.Contains(output.String(), fake) {
		t.Fatal("unsafe log")
	}
}

func TestFindJWTAcrossChunkBoundary(t *testing.T) {
	const token = "eyJ0eXAiOiJKV1QiLCJhbGciOiJFUzI1NiJ9.payload1234567890.signature1234567890"
	prefix := strings.Repeat("a", (64<<10)-13) + `"`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, prefix+token+`";var rest=1;`)
	}))
	defer server.Close()
	c := NewClient("")
	got, err := c.findJWT(t.Context(), server.URL+"/bundle.js")
	if err != nil || got != token {
		t.Fatalf("got %q, err %v, want %q", got, err, token)
	}
}

func TestFetch(t *testing.T) {
	var calls, meCalls, sfCalls atomic.Int32
	barrier := make(chan struct{})
	started := make(chan struct{}, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/storefronts/sg":
			sfCalls.Add(1)
			_, _ = fmt.Fprint(w, `{"data":[{"id":"sg","attributes":{"defaultLanguageTag":"en-GB","supportedLanguageTags":["en-GB","zh-Hans-CN"]}}]}`)
			return
		case "/v1/me/storefront":
			meCalls.Add(1)
			_, _ = fmt.Fprint(w, `{"data":[{"id":"jp"}]}`)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/3") {
			started <- struct{}{}
			<-r.Context().Done()
			return
		}
		if calls.Add(1) == 3 {
			close(barrier)
		}
		select {
		case <-barrier:
		case <-r.Context().Done():
			return
		}
		name, person, roles := "Record", "Singer", `"Vocals","Lyrics","Composer","Vocals"`
		switch {
		case strings.Contains(r.URL.Path, "/sg/"):
			switch r.URL.Query().Get("l") {
			case "zh-Hans-CN":
				name, person, roles = "中文", "歌手", `"声乐"`
			case "en-GB":
			default:
				t.Error("locale", r.URL.Query().Get("l"))
			}
		case strings.Contains(r.URL.Path, "/jp/"):
			if r.Header.Get("Media-User-Token") == "" {
				t.Error("missing user")
			}
			_, _ = fmt.Fprint(w, `{"data":[{"relationships":{"tracks":{"data":[{"id":"other"},{"id":"42","relationships":{"lyrics":{"data":[{"attributes":{"ttml":"<tt><p>词</p></tt>"}}]}}}]}}}]}`)
			return
		default:
			t.Error("region", r.URL.Path)
		}
		if r.Header.Get("Media-User-Token") != "" {
			t.Error("unexpected user")
		}
		_, _ = fmt.Fprintf(w, `{"data":[{"id":"1","attributes":{"name":"%[1]s"},"relationships":{"tracks":{"data":[{"id":"42","attributes":{"name":"%[1]s","genreNames":["国语流行","音乐"]},"relationships":{"credits":{"data":[{"relationships":{"credit-artists":{"data":[{"id":"9","attributes":{"name":"%[2]s","roleNames":[%[3]s]}}]}}}]}}}]}}}]}`, name, person, roles)
	}))
	defer server.Close()
	now := time.Now()
	c := NewClient("")
	c.api = server.URL
	c.web = server.URL
	c.now = func() time.Time { return now }
	c.token = tokenCache{"fake", now.Add(time.Hour)}
	fetch := func(id string, want int32) {
		a, err := c.Fetch(t.Context(), Request{website + "/sg/album/" + id, "sg", "zh-Hans-CN", "fiction"})
		if err != nil {
			t.Fatal(err)
		}
		s := a.Tracks[0]
		if calls.Load() != want || a.Name != "中文" || a.CreditsUnavailable || s.Title != "中文" || s.Genre != "国语流行" || len(s.Credits) != 2 || len(s.Credits["Vocals"]) != 1 || s.Credits["Vocals"][0] != "歌手" || len(s.Credits["Lyrics"]) != 1 || s.Credits["Lyrics"][0] != "歌手" || s.Lyrics.Text != "词" {
			t.Fatal(a, calls.Load())
		}
	}
	fetch("1", 3)
	now = now.Add(9 * time.Minute)
	fetch("1", 3)
	now = now.Add(time.Minute)
	fetch("1", 6)
	fetch("2", 9)
	fetch("1", 12)
	if meCalls.Load() != 1 || sfCalls.Load() != 1 {
		t.Fatalf("expected cached storefront and locale lookups, got me=%d sf=%d", meCalls.Load(), sfCalls.Load())
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error)
	go func() { _, err := c.Fetch(ctx, Request{URL: website + "/sg/album/3"}); done <- err }()
	<-started
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestFetchCreditsFallback(t *testing.T) {
	var enCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/storefronts/cn":
			_, _ = fmt.Fprint(w, `{"data":[{"id":"cn","attributes":{"defaultLanguageTag":"zh-Hans-CN","supportedLanguageTags":["zh-Hans-CN","en-GB"]}}]}`)
		case "/v1/catalog/cn/albums/1":
			if r.URL.Query().Get("l") == "en-GB" {
				if enCalls.Add(1) == 1 {
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				_, _ = fmt.Fprint(w, `{"data":[{"id":"1","attributes":{"name":"Son of Sun"},"relationships":{"tracks":{"data":[{"id":"42","attributes":{"name":"Son of Sun"},"relationships":{"credits":{"data":[{"relationships":{"credit-artists":{"data":[{"id":"9","attributes":{"name":"Singer","roleNames":["Vocals"]}}]}}}]}}}]}}}]}`)
				return
			}
			_, _ = fmt.Fprint(w, `{"data":[{"id":"1","attributes":{"name":"太阳之子"},"relationships":{"tracks":{"data":[{"id":"42","attributes":{"name":"太阳之子","genreNames":["国语流行","音乐"]},"relationships":{"credits":{"data":[{"relationships":{"credit-artists":{"data":[{"id":"9","attributes":{"name":"歌手","roleNames":["声乐"]}}]}}}]}}}]}}}]}`)
		default:
			t.Error("unexpected path", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	now := time.Now()
	c := NewClient("")
	c.api = server.URL
	c.web = server.URL
	c.now = func() time.Time { return now }
	c.token = tokenCache{"fake", now.Add(time.Hour)}
	req := Request{website + "/cn/album/1", "cn", "zh-Hans-CN", ""}
	a, err := c.Fetch(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if !a.CreditsUnavailable || a.Name != "太阳之子" || a.Tracks[0].Genre != "国语流行" || len(a.Tracks[0].Credits) != 0 {
		t.Fatalf("unexpected fallback album: %+v", a)
	}
	// Degraded results must not be cached so an immediate retry can recover credits.
	a, err = c.Fetch(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if a.CreditsUnavailable || len(a.Tracks[0].Credits["Vocals"]) != 1 || a.Tracks[0].Credits["Vocals"][0] != "歌手" {
		t.Fatalf("expected recovered credits on retry: %+v", a)
	}
}

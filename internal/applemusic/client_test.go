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
	if err != nil || l.Render("ttml", 2) != raw || l.Render("txt", 2) != "Hi\n春天" || l.Render("lrc", 2) != "[01:02.34]Hi\n[00:04.56]春天" || l.Render("lrc", 3) != "[01:02.345]Hi\n[00:04.560]春天" || l.Writers[0] != "A" {
		t.Fatal(l, err)
	}
	if l, err := ParseLyrics(""); err != nil || len(l.Writers) != 0 || l.Text != "" {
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
			fmt.Fprint(w, `<script type="module" src="/index.js"></script>`)
		case "/index.js":
			if scripts.Add(1) == 1 {
				fmt.Fprint(w, "eyJhABC.fake.sig")
			} else {
				fmt.Fprint(w, "eyJ0eXAiABC.fake.sig")
			}
		case "/v1/storefronts/us":
			if strings.Contains(r.Header.Get("Authorization"), "eyJh") {
				w.WriteHeader(401)
			}
		case "/v1/me/storefront":
			if r.Header.Get("Media-User-Token") == fake {
				http.Error(w, fake, 403)
				return
			}
			fmt.Fprint(w, `{"data":[{"id":"jp"}]}`)
		default:
			http.Error(w, fake, 500)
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
	if v, err := c.public(ctx); v != "eyJ0eXAiABC.fake.sig" || err != nil || scripts.Load() != 2 {
		t.Fatal(err)
	}
	if sf, err := c.Validate(ctx, "fiction"); sf != "jp" || err != nil {
		t.Fatal(err)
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

func TestFetch(t *testing.T) {
	var calls atomic.Int32
	barrier := make(chan struct{})
	started := make(chan struct{}, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/storefronts/us":
			return
		case "/v1/me/storefront":
			fmt.Fprint(w, `{"data":[{"id":"jp"}]}`)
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
		name, person := "Record", "Singer"
		switch {
		case strings.Contains(r.URL.Path, "/sg/"):
			if r.URL.Query().Get("l") != "zh-Hans-CN" {
				t.Error("locale")
			}
			name, person = "中文", "歌手"
		case strings.Contains(r.URL.Path, "/us/"):
			if r.URL.Query().Get("l") != "en-US" {
				t.Error("locale")
			}
		case strings.Contains(r.URL.Path, "/jp/"):
			if r.Header.Get("Media-User-Token") == "" {
				t.Error("missing user")
			}
			fmt.Fprint(w, `{"data":[{"relationships":{"tracks":{"data":[{"id":"other"},{"id":"42","relationships":{"lyrics":{"data":[{"attributes":{"ttml":"<tt><p>词</p></tt>"}}]}}}]}}}]}`)
			return
		default:
			t.Error("region")
		}
		if r.Header.Get("Media-User-Token") != "" {
			t.Error("unexpected user")
		}
		fmt.Fprintf(w, `{"data":[{"id":"1","attributes":{"name":"%[1]s"},"relationships":{"tracks":{"data":[{"id":"42","attributes":{"name":"%[1]s"},"relationships":{"credits":{"data":[{"relationships":{"credit-artists":{"data":[{"id":"9","attributes":{"name":"%[2]s","roleNames":["Vocals","Lyrics","Composer","Vocals"]}}]}}}]}}}]}}}]}`, name, person)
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
		if calls.Load() != want || a.Name != "中文" || s.Title != "中文" || len(s.Credits) != 1 || len(s.Credits["Vocals"]) != 1 || s.Credits["Vocals"][0] != "歌手" || s.Lyrics.Text != "词" {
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

package applemusic

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLyrics(t *testing.T) {
	raw := `<tt><songwriter>A</songwriter><p begin="01:02.345">Hi</p><p><span begin="4.56s">春</span><span begin="5">天</span></p></tt>`
	l, err := ParseLyrics(raw)
	if err != nil || !l.ValidTTML() ||
		l.Render(LyricsRenderOptions{Format: "ttml"}) != raw ||
		l.Render(LyricsRenderOptions{Format: "lrc", Syllable: false}) != "[01:02.345]Hi\n[00:04.56]春天" ||
		l.Render(LyricsRenderOptions{Format: "lrc", Syllable: true}) != "[01:02.345]Hi\n[00:04.56]<00:04.56>春<00:05.00>天" {
		t.Fatal(l, err)
	}
	if l, err := ParseLyrics(""); err != nil || l.Text != "" || l.ValidTTML() {
		t.Fatal(err)
	}
}

func TestLyricsTTMLAdvanced(t *testing.T) {
	raw := `<tt xmlns="http://www.w3.org/ns/ttml"
    xmlns:itunes="http://music.apple.com/lyric-ttml-internal"
    xmlns:ttm="http://www.w3.org/ns/ttml#metadata"
    itunes:timing="Word"
    xml:lang="ja">
  <head>
    <metadata>
      <iTunesMetadata xmlns="http://music.apple.com/lyric-ttml-internal">
        <translations>
          <translation type="subtitle" xml:lang="zh-Hans">
            <text for="L1">拂晓的车站</text>
          </translation>
          <translation type="subtitle" xml:lang="zh-Hant">
            <text for="L1">拂曉的車站</text>
          </translation>
          <translation type="replacement" xml:lang="zh-Hans">
            <text for="L2">简体歌词</text>
          </translation>
        </translations>
        <transliterations>
          <transliteration xml:lang="ja-Latn">
            <text for="L1"><span begin="1.000" end="1.400">yo</span><span begin="1.400" end="2.000">ake</span></text>
          </transliteration>
        </transliterations>
      </iTunesMetadata>
    </metadata>
  </head>
  <body>
    <div>
      <p begin="1.000" end="3.500" itunes:key="L1" ttm:agent="v1">
        <span begin="1.000" end="1.400">夜</span>
        <span begin="1.400" end="2.000">明け</span>
        <span ttm:role="x-bg"><span begin="3.000" end="3.500">(風)</span></span>
      </p>
      <p begin="4.000" end="5.000" itunes:key="L2"><span begin="4.000" end="4.500">繁體</span> <span begin="4.500" end="5.000">歌詞</span></p>
    </div>
  </body>
</tt>`
	l, err := ParseLyrics(raw)
	if err != nil || !l.ValidTTML() {
		t.Fatalf("parse failed: %v valid=%v", err, l.ValidTTML())
	}
	// TTML with Extra="none" and Replace=false strips translations/transliterations while keeping original body.
	ttmlNone := l.Render(LyricsRenderOptions{Format: "ttml", Extra: "none", Replace: false})
	if strings.Contains(ttmlNone, "<translations>") || strings.Contains(ttmlNone, "<transliterations>") || !strings.Contains(ttmlNone, `xml:lang="ja"`) || !strings.Contains(ttmlNone, "繁體") {
		t.Fatalf("unexpected ttml (none, no replace):\n%s", ttmlNone)
	}
	if reparsed, err := ParseLyrics(ttmlNone); err != nil || !reparsed.ValidTTML() || reparsed.Text != "夜明け(風)\n繁體 歌詞" {
		t.Fatalf("reparsed ttmlNone invalid: err=%v valid=%v text=%q", err, reparsed.ValidTTML(), reparsed.Text)
	}

	// TTML with Extra="both" and Replace=true applies in-place replacement and keeps only selected subtitle + transliteration.
	ttmlBoth := l.Render(LyricsRenderOptions{Format: "ttml", Extra: "both", Replace: true, TargetLang: "zh-Hans_CN"})
	if !strings.Contains(ttmlBoth, `xml:lang="zh-Hans"`) ||
		!strings.Contains(ttmlBoth, `<p begin="4.000" end="5.000" itunes:key="L2">简体歌词</p>`) ||
		strings.Contains(ttmlBoth, `type="replacement"`) ||
		strings.Contains(ttmlBoth, "拂曉的車站") ||
		!strings.Contains(ttmlBoth, "拂晓的车站") ||
		!strings.Contains(ttmlBoth, `<transliteration xml:lang="ja-Latn">`) {
		t.Fatalf("unexpected ttml (both, replace):\n%s", ttmlBoth)
	}
	reparsedBoth, err := ParseLyrics(ttmlBoth)
	if err != nil || !reparsedBoth.ValidTTML() {
		t.Fatalf("reparsed ttmlBoth invalid: err=%v valid=%v", err, reparsedBoth.ValidTTML())
	}

	// TTML with Extra="translation" and Replace=false keeps matching subtitle and drops transliterations & replacement.
	ttmlSub := l.Render(LyricsRenderOptions{Format: "ttml", Extra: "translation", Replace: false, TargetLang: "zh-Hant-TW"})
	if !strings.Contains(ttmlSub, "拂曉的車站") ||
		strings.Contains(ttmlSub, "拂晓的车站") ||
		strings.Contains(ttmlSub, `type="replacement"`) ||
		strings.Contains(ttmlSub, "<transliterations>") ||
		!strings.Contains(ttmlSub, "繁體") {
		t.Fatalf("unexpected ttml (translation, no replace):\n%s", ttmlSub)
	}

	// TTML with Extra="transliteration" and Replace=true drops <translations> container and keeps <transliterations>.
	ttmlTranslit := l.Render(LyricsRenderOptions{Format: "ttml", Extra: "transliteration", Replace: true, TargetLang: "zh-Hans"})
	if strings.Contains(ttmlTranslit, "<translations>") ||
		!strings.Contains(ttmlTranslit, "<transliterations>") ||
		!strings.Contains(ttmlTranslit, `<p begin="4.000" end="5.000" itunes:key="L2">简体歌词</p>`) {
		t.Fatalf("unexpected ttml (transliteration, replace):\n%s", ttmlTranslit)
	}

	if got := l.EmbeddedText(false, "zh-Hans_CN"); got != "夜明け(風)\n繁體 歌詞" {
		t.Fatalf("embedded without replacement: %q", got)
	}
	if got := l.EmbeddedText(true, "zh-Hans_CN"); got != "夜明け(風)\n简体歌词" {
		t.Fatalf("embedded with replacement: %q", got)
	}
	wantEnhanced := strings.Join([]string{
		"[00:01.000]<00:01.000>夜<00:01.400>明け<00:03.000>(風)<00:03.500>",
		"[00:01.000]<00:01.000>yo<00:01.400>ake<00:02.000>",
		"[00:01.000]拂晓的车站",
		"[00:04.000]简体歌词",
	}, "\n")
	if got := l.Render(LyricsRenderOptions{Format: "lrc", Syllable: true, Extra: "both", Replace: true, TargetLang: "zh-Hans_CN"}); got != wantEnhanced {
		t.Fatalf("enhanced lrc mismatch:\ngot:\n%s\nwant:\n%s", got, wantEnhanced)
	}
	if got := reparsedBoth.Render(LyricsRenderOptions{Format: "lrc", Syllable: true, Extra: "both", Replace: false, TargetLang: "zh-Hans_CN"}); got != wantEnhanced {
		t.Fatalf("reparsed TTML -> LRC mismatch:\ngot:\n%s\nwant:\n%s", got, wantEnhanced)
	}
	wantLine := strings.Join([]string{
		"[00:01.000]夜明け(風)",
		"[00:01.000]拂曉的車站",
		"[00:04.000]繁體 歌詞",
	}, "\n")
	if got := l.Render(LyricsRenderOptions{Format: "lrc", Syllable: false, Extra: "translation", Replace: false, TargetLang: "zh-Hant-TW"}); got != wantLine {
		t.Fatalf("line lrc mismatch:\ngot:\n%s\nwant:\n%s", got, wantLine)
	}

	// 5-point TTML validation rejects timing="None", untimed <p>, and plain text.
	for name, sample := range map[string]string{
		"timingNone": `<tt xmlns:itunes="http://music.apple.com/lyric-ttml-internal" itunes:timing="None"><body><div><p begin="1.000">plain</p></div></body></tt>`,
		"untimed":    `<tt><body><div><p>plain</p></div></body></tt>`,
		"plainText":  "plain line 1\nplain line 2",
		"wrongRoot":  `<lyrics><p begin="1.000">hi</p></lyrics>`,
	} {
		parsed, err := ParseLyrics(sample)
		if err != nil {
			t.Fatalf("%s: unexpected err %v", name, err)
		}
		if parsed.ValidTTML() {
			t.Fatalf("%s: expected ValidTTML=false", name)
		}
		if parsed.Render(LyricsRenderOptions{Format: "ttml"}) != "" {
			t.Fatalf("%s: expected empty ttml render", name)
		}
		if parsed.Text == "" {
			t.Fatalf("%s: expected plain text to remain available", name)
		}
	}

	// Compact single-line TTML with replacement-only <translations>, <songwriters>, and syllable <span> replacement.
	compact := `<tt xmlns="http://www.w3.org/ns/ttml" xmlns:itunes="http://music.apple.com/lyric-ttml-internal" xmlns:ttm="http://www.w3.org/ns/ttml#metadata" itunes:timing="Word" xml:lang="zh-Hant"><head><metadata><iTunesMetadata xmlns="http://music.apple.com/lyric-ttml-internal"><translations><translation xml:lang="zh-Hans" type="replacement"><text for="L1"><span begin="1.000" end="1.500">对</span><span begin="1.500" end="2.000">手</span></text></translation></translations><songwriters><songwriter>Writer</songwriter></songwriters><transliterations><transliteration xml:lang="zh-Latn-pinyin"><text for="L1">dui shou</text></transliteration></transliterations></iTunesMetadata></metadata></head><body><div><p begin="1.000" end="2.000" itunes:key="L1" ttm:agent="v1"><span begin="1.000" end="1.500">對</span><span begin="1.500" end="2.000">手</span></p><p begin="2.500" end="3.000" itunes:key="L2" ttm:agent="v1">English</p></div></body></tt>`
	cl, err := ParseLyrics(compact)
	if err != nil || !cl.ValidTTML() {
		t.Fatalf("parse compact failed: %v valid=%v", err, cl.ValidTTML())
	}
	gotCompact := cl.Render(LyricsRenderOptions{Format: "ttml", Extra: "translation", Replace: true, TargetLang: "zh-Hans-CN"})
	wantCompact := `<tt xmlns="http://www.w3.org/ns/ttml" xmlns:itunes="http://music.apple.com/lyric-ttml-internal" xmlns:ttm="http://www.w3.org/ns/ttml#metadata" itunes:timing="Word" xml:lang="zh-Hans"><head><metadata><iTunesMetadata xmlns="http://music.apple.com/lyric-ttml-internal"><songwriters><songwriter>Writer</songwriter></songwriters></iTunesMetadata></metadata></head><body><div><p begin="1.000" end="2.000" itunes:key="L1" ttm:agent="v1"><span begin="1.000" end="1.500">对</span><span begin="1.500" end="2.000">手</span></p><p begin="2.500" end="3.000" itunes:key="L2" ttm:agent="v1">English</p></div></body></tt>`
	if gotCompact != wantCompact {
		t.Fatalf("compact ttml mismatch:\ngot:\n%s\nwant:\n%s", gotCompact, wantCompact)
	}
}

func TestLinks(t *testing.T) {
	for _, p := range []string{"artist/a/1", "playlist/a/1", "album/x", "album/1/2/3"} {
		if _, _, err := ParseURL(website + "/sg/" + p); err == nil {
			t.Fatal(p)
		}
	}
	for _, bad := range []string{"", "   ", "https://music.apple.com.example/sg/album/1", "https://notmusic.apple.com/sg/album/1", "ftp://music.apple.com/sg/album/1", "https://music.apple.com/album/1"} {
		if _, _, err := ParseURL(bad); err == nil {
			t.Fatal("expected error for", bad)
		}
	}
	for _, tc := range []struct {
		in, sf, id string
	}{
		{" 123456 ", "", "123456"},
		{"https://beta.music.apple.com/cn/album/test/123", "cn", "123"},
		{"http://geo.music.apple.com/sg/album/test/456?i=999", "sg", "456"},
		{"Music.Apple.com/us/album/789/", "us", "789"},
	} {
		sf, id, err := ParseURL(tc.in)
		if err != nil || sf != tc.sf || id != tc.id {
			t.Fatalf("ParseURL(%q) = (%q, %q, %v), want (%q, %q, nil)", tc.in, sf, id, err, tc.sf, tc.id)
		}
	}
	if _, err := NewClient("").Fetch(t.Context(), Request{URL: "123456"}); !errors.Is(err, ErrLink) {
		t.Fatalf("expected ErrLink for pure ID without region, got %v", err)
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
	cachePath := filepath.Join(t.TempDir(), "token_cache.json")
	c := NewClient(cachePath)
	c.web = server.URL
	c.api = server.URL
	ctx := t.Context()
	if sf, err := c.Validate(ctx, ""); sf != "" || err != nil || scripts.Load() != 0 {
		t.Fatal(err)
	}
	if v, err := c.public(ctx); v != "eyJhABC.fake.sig" || err != nil {
		t.Fatal(err)
	}
	c = NewClient(cachePath)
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
		if calls.Add(1) == 2 {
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
		case strings.HasPrefix(r.URL.Path, "/v1/catalog/jp/albums/"):
			if r.Header.Get("Media-User-Token") == "" {
				t.Error("missing user")
			}
			q := r.URL.Query()
			if q.Get("include[songs]") != "syllable-lyrics,lyrics" || q.Get("extend[syllable-lyrics]") != "ttmlLocalizations" || q.Get("extend[lyrics]") != "ttmlLocalizations" || q.Get("l[lyrics]") != "zh-Hans-CN" || q.Get("l[script]") != "en-Latn" {
				t.Error("unexpected lyrics query", r.URL.RawQuery)
			}
			_, _ = fmt.Fprint(w, `{"data":[{"id":"1","relationships":{"tracks":{"data":[{"id":"42","type":"songs","relationships":{"syllable-lyrics":{"data":[{"attributes":{"ttmlLocalizations":"<tt><p begin='1.0'>词</p></tt>"}}]}}}]}}}]}`)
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
	c.retryBase = 0
	c.now = func() time.Time { return now }
	c.token = tokenCache{"fake", now.Add(time.Hour)}
	fetch := func(id string, want int32) {
		a, err := c.Fetch(t.Context(), Request{URL: website + "/sg/album/" + id, Region: "sg", Locale: "zh-Hans-CN", User: "fiction", Lyrics: true, LyricsSyllable: true})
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
	req := Request{URL: website + "/cn/album/1", Region: "cn", Locale: "zh-Hans-CN"}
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

func TestFetchDecoupledLyrics(t *testing.T) {
	var metaCalls, meCalls, subCalls atomic.Int32
	var failLyrics atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/storefronts/sg":
			_, _ = fmt.Fprint(w, `{"data":[{"id":"sg","attributes":{"defaultLanguageTag":"en-GB","supportedLanguageTags":["en-GB","zh-Hans-CN"]}}]}`)
		case "/v1/me/storefront":
			meCalls.Add(1)
			_, _ = fmt.Fprint(w, `{"data":[{"id":"jp"}]}`)
		case "/v1/catalog/sg/albums/1":
			metaCalls.Add(1)
			_, _ = fmt.Fprint(w, `{"data":[{"id":"1","attributes":{"name":"专辑"},"relationships":{"tracks":{"data":[{"id":"42","attributes":{"name":"歌"}}]}}}]}`)
		case "/v1/catalog/jp/albums/1":
			subCalls.Add(1)
			if failLyrics.Load() {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			_, _ = fmt.Fprint(w, `{"data":[{"id":"1","relationships":{"tracks":{"data":[{"id":"42","type":"songs","relationships":{"syllable-lyrics":{"data":[{"attributes":{"ttml":"<tt><p begin='1.0'>词</p></tt>"}}]}}}]}}}]}`)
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

	// Lyrics disabled: never call storefront or subscription catalog even with a token.
	base, err := c.Fetch(t.Context(), Request{URL: website + "/sg/album/1", Region: "sg", Locale: "zh-Hans-CN", User: "fiction", Lyrics: false})
	if err != nil {
		t.Fatal(err)
	}
	if base.LyricsUnavailable || base.Tracks[0].Lyrics.Text != "" || meCalls.Load() != 0 || subCalls.Load() != 0 || metaCalls.Load() != 2 {
		t.Fatalf("unexpected base fetch: %+v calls(meta=%d,me=%d,sub=%d)", base, metaCalls.Load(), meCalls.Load(), subCalls.Load())
	}

	// Enable lyrics when subscription fails: reuse metadata cache and mark LyricsUnavailable.
	failLyrics.Store(true)
	degraded, err := c.Fetch(t.Context(), Request{URL: website + "/sg/album/1", Region: "sg", Locale: "zh-Hans-CN", User: "fiction", Lyrics: true, LyricsSyllable: true})
	if err != nil {
		t.Fatal(err)
	}
	if !degraded.LyricsUnavailable || degraded.Tracks[0].Lyrics.Text != "" || metaCalls.Load() != 2 || subCalls.Load() != 1 {
		t.Fatalf("expected lyrics failure with cached metadata: %+v calls(meta=%d,sub=%d)", degraded, metaCalls.Load(), subCalls.Load())
	}

	// Retry after lyrics recover: still reuse metadata cache and keep earlier base album immutable.
	failLyrics.Store(false)
	full, err := c.Fetch(t.Context(), Request{URL: website + "/sg/album/1", Region: "sg", Locale: "zh-Hans-CN", User: "fiction", Lyrics: true, LyricsSyllable: true})
	if err != nil {
		t.Fatal(err)
	}
	if full.LyricsUnavailable || full.Tracks[0].Lyrics.Text != "词" || base.Tracks[0].Lyrics.Text != "" || metaCalls.Load() != 2 || subCalls.Load() != 2 {
		t.Fatalf("unexpected full fetch: %+v base=%+v calls(meta=%d,sub=%d)", full, base, metaCalls.Load(), subCalls.Load())
	}

	// Subsequent cache hit reuses both caches without extra requests.
	again, err := c.Fetch(t.Context(), Request{URL: website + "/sg/album/1", Region: "sg", Locale: "zh-Hans-CN", User: "fiction", Lyrics: true, LyricsSyllable: true})
	if err != nil || again.Tracks[0].Lyrics.Text != "词" || metaCalls.Load() != 2 || subCalls.Load() != 2 || meCalls.Load() != 2 {
		t.Fatalf("expected dual cache hit: %+v err=%v calls(meta=%d,me=%d,sub=%d)", again, err, metaCalls.Load(), meCalls.Load(), subCalls.Load())
	}

	// No token with Lyrics enabled returns base metadata flagged as LyricsUnavailable.
	noTok, err := c.Fetch(t.Context(), Request{URL: website + "/sg/album/1", Region: "sg", Locale: "zh-Hans-CN", Lyrics: true})
	if err != nil || !noTok.LyricsUnavailable || noTok.Tracks[0].Lyrics.Text != "" || metaCalls.Load() != 2 {
		t.Fatalf("expected LyricsUnavailable without token: %+v err=%v meta=%d", noTok, err, metaCalls.Load())
	}
}

func TestFetchLyricsFallbackAndHints(t *testing.T) {
	var batchCalls atomic.Int32
	var lastInclude, lastLang atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/storefronts/sg":
			_, _ = fmt.Fprint(w, `{"data":[{"id":"sg","attributes":{"defaultLanguageTag":"en-GB","supportedLanguageTags":["en-GB","zh-Hans-CN"]}}]}`)
		case "/v1/me/storefront":
			_, _ = fmt.Fprint(w, `{"data":[{"id":"tr","attributes":{"defaultLanguageTag":"tr-TR"}}]}`)
		case "/v1/catalog/sg/albums/9":
			_, _ = fmt.Fprint(w, `{"data":[{"id":"9","attributes":{"name":"Album"},"relationships":{"tracks":{"data":[`+
				`{"id":"1","type":"songs","attributes":{"name":"S1","hasLyrics":true,"hasTimeSyncedLyrics":true}},`+
				`{"id":"2","type":"songs","attributes":{"name":"S2","hasLyrics":true,"hasTimeSyncedLyrics":false}},`+
				`{"id":"3","type":"songs","attributes":{"name":"S3","hasLyrics":false,"hasTimeSyncedLyrics":false}}`+
				`]}}}]}`)
		case "/v1/catalog/tr/albums/9":
			batchCalls.Add(1)
			lastInclude.Store(r.URL.Query().Get("include[songs]"))
			lastLang.Store(r.URL.Query().Get("l[lyrics]"))
			_, _ = fmt.Fprint(w, `{"data":[{"id":"9","relationships":{"tracks":{"data":[`+
				`{"id":"1","type":"songs","relationships":{"lyrics":{"data":[{"attributes":{"ttmlLocalizations":"<tt><p begin='1.0'>fallback-line</p></tt>","ttml":"<tt><p begin='1.0'>ignored</p></tt>"}}]}}},`+
				`{"id":"2","type":"songs","relationships":{"syllable-lyrics":{"data":[{"attributes":{"ttml":"<tt><p begin='1.0'>wrong-syllable</p></tt>"}}]},"lyrics":{"data":[{"attributes":{"text":"plain only text"}}]}}},`+
				`{"id":"3","type":"songs","relationships":{"lyrics":{"data":[{"attributes":{"text":"skipped"}}]}}}`+
				`]}}}]}`)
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
	c.retryBase = 0
	c.now = func() time.Time { return now }
	c.token = tokenCache{"fake", now.Add(time.Hour)}

	// Cross-region LyricsLocale overrides Locale and falls back from syllable-lyrics to lyrics within one batch call.
	a, err := c.Fetch(t.Context(), Request{URL: website + "/sg/album/9", Region: "sg", Locale: "en-US", LyricsLocale: "zh-Hans-CN", User: "fiction", Lyrics: true, LyricsSyllable: true})
	if err != nil {
		t.Fatal(err)
	}
	if a.LyricsUnavailable || a.Tracks[0].Lyrics.Text != "fallback-line" || a.Tracks[1].Lyrics.Text != "plain only text" || a.Tracks[1].Lyrics.ValidTTML() || a.Tracks[2].Lyrics.Text != "" {
		t.Fatalf("unexpected tracks: %+v", a.Tracks)
	}
	if batchCalls.Load() != 1 || lastInclude.Load() != "syllable-lyrics,lyrics" || lastLang.Load() != "zh-Hans-CN" {
		t.Fatalf("unexpected batch request: calls=%d include=%v lang=%v", batchCalls.Load(), lastInclude.Load(), lastLang.Load())
	}

	// Changing LyricsLocale misses lyrics cache and re-fetches with new l[lyrics] while reusing metadata cache.
	_, err = c.Fetch(t.Context(), Request{URL: website + "/sg/album/9", Region: "sg", Locale: "en-US", LyricsLocale: "ja-JP", User: "fiction", Lyrics: true, LyricsSyllable: true})
	if err != nil {
		t.Fatal(err)
	}
	if batchCalls.Load() != 2 || lastLang.Load() != "ja-JP" {
		t.Fatalf("expected lyrics refetch on language change, got calls=%d lang=%v", batchCalls.Load(), lastLang.Load())
	}

	// Switching to line-by-line mode (LyricsSyllable=false) requests only lyrics in the batch query.
	_, err = c.Fetch(t.Context(), Request{URL: website + "/sg/album/9", Region: "sg", Locale: "en-US", LyricsLocale: "ja-JP", User: "fiction", Lyrics: true, LyricsSyllable: false})
	if err != nil {
		t.Fatal(err)
	}
	if batchCalls.Load() != 3 || lastInclude.Load() != "lyrics" {
		t.Fatalf("expected line-only batch fetch, got calls=%d include=%v", batchCalls.Load(), lastInclude.Load())
	}
}

func TestFetchLyricsUnauthorizedStopsWithoutRetryStorm(t *testing.T) {
	var browseCalls, lyricsCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/us/browse":
			browseCalls.Add(1)
			_, _ = fmt.Fprint(w, `<script src="/index.js"></script>`)
		case "/index.js":
			_, _ = fmt.Fprint(w, "eyJ0eXAiSame.fake.sig")
		case "/v1/storefronts/sg":
			_, _ = fmt.Fprint(w, `{"data":[{"id":"sg","attributes":{"defaultLanguageTag":"en-GB","supportedLanguageTags":["en-GB"]}}]}`)
		case "/v1/me/storefront":
			_, _ = fmt.Fprint(w, `{"data":[{"id":"jp","attributes":{"defaultLanguageTag":"ja-JP"}}]}`)
		case "/v1/catalog/sg/albums/7":
			_, _ = fmt.Fprint(w, `{"data":[{"id":"7","attributes":{"name":"A"},"relationships":{"tracks":{"data":[{"id":"1","type":"songs","attributes":{"name":"T1"}},{"id":"2","type":"songs","attributes":{"name":"T2"}}]}}}]}`)
		case "/v1/catalog/jp/albums/7":
			lyricsCalls.Add(1)
			w.WriteHeader(http.StatusUnauthorized)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	now := time.Now()
	c := NewClient("")
	c.api = server.URL
	c.web = server.URL
	c.retryBase = 0
	c.now = func() time.Time { return now }
	c.token = tokenCache{"eyJ0eXAiSame.fake.sig", now.Add(time.Hour)}

	// Whitespace-only token must not trigger public auth.
	if sf, err := c.Validate(t.Context(), "   "); sf != "" || err != nil || browseCalls.Load() != 0 {
		t.Fatalf("whitespace validate triggered auth: sf=%q err=%v browse=%d", sf, err, browseCalls.Load())
	}

	// Expired user token returning 401 must not resend after unchanged JWT and must clear cached storefront.
	a, err := c.Fetch(t.Context(), Request{URL: website + "/sg/album/7", Region: "sg", Locale: "en-GB", User: "expired", Lyrics: true, LyricsSyllable: true})
	if err != nil {
		t.Fatal(err)
	}
	if !a.LyricsUnavailable {
		t.Fatal("expected LyricsUnavailable on 401")
	}
	if lyricsCalls.Load() != 1 {
		t.Fatalf("expected single lyrics batch request when JWT unchanged, got %d lyrics calls", lyricsCalls.Load())
	}
	if browseCalls.Load() != 0 {
		t.Fatalf("expected fresh public JWT to skip /us/browse scrape on user 401, got %d browse calls", browseCalls.Load())
	}
	c.mu.Lock()
	cachedRegion := c.userRegion
	c.mu.Unlock()
	if cachedRegion != "" {
		t.Fatalf("expected storefront cache cleared on 401, got %q", cachedRegion)
	}
}

func TestValidateDistinguishesServerErrorFromInvalidToken(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	now := time.Now()
	c := NewClient("")
	c.api = server.URL
	c.web = server.URL
	c.now = func() time.Time { return now }
	c.token = tokenCache{JWT: "eyJ0eXAiCached.fake.sig", Expires: now.Add(time.Hour)}
	c.userToken = "fiction"
	c.userRegion = "jp"

	sf, err := c.Validate(t.Context(), "fiction")
	if err == nil || sf != "" {
		t.Fatalf("expected error on 503, got sf=%q err=%v", sf, err)
	}
	c.mu.Lock()
	cachedRegion := c.userRegion
	c.mu.Unlock()
	if cachedRegion != "jp" {
		t.Fatalf("transient 503 must not clear cached storefront, got %q", cachedRegion)
	}

	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	before := calls.Load()
	if _, err := c.Validate(canceled, "fiction"); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if calls.Load() != before {
		t.Fatalf("pre-canceled Validate must not send HTTP requests")
	}
}

func TestEnglishLocaleSingleflight(t *testing.T) {
	var calls atomic.Int32
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/storefronts/jp" {
			calls.Add(1)
			select {
			case started <- struct{}{}:
			default:
			}
			<-release
			_, _ = fmt.Fprint(w, `{"data":[{"id":"jp","attributes":{"defaultLanguageTag":"ja-JP","supportedLanguageTags":["ja-JP","en-US"]}}]}`)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	now := time.Now()
	c := NewClient("")
	c.api = server.URL
	c.now = func() time.Time { return now }
	c.token = tokenCache{"eyJ0eXAi.fake.sig", now.Add(time.Hour)}

	const workers = 6
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for range workers {
		wg.Go(func() {
			loc, err := c.englishLocale(t.Context(), "jp")
			if err != nil {
				errs <- err
				return
			}
			if loc.tag != "en-US" {
				errs <- fmt.Errorf("got tag %q, want en-US", loc.tag)
			}
		})
	}
	<-started
	close(release)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected 1 storefront locale call under singleflight, got %d", calls.Load())
	}
}

func TestLyricsUPCFallbackUsesCandidates(t *testing.T) {
	var gotFilter atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/storefronts/us":
			_, _ = fmt.Fprint(w, `{"data":[{"id":"us","attributes":{"defaultLanguageTag":"en-US","supportedLanguageTags":["en-US"]}}]}`)
		case "/v1/storefronts/jp":
			_, _ = fmt.Fprint(w, `{"data":[{"id":"jp","attributes":{"defaultLanguageTag":"ja-JP","supportedLanguageTags":["ja-JP","en-US"]}}]}`)
		case "/v1/me/storefront":
			_, _ = fmt.Fprint(w, `{"data":[{"id":"jp","attributes":{"defaultLanguageTag":"ja-JP"}}]}`)
		case "/v1/catalog/us/albums/42":
			_, _ = fmt.Fprint(w, `{"data":[{"id":"42","attributes":{"name":"Album","artistName":"Artist","upc":"602445868162"},"relationships":{"tracks":{"data":[{"id":"s1","type":"songs","attributes":{"name":"Song 1","artistName":"Artist","trackNumber":1,"discNumber":1,"isrc":"ISRC1","hasLyrics":true}}]}}}]}`)
		case "/v1/catalog/jp/albums/42":
			w.WriteHeader(http.StatusNotFound)
		case "/v1/catalog/jp/albums":
			gotFilter.Store(r.URL.Query().Get("filter[upc]"))
			_, _ = fmt.Fprint(w, `{"data":[{"id":"99","attributes":{"name":"Album"},"relationships":{"tracks":{"data":[{"id":"jp1","type":"songs","attributes":{"name":"Song 1","isrc":"ISRC1"},"relationships":{"lyrics":{"data":[{"attributes":{"ttml":"<tt><body><div><p begin=\"00:01.000\" end=\"00:02.000\">Hello</p></div></body></tt>"}}]}}}]}}}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	now := time.Now()
	c := NewClient("")
	c.api = server.URL
	c.retryBase = 0
	c.now = func() time.Time { return now }
	c.token = tokenCache{"eyJ0eXAi.fake.sig", now.Add(time.Hour)}

	a, err := c.Fetch(t.Context(), Request{URL: website + "/us/album/42", Region: "us", Locale: "en-US", User: "fiction", Lyrics: true})
	if err != nil {
		t.Fatal(err)
	}
	if a.LyricsUnavailable || a.Tracks[0].Lyrics.Text == "" {
		t.Fatalf("expected lyrics via UPC candidate fallback, got %+v", a.Tracks[0].Lyrics)
	}
	filter, _ := gotFilter.Load().(string)
	if !strings.Contains(filter, "602445868162") || !strings.Contains(filter, "00602445868162") {
		t.Fatalf("expected padded UPC candidates in filter[upc], got %q", filter)
	}
}

func TestEmptyLyricsTargetsHitsLyricsCache(t *testing.T) {
	var storefrontCalls, catalogCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/storefronts/us":
			_, _ = fmt.Fprint(w, `{"data":[{"id":"us","attributes":{"defaultLanguageTag":"en-US","supportedLanguageTags":["en-US"]}}]}`)
		case "/v1/me/storefront":
			storefrontCalls.Add(1)
			_, _ = fmt.Fprint(w, `{"data":[{"id":"jp","attributes":{"defaultLanguageTag":"ja-JP"}}]}`)
		case "/v1/catalog/us/albums/55":
			catalogCalls.Add(1)
			_, _ = fmt.Fprint(w, `{"data":[{"id":"55","attributes":{"name":"Instrumental"},"relationships":{"tracks":{"data":[{"id":"s1","type":"songs","attributes":{"name":"Intro","trackNumber":1,"discNumber":1,"hasLyrics":false}}]}}}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	now := time.Now()
	c := NewClient("")
	c.api = server.URL
	c.now = func() time.Time { return now }
	c.token = tokenCache{"eyJ0eXAi.fake.sig", now.Add(time.Hour)}
	c.userToken = "fiction"
	c.userRegion = "jp"

	// First fetch caches metadata only.
	if _, err := c.Fetch(t.Context(), Request{URL: website + "/us/album/55", Region: "us", User: "fiction", Lyrics: false}); err != nil {
		t.Fatal(err)
	}
	// Second fetch hits empty lyrics targets branch and caches empty lyrics map.
	if _, err := c.Fetch(t.Context(), Request{URL: website + "/us/album/55", Region: "us", User: "fiction", Lyrics: true}); err != nil {
		t.Fatal(err)
	}
	genAfterSecond := c.generation
	// Third fetch with same request must hit lyrics cache without bumping generation.
	if _, err := c.Fetch(t.Context(), Request{URL: website + "/us/album/55", Region: "us", User: "fiction", Lyrics: true}); err != nil {
		t.Fatal(err)
	}
	if c.generation != genAfterSecond {
		t.Fatalf("expected lyrics cache hit on third fetch, generation changed from %d to %d", genAfterSecond, c.generation)
	}
	if storefrontCalls.Load() != 0 || catalogCalls.Load() != 1 {
		t.Fatalf("unexpected network calls: storefront=%d catalog=%d", storefrontCalls.Load(), catalogCalls.Load())
	}
}

func TestFetchExtractsArtistIDAndContentRating(t *testing.T) {
	var gotRelate atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/storefronts/us":
			_, _ = fmt.Fprint(w, `{"data":[{"id":"us","attributes":{"defaultLanguageTag":"en-US","supportedLanguageTags":["en-US"]}}]}`)
		case "/v1/catalog/us/albums/1440881047":
			gotRelate.Store(r.URL.Query().Get("relate[songs]"))
			_, _ = fmt.Fprint(w, `{"data":[{"id":"1440881047","attributes":{"name":"DAMN.","artistName":"Kendrick Lamar"},"relationships":{"artists":{"data":[{"id":"368183298","type":"artists"}]},"tracks":{"data":[{"id":"1440881162","type":"songs","attributes":{"name":"BLOOD.","artistName":"Kendrick Lamar","contentRating":"explicit","trackNumber":1,"discNumber":1},"relationships":{"artists":{"data":[{"id":"472949623","type":"artists"}]}}},{"id":"1440881357","type":"songs","attributes":{"name":"DNA.","artistName":"Kendrick Lamar","contentRating":"clean","trackNumber":2,"discNumber":1}},{"id":"1440881362","type":"songs","attributes":{"name":"YAH.","artistName":"Kendrick Lamar","trackNumber":3,"discNumber":1}}]}}}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	now := time.Now()
	c := NewClient("")
	c.api = server.URL
	c.now = func() time.Time { return now }
	c.token = tokenCache{"eyJ0eXAi.fake.sig", now.Add(time.Hour)}

	a, err := c.Fetch(t.Context(), Request{URL: website + "/us/album/1440881047", Region: "us", Locale: "en-US"})
	if err != nil {
		t.Fatal(err)
	}
	if rel, _ := gotRelate.Load().(string); rel != "artists" {
		t.Fatalf("expected relate[songs]=artists, got %q", rel)
	}
	if a.ID != "1440881047" || len(a.Tracks) != 3 {
		t.Fatalf("unexpected album: %+v", a)
	}
	// Track 0 uses track-level artist ID and explicit rating.
	if a.Tracks[0].ID != "1440881162" || a.Tracks[0].ArtistID != "472949623" || a.Tracks[0].ContentRating != "explicit" {
		t.Fatalf("track 0 mismatch: %+v", a.Tracks[0])
	}
	// Track 1 falls back to album-level artist ID and preserves clean rating.
	if a.Tracks[1].ID != "1440881357" || a.Tracks[1].ArtistID != "368183298" || a.Tracks[1].ContentRating != "clean" {
		t.Fatalf("track 1 mismatch: %+v", a.Tracks[1])
	}
	// Track 2 has empty rating when absent.
	if a.Tracks[2].ContentRating != "" {
		t.Fatalf("track 2 expected empty ContentRating, got %q", a.Tracks[2].ContentRating)
	}
}

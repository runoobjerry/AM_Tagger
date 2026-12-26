package applemusic

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func newMatchTestClient(t *testing.T, apiHandler, searchHandler http.HandlerFunc) *Client {
	t.Helper()
	apiSrv := httptest.NewServer(apiHandler)
	t.Cleanup(apiSrv.Close)
	searchSrv := httptest.NewServer(searchHandler)
	t.Cleanup(searchSrv.Close)

	c := NewClient(t.TempDir())
	c.api = apiSrv.URL
	c.search = searchSrv.URL
	c.token = tokenCache{JWT: "eyJhbGciOiJFUzI1NiJ9.eyJleHAiOjQxMDI0NDQ4MDB9.sig", Expires: c.now().Add(time.Hour)}
	return c
}

func catalogAlbumJSON(id, name, artist string) string {
	return fmt.Sprintf(`{"data":[{"id":%q,"type":"albums","attributes":{"name":%q,"artistName":%q,"releaseDate":"2026-01-01","upc":"00602445868162"},"relationships":{"tracks":{"data":[{"id":"t1","type":"songs","attributes":{"name":"Track 1","artistName":%q,"trackNumber":1,"discNumber":1,"genreNames":["Pop"]}}]}}}]}`, id, name, artist, artist)
}

func TestMatchPriorityAndStrictExclusivity(t *testing.T) {
	t.Run("priority 1 uses ITUNESALBUMID directly", func(t *testing.T) {
		var mu sync.Mutex
		var apiPaths []string
		var searchCalled atomic.Bool
		c := newMatchTestClient(t,
			func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				apiPaths = append(apiPaths, r.URL.RequestURI())
				mu.Unlock()
				switch r.URL.Path {
				case "/v1/storefronts/us":
					_, _ = w.Write([]byte(`{"data":[{"attributes":{"defaultLanguageTag":"en-US","supportedLanguageTags":["en-US"]}}]}`))
				case "/v1/catalog/us/albums/111":
					_, _ = w.Write([]byte(catalogAlbumJSON("111", "By ID", "Artist A")))
				default:
					http.NotFound(w, r)
				}
			},
			func(w http.ResponseWriter, _ *http.Request) {
				searchCalled.Store(true)
				http.NotFound(w, nil)
			},
		)

		a, err := c.Match(t.Context(), Request{Region: "us", Locale: "en-US"}, MatchQuery{
			AlbumID: "111",
			UPC:     "602445868162",
			Artist:  "Artist A",
			Album:   "By ID",
		})
		if err != nil {
			t.Fatalf("Match failed: %v", err)
		}
		if a.ID != "111" || a.Name != "By ID" {
			t.Fatalf("unexpected album: %+v", a)
		}
		if searchCalled.Load() {
			t.Fatal("search API should not be called when ITUNESALBUMID is present")
		}
		mu.Lock()
		paths := slices.Clone(apiPaths)
		mu.Unlock()
		for _, p := range paths {
			if strings.Contains(p, "filter%5Bupc%5D") || strings.Contains(p, "filter[upc]") {
				t.Fatalf("UPC filter should not be called when ITUNESALBUMID is present: %s", p)
			}
		}
	})

	t.Run("priority 1 404 does not fall back to UPC or search", func(t *testing.T) {
		var upcCalled, searchCalled atomic.Bool
		c := newMatchTestClient(t,
			func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("filter[upc]") != "" {
					upcCalled.Store(true)
				}
				if r.URL.Path == "/v1/storefronts/us" {
					_, _ = w.Write([]byte(`{"data":[{"attributes":{"defaultLanguageTag":"en-US","supportedLanguageTags":["en-US"]}}]}`))
					return
				}
				http.NotFound(w, r)
			},
			func(w http.ResponseWriter, _ *http.Request) {
				searchCalled.Store(true)
				_, _ = w.Write([]byte(`{"resultCount":0,"results":[]}`))
			},
		)

		_, err := c.Match(t.Context(), Request{Region: "us", Locale: "en-US"}, MatchQuery{
			AlbumID: "999",
			UPC:     "602445868162",
			Artist:  "Artist A",
			Album:   "Album A",
		})
		if !errors.Is(err, ErrMatchNotFound) {
			t.Fatalf("got err=%v, want ErrMatchNotFound", err)
		}
		if upcCalled.Load() || searchCalled.Load() {
			t.Fatalf("unexpected fallback: upcCalled=%v searchCalled=%v", upcCalled.Load(), searchCalled.Load())
		}
	})

	t.Run("priority 2 uses UPC catalog directly without redundant album fetch", func(t *testing.T) {
		var gotUPC, gotInclude, gotLocale atomic.Value
		var searchCalled atomic.Bool
		var albumByIDLocales sync.Mutex
		var fetchedLocales []string
		c := newMatchTestClient(t,
			func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/storefronts/us":
					_, _ = w.Write([]byte(`{"data":[{"attributes":{"defaultLanguageTag":"en-US","supportedLanguageTags":["en-US"]}}]}`))
				case "/v1/catalog/us/albums":
					gotUPC.Store(r.URL.Query().Get("filter[upc]"))
					gotInclude.Store(r.URL.Query().Get("include[songs]"))
					gotLocale.Store(r.URL.Query().Get("l"))
					_, _ = w.Write([]byte(`{"data":[
						{"id":"201","type":"albums","attributes":{"name":"Clean","artistName":"Artist B","contentRating":""},"relationships":{"tracks":{"data":[{"id":"s1","type":"songs","attributes":{"name":"T1","trackNumber":1,"discNumber":1}}]}}},
						{"id":"202","type":"albums","attributes":{"name":"Full","artistName":"Artist B","contentRating":"explicit"},"relationships":{"tracks":{"data":[{"id":"s1","type":"songs","attributes":{"name":"T1","artistName":"Artist B","trackNumber":1,"discNumber":1,"genreNames":["Pop"]}},{"id":"s2","type":"songs","attributes":{"name":"T2","artistName":"Artist B","trackNumber":2,"discNumber":1,"genreNames":["Pop"]}}]}}}
					]}`))
				case "/v1/catalog/us/albums/202":
					albumByIDLocales.Lock()
					fetchedLocales = append(fetchedLocales, r.URL.Query().Get("l"))
					albumByIDLocales.Unlock()
					_, _ = w.Write([]byte(catalogAlbumJSON("202", "Full", "Artist B")))
				default:
					http.NotFound(w, r)
				}
			},
			func(_ http.ResponseWriter, _ *http.Request) {
				searchCalled.Store(true)
			},
		)

		// English locale matches storefront English default -> zero /albums/202 requests.
		a, err := c.Match(t.Context(), Request{Region: "us", Locale: "en-US"}, MatchQuery{
			UPC:        "6024-4586-8162",
			Artist:     "Artist B",
			Album:      "Full",
			TrackCount: 2,
		})
		if err != nil {
			t.Fatalf("Match (en-US) failed: %v", err)
		}
		if a.ID != "202" || a.Name != "Full" || len(a.Tracks) != 2 {
			t.Fatalf("unexpected album: %+v", a)
		}
		if got, _ := gotUPC.Load().(string); got != "602445868162,0602445868162,00602445868162" {
			t.Fatalf("unexpected filter[upc]: %q", got)
		}
		if got, _ := gotInclude.Load().(string); got != "credits" {
			t.Fatalf("expected include[songs]=credits, got %q", got)
		}
		if got, _ := gotLocale.Load().(string); got != "en-US" {
			t.Fatalf("expected l=en-US on UPC query, got %q", got)
		}
		albumByIDLocales.Lock()
		if len(fetchedLocales) != 0 {
			albumByIDLocales.Unlock()
			t.Fatalf("expected no /albums/202 request for en-US, got locales %v", fetchedLocales)
		}
		albumByIDLocales.Unlock()

		// Non-English locale -> only fetches en-US on /albums/202 for English credits, never repeats zh-Hans-CN.
		a, err = c.Match(t.Context(), Request{Region: "us", Locale: "zh-Hans-CN"}, MatchQuery{
			UPC:        "6024-4586-8162",
			TrackCount: 2,
		})
		if err != nil {
			t.Fatalf("Match (zh-Hans-CN) failed: %v", err)
		}
		if a.ID != "202" || a.CreditsUnavailable {
			t.Fatalf("unexpected album (zh-Hans-CN): %+v", a)
		}
		if got, _ := gotLocale.Load().(string); got != "zh-Hans-CN" {
			t.Fatalf("expected l=zh-Hans-CN on UPC query, got %q", got)
		}
		albumByIDLocales.Lock()
		gotByID := slices.Clone(fetchedLocales)
		albumByIDLocales.Unlock()
		if !slices.Equal(gotByID, []string{"en-US"}) {
			t.Fatalf("expected /albums/202 fetched only for en-US credits, got %v", gotByID)
		}
		if searchCalled.Load() {
			t.Fatal("search API should not be called when UPC is present")
		}
	})

	t.Run("priority 2 empty UPC data does not fall back to search", func(t *testing.T) {
		var searchCalled atomic.Bool
		c := newMatchTestClient(t,
			func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/catalog/us/albums" {
					_, _ = w.Write([]byte(`{"data":[]}`))
					return
				}
				http.NotFound(w, r)
			},
			func(_ http.ResponseWriter, _ *http.Request) {
				searchCalled.Store(true)
			},
		)

		_, err := c.Match(t.Context(), Request{Region: "us", Locale: "en-US"}, MatchQuery{
			UPC:    "602445868162",
			Artist: "Artist B",
			Album:  "Album B",
		})
		if !errors.Is(err, ErrMatchNotFound) {
			t.Fatalf("got err=%v, want ErrMatchNotFound", err)
		}
		if searchCalled.Load() {
			t.Fatal("search API should not be called when UPC is present")
		}
	})

	t.Run("priority 3 iTunes search exact and suffix matching", func(t *testing.T) {
		var gotQuery atomic.Value
		c := newMatchTestClient(t,
			func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/storefronts/jp":
					_, _ = w.Write([]byte(`{"data":[{"attributes":{"defaultLanguageTag":"ja-JP","supportedLanguageTags":["ja-JP","en-US"]}}]}`))
				case "/v1/catalog/jp/albums/303":
					_, _ = w.Write([]byte(catalogAlbumJSON("303", "Midnight (Deluxe)", "Aimer & Guest")))
				default:
					http.NotFound(w, r)
				}
			},
			func(w http.ResponseWriter, r *http.Request) {
				gotQuery.Store(r.URL.RawQuery)
				if r.URL.Query().Get("lang") != "" || r.URL.Query().Get("attribute") != "" {
					t.Errorf("unexpected lang/attribute query params: %s", r.URL.RawQuery)
				}
				_, _ = w.Write([]byte(`{"resultCount":3,"results":[
					{"wrapperType":"collection","collectionType":"Album","collectionId":301,"artistName":"Other Artist","collectionName":"Midnight","trackCount":10,"collectionExplicitness":"explicit"},
					{"wrapperType":"collection","collectionType":"Album","collectionId":302,"artistName":"Aimer, Guest","collectionName":"Midnight (Deluxe)","trackCount":10,"collectionExplicitness":"notExplicit"},
					{"wrapperType":"collection","collectionType":"Album","collectionId":303,"artistName":"Aimer & Guest","collectionName":"Midnight (Deluxe)","trackCount":12,"collectionExplicitness":"explicit"}
				]}`))
			},
		)

		a, err := c.Match(t.Context(), Request{Region: "jp", Locale: "en-US"}, MatchQuery{
			Artist:     "Aimer",
			Album:      "Midnight",
			TrackCount: 12,
		})
		if err != nil {
			t.Fatalf("Match failed: %v", err)
		}
		if a.ID != "303" {
			t.Fatalf("got album ID %q, want 303", a.ID)
		}
		qStr, _ := gotQuery.Load().(string)
		if !strings.Contains(qStr, "country=jp") || !strings.Contains(qStr, "entity=album") || !strings.Contains(qStr, "media=music") {
			t.Fatalf("unexpected search query: %s", qStr)
		}
	})

	t.Run("priority 3 rejects unrelated results and priority 4 fails when empty", func(t *testing.T) {
		c := newMatchTestClient(t,
			func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) },
			func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`{"resultCount":1,"results":[{"wrapperType":"collection","collectionId":401,"artistName":"Different","collectionName":"Unrelated","trackCount":8}]}`))
			},
		)

		if _, err := c.Match(t.Context(), Request{Region: "us"}, MatchQuery{Artist: "Artist X", Album: "Album Y"}); !errors.Is(err, ErrMatchNotFound) {
			t.Fatalf("expected ErrMatchNotFound for unrelated search result, got %v", err)
		}
		if _, err := c.Match(t.Context(), Request{Region: "us"}, MatchQuery{Album: "Only Album"}); !errors.Is(err, ErrMatchNotFound) {
			t.Fatalf("expected ErrMatchNotFound when artist missing, got %v", err)
		}
		if _, err := c.Match(t.Context(), Request{Region: "us"}, MatchQuery{}); !errors.Is(err, ErrMatchNotFound) {
			t.Fatalf("expected ErrMatchNotFound for empty query, got %v", err)
		}
	})

	t.Run("invalid region returns ErrRegion instead of ErrLink", func(t *testing.T) {
		c := newMatchTestClient(t,
			func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) },
			func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) },
		)
		if _, err := c.Match(t.Context(), Request{Region: "invalid"}, MatchQuery{AlbumID: "111"}); !errors.Is(err, ErrRegion) {
			t.Fatalf("expected ErrRegion for invalid region, got %v", err)
		}
	})
}

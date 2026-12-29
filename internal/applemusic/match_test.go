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

	c := NewClient("")
	c.api = apiSrv.URL
	c.search = searchSrv.URL
	c.token = tokenCache{JWT: "eyJhbGciOiJFUzI1NiJ9.eyJleHAiOjQxMDI0NDQ4MDB9.sig", Expires: c.now().Add(time.Hour)}
	return c
}

func catalogAlbumJSON(id, name, artist string) string {
	return fmt.Sprintf(`{"data":[{"id":%q,"type":"albums","attributes":{"name":%q,"artistName":%q,"releaseDate":"2026-01-01","upc":"00602445868162"},"relationships":{"tracks":{"data":[{"id":"t1","type":"songs","attributes":{"name":"Track 1","artistName":%q,"trackNumber":1,"discNumber":1,"genreNames":["Pop"]}}]}}}]}`, id, name, artist, artist)
}

func TestMatchPriorityAndFallback(t *testing.T) {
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
				case "/v1/catalog/us/albums/112":
					w.WriteHeader(http.StatusServiceUnavailable)
				default:
					http.NotFound(w, r)
				}
			},
			func(w http.ResponseWriter, _ *http.Request) {
				searchCalled.Store(true)
				http.NotFound(w, nil)
			},
		)

		r := Request{Region: "us", Locale: "en-US"}
		q := MatchQuery{
			AlbumID: "111",
			UPC:     "602445868162",
			Artist:  "Artist A",
			Album:   "By ID",
		}
		a, err := c.Match(t.Context(), r, q)
		if err != nil {
			t.Fatalf("Match failed: %v", err)
		}
		if a.ID != "111" || a.Name != "By ID" {
			t.Fatalf("unexpected album: %+v", a)
		}
		q.AlbumID = "112"
		if _, err := c.Match(t.Context(), r, q); !errors.Is(err, ErrServiceUnavailable) {
			t.Fatalf("got err=%v, want ErrServiceUnavailable", err)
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

	t.Run("missing album ID falls back to UPC", func(t *testing.T) {
		var idCalled, searchCalled atomic.Bool
		c := newMatchTestClient(t,
			func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/catalog/us/albums/999":
					idCalled.Store(true)
					http.NotFound(w, r)
				case "/v1/catalog/us/albums":
					if !idCalled.Load() || r.URL.Query().Get("filter[upc]") == "" {
						t.Errorf("expected filtered UPC lookup after the ID lookup, got %s", r.URL.RequestURI())
					}
					_, _ = w.Write([]byte(catalogAlbumJSON("202", "Album A", "Artist A")))
				case "/v1/storefronts/us":
					_, _ = w.Write([]byte(`{"data":[{"attributes":{"defaultLanguageTag":"en-US","supportedLanguageTags":["en-US"]}}]}`))
				default:
					http.NotFound(w, r)
				}
			},
			func(w http.ResponseWriter, _ *http.Request) {
				searchCalled.Store(true)
				_, _ = w.Write([]byte(`{"resultCount":0,"results":[]}`))
			},
		)

		a, err := c.Match(t.Context(), Request{Region: "us", Locale: "en-US"}, MatchQuery{
			AlbumID: "999",
			UPC:     "602445868162",
			Artist:  "Artist A",
			Album:   "Album A",
		})
		if err != nil {
			t.Fatalf("Match failed: %v", err)
		}
		if a.ID != "202" || searchCalled.Load() {
			t.Fatalf("expected album 202 via UPC, got ID %q, search called=%v", a.ID, searchCalled.Load())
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

	t.Run("empty ID and UPC results fall back to artist and album search", func(t *testing.T) {
		var idCalled, upcCalled atomic.Bool
		c := newMatchTestClient(t,
			func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/catalog/us/albums/999":
					idCalled.Store(true)
					_, _ = w.Write([]byte(`{"data":[]}`))
				case "/v1/catalog/us/albums":
					if !idCalled.Load() || r.URL.Query().Get("filter[upc]") == "" {
						t.Errorf("expected filtered UPC lookup after the ID lookup, got %s", r.URL.RequestURI())
					}
					upcCalled.Store(true)
					_, _ = w.Write([]byte(`{"data":[]}`))
				case "/v1/catalog/us/albums/303":
					_, _ = w.Write([]byte(catalogAlbumJSON("303", "Album B", "Artist B")))
				case "/v1/storefronts/us":
					_, _ = w.Write([]byte(`{"data":[{"attributes":{"defaultLanguageTag":"en-US","supportedLanguageTags":["en-US"]}}]}`))
				default:
					http.NotFound(w, r)
				}
			},
			func(w http.ResponseWriter, r *http.Request) {
				if term := r.URL.Query().Get("term"); !upcCalled.Load() || term != "Artist B Album B" {
					t.Errorf("expected artist and album search after the UPC lookup, got term %q", term)
				}
				_, _ = w.Write([]byte(`{"results":[{"wrapperType":"collection","collectionId":303,"artistName":"Artist B","collectionName":"Album B"}]}`))
			},
		)

		a, err := c.Match(t.Context(), Request{Region: "us", Locale: "en-US"}, MatchQuery{
			AlbumID: "999",
			UPC:     "602445868162",
			Artist:  "Artist B",
			Album:   "Album B",
		})
		if err != nil {
			t.Fatalf("Match failed: %v", err)
		}
		if a.ID != "303" {
			t.Fatalf("got album ID %q, want 303", a.ID)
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
			AlbumID:    "invalid",
			UPC:        "invalid",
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

	t.Run("album-only search rejects unrelated results and requires an album name", func(t *testing.T) {
		r := Request{Region: "us", Locale: "en-US"}
		c := newMatchTestClient(t,
			func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/storefronts/us":
					_, _ = w.Write([]byte(`{"data":[{"attributes":{"defaultLanguageTag":"en-US","supportedLanguageTags":["en-US"]}}]}`))
				case "/v1/catalog/us/albums/402":
					_, _ = w.Write([]byte(catalogAlbumJSON("402", "Only Album", "Artist B")))
				default:
					http.NotFound(w, r)
				}
			},
			func(w http.ResponseWriter, r *http.Request) {
				switch term := r.URL.Query().Get("term"); term {
				case "Artist X Album Y", "Only Album":
					_, _ = w.Write([]byte(`{"results":[
						{"wrapperType":"collection","collectionId":401,"artistName":"Different","collectionName":"Unrelated","trackCount":8},
						{"wrapperType":"collection","collectionId":402,"artistName":"Artist B","collectionName":"Only Album","trackCount":8}
					]}`))
				default:
					t.Errorf("unexpected search term %q", term)
					http.NotFound(w, r)
				}
			},
		)

		if _, err := c.Match(t.Context(), r, MatchQuery{Artist: "Artist X", Album: "Album Y"}); !errors.Is(err, ErrMatchNotFound) {
			t.Fatalf("expected ErrMatchNotFound for unrelated search result, got %v", err)
		}
		a, err := c.Match(t.Context(), r, MatchQuery{Album: "Only Album", Artist: "  "})
		if err != nil {
			t.Fatalf("album-only search failed: %v", err)
		}
		if a.ID != "402" {
			t.Fatalf("got album ID %q, want 402", a.ID)
		}
		if _, err := c.Match(t.Context(), r, MatchQuery{Artist: "Artist X", Album: "  "}); !errors.Is(err, ErrMatchNotFound) {
			t.Fatalf("expected ErrMatchNotFound when album is missing, got %v", err)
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

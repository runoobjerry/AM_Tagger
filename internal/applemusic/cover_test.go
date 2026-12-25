package applemusic

import (
	"errors"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDownloadCover(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("missing User-Agent header")
		}
		if r.Header.Get("Authorization") != "" || r.Header.Get("Media-User-Token") != "" {
			t.Errorf("unexpected auth header on cover request: %v", r.Header)
		}
		paths = append(paths, r.URL.Path)
		if err := jpeg.Encode(w, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()

	c := NewClient("")
	tpl := server.URL + "/{w}x{h}.{f}"
	for _, tc := range []struct {
		w, h, maxSide int
		want          string
	}{
		{3000, 3000, 640, "/640x640.jpg"},
		{3000, 2000, 640, "/640x426.jpg"},
		{2000, 3000, 640, "/426x640.jpg"},
		{400, 300, 640, "/400x300.jpg"},
		{3000, 2000, 0, "/3000x2000.jpg"},
	} {
		data, err := c.DownloadCover(t.Context(), Artwork{URL: tpl, Width: tc.w, Height: tc.h}, tc.maxSide)
		if err != nil {
			t.Fatal(err)
		}
		if len(data) == 0 {
			t.Fatal("empty cover bytes")
		}
		if got := paths[len(paths)-1]; got != tc.want {
			t.Fatalf("got %s, want %s", got, tc.want)
		}
	}

	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = jpeg.Encode(w, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil)
	}))
	defer other.Close()

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/status":
			http.Error(w, "missing", http.StatusNotFound)
		case "/corrupt":
			_, _ = w.Write([]byte("not a jpeg"))
		case "/redirect":
			http.Redirect(w, r, other.URL+"/cover.jpg", http.StatusFound)
		}
	}))
	defer bad.Close()

	for _, path := range []string{"/status", "/corrupt", "/redirect"} {
		_, err := c.DownloadCover(t.Context(), Artwork{URL: bad.URL + path, Width: 2, Height: 2}, 0)
		if !errors.Is(err, ErrCover) {
			t.Fatalf("%s: expected ErrCover, got %v", path, err)
		}
	}
}

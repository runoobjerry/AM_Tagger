package media

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// FormatInfo describes a supported audio format for UI filters and display.
type FormatInfo struct {
	Name       string
	Extensions []string
}

// TagUpdate is the format-independent set of metadata changes to apply to an audio file.
type TagUpdate struct {
	Title           string
	Artists         []string
	Album           string
	AlbumArtists    []string
	Composers       []string
	Genre           string
	Date            string
	HasTrack        bool
	Track           int
	TrackTotal      int
	HasDisc         bool
	Disc            int
	DiscTotal       int
	ISRC            string
	UPC             string
	Label           string
	Copyright       string
	Advisory        string
	ITunesAlbumID   string
	ITunesCatalogID string
	ITunesArtistID  string
	Lyrics          string
	Credits         map[string][]string
	Cover           []byte
	Clear           bool
	M4ASingleValue  bool
}

func (u TagUpdate) hasEdits() bool {
	return u.Clear ||
		len(u.Cover) > 0 ||
		u.Title != "" ||
		len(u.Artists) > 0 ||
		u.Album != "" ||
		len(u.AlbumArtists) > 0 ||
		len(u.Composers) > 0 ||
		u.Genre != "" ||
		u.Date != "" ||
		u.HasTrack ||
		u.HasDisc ||
		u.ISRC != "" ||
		u.UPC != "" ||
		u.Label != "" ||
		u.Copyright != "" ||
		u.Advisory != "" ||
		u.ITunesAlbumID != "" ||
		u.ITunesCatalogID != "" ||
		u.ITunesArtistID != "" ||
		u.Lyrics != "" ||
		len(u.Credits) > 0
}

type writeRequest struct {
	root          *os.Root
	stage         *os.Root
	oldName       string
	stageName     string
	wantInfo      os.FileInfo
	update        TagUpdate
	beforeInPlace func() error
}

type formatHandler interface {
	readTags(path string) (map[string][]string, error)
	writeAudio(req writeRequest) (inPlace bool, staged os.FileInfo, err error)
}

type registeredFormat struct {
	info    FormatInfo
	handler formatHandler
	upcKeys []string
}

var registeredFormats = []registeredFormat{
	{
		info:    FormatInfo{Name: "M4A", Extensions: []string{"m4a"}},
		handler: mp4Format{},
		upcKeys: []string{"UPC", "BARCODE"},
	},
	{
		info:    FormatInfo{Name: "FLAC", Extensions: []string{"flac"}},
		handler: flacFormat{},
		upcKeys: []string{"BARCODE", "UPC"},
	},
}

// SupportedFormats returns metadata for all registered audio formats in registration order.
func SupportedFormats() []FormatInfo {
	out := make([]FormatInfo, len(registeredFormats))
	for i, f := range registeredFormats {
		out[i] = FormatInfo{
			Name:       f.info.Name,
			Extensions: slices.Clone(f.info.Extensions),
		}
	}
	return out
}

// SupportedExtensions returns all registered audio file extensions (lowercase, without leading dot).
func SupportedExtensions() []string {
	var out []string
	for _, f := range registeredFormats {
		out = append(out, f.info.Extensions...)
	}
	return out
}

func lookupFormat(name string) (registeredFormat, bool) {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	if ext == "" {
		return registeredFormat{}, false
	}
	for _, f := range registeredFormats {
		if slices.Contains(f.info.Extensions, ext) {
			return f, true
		}
	}
	return registeredFormat{}, false
}

func supported(name string) bool {
	_, ok := lookupFormat(name)
	return ok
}

package applemusic

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

var ErrMatchNotFound = errors.New("no matching Apple Music album found")

type MatchQuery struct {
	AlbumID    string
	UPC        string
	Artist     string
	Album      string
	TrackCount int
}

// Match resolves an Apple Music album from local file metadata in strict
// priority order (ITUNESALBUMID -> UPC -> Artist + Album via iTunes Search)
// and returns the full album metadata via the shared fetch and cache pipeline.
func (c *Client) Match(ctx context.Context, r Request, q MatchQuery) (*Album, error) {
	if !region.MatchString(r.Region) {
		return nil, ErrRegion
	}
	id := strings.TrimSpace(q.AlbumID)
	upc := strings.TrimSpace(q.UPC)
	artist := strings.TrimSpace(q.Artist)
	album := strings.TrimSpace(q.Album)

	var resolvedID string
	var preloaded *resource
	var err error
	switch {
	case id != "":
		if !albumID.MatchString(id) {
			return nil, ErrMatchNotFound
		}
		resolvedID = id
	case upc != "":
		var local resource
		local, err = c.catalogByUPC(ctx, r.Region, r.Locale, upc, q.TrackCount)
		if err == nil {
			resolvedID = local.ID
			preloaded = &local
		}
	case artist != "" && album != "":
		resolvedID, err = c.resolveBySearch(ctx, r.Region, artist, album, q.TrackCount)
	default:
		return nil, ErrMatchNotFound
	}
	if err != nil {
		return nil, err
	}

	a, err := c.fetchResolved(ctx, r, resolvedID, preloaded)
	if errors.Is(err, statusError(http.StatusNotFound)) {
		return nil, ErrMatchNotFound
	}
	return a, err
}

func upcCandidates(raw string) []string {
	var b strings.Builder
	for _, r := range raw {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	digits := b.String()
	if digits == "" {
		return nil
	}
	out := []string{digits}
	trimmed := strings.TrimLeft(digits, "0")
	if trimmed != "" && len(trimmed) <= 14 {
		for _, width := range []int{12, 13, 14} {
			if len(trimmed) <= width {
				cand := strings.Repeat("0", width-len(trimmed)) + trimmed
				if !slices.Contains(out, cand) {
					out = append(out, cand)
				}
			}
		}
	}
	return out
}

func (c *Client) catalogByUPC(ctx context.Context, sf, locale, rawUPC string, wantTracks int) (resource, error) {
	candidates := upcCandidates(rawUPC)
	if len(candidates) == 0 {
		return resource{}, ErrMatchNotFound
	}
	pageQ := url.Values{}
	if locale != "" {
		pageQ.Set("l", locale)
	}
	pageQ.Set("include[songs]", "credits")
	pageQ.Set("relate[songs]", "artists")
	q := maps.Clone(pageQ)
	q.Set("filter[upc]", strings.Join(candidates, ","))
	address := c.api + "/v1/catalog/" + sf + "/albums?" + q.Encode()

	picked, err := c.fetchAlbumPages(ctx, "", address, pageQ, wantTracks, c.apiDecode)
	if err != nil {
		if errors.Is(err, statusError(http.StatusNotFound)) {
			return resource{}, ErrMatchNotFound
		}
		return resource{}, err
	}
	if picked.ID == "" {
		return resource{}, ErrMatchNotFound
	}
	return picked, nil
}

type itunesSearchResponse struct {
	Results []searchResult `json:"results"`
}

type searchResult struct {
	WrapperType            string `json:"wrapperType"`
	CollectionID           int64  `json:"collectionId"`
	ArtistName             string `json:"artistName"`
	CollectionName         string `json:"collectionName"`
	TrackCount             int    `json:"trackCount"`
	CollectionExplicitness string `json:"collectionExplicitness"`
	ContentAdvisoryRating  string `json:"contentAdvisoryRating"`
}

func (c *Client) resolveBySearch(ctx context.Context, sf, artist, album string, wantTracks int) (string, error) {
	q := url.Values{}
	q.Set("media", "music")
	q.Set("entity", "album")
	q.Set("country", sf)
	q.Set("limit", "25")
	q.Set("term", artist+" "+album)
	address := c.search + "/search?" + q.Encode()

	var res itunesSearchResponse
	if err := c.decode(ctx, address, "", "", &res); err != nil {
		return "", err
	}
	id, ok := pickSearchResult(res.Results, artist, album, wantTracks)
	if !ok {
		return "", ErrMatchNotFound
	}
	return strconv.FormatInt(id, 10), nil
}

func pickSearchResult(results []searchResult, artist, album string, wantTracks int) (int64, bool) {
	wantAlbum := normalizeMatchText(album)
	wantAlbumBase := normalizeMatchText(stripAlbumSuffix(album))
	wantArtist := normalizeMatchText(artist)
	if wantAlbum == "" || wantArtist == "" {
		return 0, false
	}
	wantArtists := splitArtists(artist)

	var exact, base []searchResult
	for _, r := range results {
		if r.WrapperType != "collection" || r.CollectionID <= 0 {
			continue
		}
		if !artistMatches(r.ArtistName, wantArtist, wantArtists) {
			continue
		}
		gotAlbum := normalizeMatchText(r.CollectionName)
		if gotAlbum == wantAlbum {
			exact = append(exact, r)
			continue
		}
		if wantAlbumBase != "" && normalizeMatchText(stripAlbumSuffix(r.CollectionName)) == wantAlbumBase {
			base = append(base, r)
		}
	}

	tier := exact
	if len(tier) == 0 {
		tier = base
	}
	if len(tier) == 0 {
		return 0, false
	}

	if wantTracks > 0 {
		var matched []searchResult
		for _, r := range tier {
			if r.TrackCount == wantTracks {
				matched = append(matched, r)
			}
		}
		if len(matched) > 0 {
			tier = matched
		}
	}
	for _, r := range tier {
		if strings.EqualFold(r.CollectionExplicitness, "explicit") || strings.EqualFold(r.ContentAdvisoryRating, "explicit") {
			return r.CollectionID, true
		}
	}
	return tier[0].CollectionID, true
}

func normalizeMatchText(s string) string {
	var b strings.Builder
	space := true
	for _, r := range s {
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		}
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
			if !space {
				b.WriteByte(' ')
				space = true
			}
			continue
		}
		b.WriteRune(unicode.ToLower(r))
		space = false
	}
	return strings.TrimSpace(b.String())
}

var (
	trailingTypeRe    = regexp.MustCompile(`(?i)\s*[-–—]\s*(single|ep|album)\s*$`)
	trailingBracketRe = regexp.MustCompile(`\s*(?:\([^()]*\)|\[[^\[\]]*\]|（[^（）]*）|【[^【】]*】)\s*$`)
	artistSplitRe     = regexp.MustCompile(`(?i)(?:\s*(?:,|&|/|、|×)\s*|\s+(?:feat\.?|ft\.?|featuring|with|and)\s+)`)
)

func stripAlbumSuffix(s string) string {
	cur := strings.TrimSpace(s)
	for {
		next := strings.TrimSpace(trailingTypeRe.ReplaceAllString(cur, ""))
		if next != cur && next != "" {
			cur = next
			continue
		}
		next = strings.TrimSpace(trailingBracketRe.ReplaceAllString(cur, ""))
		if next != cur && next != "" {
			cur = next
			continue
		}
		return cur
	}
}

func splitArtists(s string) []string {
	parts := artistSplitRe.Split(s, -1)
	var out []string
	for _, p := range parts {
		if n := normalizeMatchText(p); n != "" && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

func artistMatches(got, wantNorm string, wantTokens []string) bool {
	ng := normalizeMatchText(got)
	if ng == "" {
		return false
	}
	if ng == wantNorm {
		return true
	}
	gt := splitArtists(got)
	if len(gt) == 0 || len(wantTokens) == 0 {
		return false
	}
	subset := func(sub, sup []string) bool {
		for _, x := range sub {
			if !slices.Contains(sup, x) {
				return false
			}
		}
		return true
	}
	return subset(wantTokens, gt) || subset(gt, wantTokens)
}

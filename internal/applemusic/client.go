package applemusic

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"
)

type (
	Request struct {
		URL, Region, Locale, User string
		Lyrics                    bool
	}
	metaKey   struct{ ID, Region, Locale string }
	metaEntry struct {
		key     metaKey
		expires time.Time
		album   *Album
	}
	lyricsKey   struct{ ID, User string }
	lyricsEntry struct {
		key     lyricsKey
		expires time.Time
		lyrics  map[string]Lyrics
	}
)

type Artwork struct {
	URL           string
	Width, Height int
}

type Album struct {
	ID, Name, Artist, Date, UPC, Label, Copyright string
	CreditsUnavailable, LyricsUnavailable         bool
	Artwork                                       Artwork
	Tracks                                        []Track
}

type Track struct {
	ID, Title, Artist, Composer, Genre, Date, ISRC string
	Number, Total, Disc, Discs                     int
	Video                                          bool
	Credits                                        map[string][]string
	Lyrics                                         Lyrics
}

var (
	albumPath = regexp.MustCompile(`^/([a-z]{2})/album/(?:[^/]+/)?([0-9]+)/?$`)
	ErrLink   = errors.New("invalid Apple Music album URL")
)

func ParseURL(link string) (string, string, error) {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || u.Scheme != "https" || (u.Host != "music.apple.com" && u.Host != "beta.music.apple.com") || u.User != nil {
		return "", "", ErrLink
	}
	m := albumPath.FindStringSubmatch(u.Path)
	if m == nil {
		return "", "", ErrLink
	}
	return m[1], m[2], nil
}

// Fetch returns an immutable album using separate metadata and lyrics caches.
func (c *Client) Fetch(ctx context.Context, r Request) (*Album, error) {
	sf, id, err := ParseURL(r.URL)
	if err != nil {
		return nil, err
	}
	if r.Region == "" {
		r.Region = sf
	}
	if !region.MatchString(r.Region) {
		return nil, ErrLink
	}
	mk := metaKey{ID: id, Region: r.Region, Locale: r.Locale}
	lk := lyricsKey{ID: id, User: strings.TrimSpace(r.User)}
	base, trackLyrics, gen := c.lookupCache(mk, lk, r.Lyrics)

	needMeta := base == nil
	needLyrics := r.Lyrics && lk.User != "" && trackLyrics == nil
	if needMeta || needLyrics {
		fetchedMeta, fetchedLyrics, err := c.fetchMissing(ctx, r, mk, lk, needMeta, needLyrics, gen)
		if err != nil {
			return nil, err
		}
		if needMeta {
			base = fetchedMeta
		}
		if fetchedLyrics != nil {
			trackLyrics = fetchedLyrics
		}
	}

	if !r.Lyrics {
		return base, nil
	}
	if trackLyrics == nil {
		out := *base
		out.LyricsUnavailable = true
		return &out, nil
	}
	return withLyrics(base, trackLyrics), nil
}

func (c *Client) lookupCache(mk metaKey, lk lyricsKey, wantLyrics bool) (*Album, map[string]Lyrics, uint64) {
	now := c.now()
	var base *Album
	var trackLyrics map[string]Lyrics
	var cleared bool

	c.mu.Lock()
	if c.lastMeta != nil && c.lastMeta.key == mk && now.Before(c.lastMeta.expires) {
		base = c.lastMeta.album
	} else if c.lastMeta != nil {
		c.lastMeta = nil
		cleared = true
	}
	if wantLyrics && lk.User != "" {
		if c.lastLyrics != nil && c.lastLyrics.key == lk && now.Before(c.lastLyrics.expires) {
			trackLyrics = c.lastLyrics.lyrics
		} else if c.lastLyrics != nil {
			c.lastLyrics = nil
			cleared = true
		}
	} else if c.lastLyrics != nil && (lk.User == "" || c.lastLyrics.key.ID != lk.ID) {
		c.lastLyrics = nil
		cleared = true
	}
	var gen uint64
	if cleared || base == nil || (wantLyrics && lk.User != "" && trackLyrics == nil) {
		c.generation++
		gen = c.generation
	}
	c.mu.Unlock()
	return base, trackLyrics, gen
}

func (c *Client) fetchMissing(ctx context.Context, r Request, mk metaKey, lk lyricsKey, needMeta, needLyrics bool, gen uint64) (*Album, map[string]Lyrics, error) {
	if _, err := c.public(ctx); err != nil {
		return nil, nil, err
	}
	var local, en, sub resource
	var reuseLocal, creditsUnavailable, subOK bool
	group, gctx := errgroup.WithContext(ctx)
	if needMeta {
		group.Go(func() error {
			var err error
			local, err = c.catalog(gctx, "", r.Region, r.Locale, lk.ID)
			return err
		})
		group.Go(func() error {
			loc, err := c.englishLocale(gctx, r.Region)
			if err != nil {
				creditsUnavailable = true
				return nil //nolint:nilerr // degrade by omitting English credits without aborting the main fetch
			}
			if strings.EqualFold(r.Locale, loc.tag) || (r.Locale == "" && loc.isDefault) {
				reuseLocal = true
				return nil
			}
			result, err := c.catalog(gctx, "", r.Region, loc.tag, lk.ID)
			if err != nil {
				creditsUnavailable = true
				return nil //nolint:nilerr // degrade by omitting English credits without aborting the main fetch
			}
			en = result
			return nil
		})
	}
	if needLyrics {
		group.Go(func() error {
			sf := c.storefront(gctx, lk.User, false)
			if sf == "" {
				return nil
			}
			result, err := c.catalog(gctx, lk.User, sf, "", lk.ID)
			if err == nil {
				sub = result
				subOK = true
			} else if errors.Is(err, statusError(http.StatusUnauthorized)) || errors.Is(err, statusError(http.StatusForbidden)) {
				c.clearStorefront(lk.User)
			}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, nil, err
	}
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}

	var base *Album
	if needMeta {
		if reuseLocal {
			en = local
		}
		base = mergeAlbum(local, en)
		base.CreditsUnavailable = creditsUnavailable
		if !creditsUnavailable {
			c.mu.Lock()
			if gen == c.generation {
				c.lastMeta = &metaEntry{mk, c.now().Add(10 * time.Minute), base}
			}
			c.mu.Unlock()
		}
	}
	var trackLyrics map[string]Lyrics
	if needLyrics && subOK {
		trackLyrics = parseAlbumLyrics(sub)
		c.mu.Lock()
		if gen == c.generation {
			c.lastLyrics = &lyricsEntry{lk, c.now().Add(10 * time.Minute), trackLyrics}
		}
		c.mu.Unlock()
	}
	return base, trackLyrics, nil
}

type collection struct {
	Data []resource
	Next string
}

type resource struct {
	ID, Type   string
	Attributes struct {
		Name, ArtistName, ReleaseDate, RecordLabel, Copyright, UPC, ComposerName, ISRC, TTML string
		GenreNames, RoleNames                                                                []string
		Artwork                                                                              Artwork
		TrackNumber, DiscNumber                                                              int
	}
	Relationships map[string]collection
}

func (c *Client) ClearCache() {
	c.mu.Lock()
	c.lastMeta = nil
	c.lastLyrics = nil
	c.generation++
	c.mu.Unlock()
}

func (c *Client) catalog(ctx context.Context, user, sf, locale, id string) (resource, error) {
	q := url.Values{}
	if locale != "" {
		q.Set("l", locale)
	}
	if user != "" {
		q.Set("include[songs]", "lyrics")
	} else {
		q.Set("include[songs]", "credits")
	}
	address := c.api + "/v1/catalog/" + sf + "/albums/" + id + "?" + q.Encode()
	var album resource
	var tracks collection
	for page := 0; ; page++ {
		var res collection
		if err := c.apiDecode(ctx, address, user, &res); err != nil {
			return resource{}, err
		}
		if len(res.Data) == 0 {
			return resource{}, ErrRequest
		}
		if page == 0 {
			album = res.Data[0]
			tracks = album.Relationships["tracks"]
		} else {
			tracks.Data = append(tracks.Data, res.Data...)
			tracks.Next = res.Next
		}
		if tracks.Next == "" {
			break
		}
		next, err := url.Parse(tracks.Next)
		if err != nil || !strings.HasPrefix(next.Path, "/v1/catalog/") || page >= 99 {
			return resource{}, ErrRequest
		}
		params := next.Query()
		maps.Copy(params, q)
		address = c.api + next.EscapedPath() + "?" + params.Encode()
	}
	if len(tracks.Data) == 0 {
		return resource{}, ErrRequest
	}
	album.Relationships["tracks"] = tracks
	return album, nil
}

func isEnglishTag(tag string) bool {
	return strings.EqualFold(tag, "en") || strings.HasPrefix(strings.ToLower(tag), "en-")
}

func (c *Client) englishLocale(ctx context.Context, sf string) (storefrontLocale, error) {
	c.mu.Lock()
	if loc, ok := c.locales[sf]; ok {
		c.mu.Unlock()
		return loc, nil
	}
	c.mu.Unlock()
	var res struct {
		Data []struct {
			Attributes struct {
				DefaultLanguageTag    string   `json:"defaultLanguageTag"`
				SupportedLanguageTags []string `json:"supportedLanguageTags"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if err := c.apiDecode(ctx, c.api+"/v1/storefronts/"+sf, "", &res); err != nil {
		return storefrontLocale{}, err
	}
	if len(res.Data) == 0 {
		return storefrontLocale{}, ErrRequest
	}
	attrs := res.Data[0].Attributes
	var found storefrontLocale
	if isEnglishTag(attrs.DefaultLanguageTag) {
		found = storefrontLocale{tag: attrs.DefaultLanguageTag, isDefault: true}
	} else {
		for _, tag := range attrs.SupportedLanguageTags {
			if isEnglishTag(tag) {
				found = storefrontLocale{tag: tag}
				break
			}
		}
	}
	if found.tag == "" {
		return storefrontLocale{}, ErrRequest
	}
	c.mu.Lock()
	if c.locales == nil {
		c.locales = map[string]storefrontLocale{}
	}
	c.locales[sf] = found
	c.mu.Unlock()
	return found, nil
}

func firstGenre(genres []string) string {
	for _, g := range genres {
		if g = strings.TrimSpace(g); g != "" {
			return g
		}
	}
	return ""
}

func artists(song resource) []resource {
	var all []resource
	for _, group := range song.Relationships["credits"].Data {
		all = append(all, group.Relationships["credit-artists"].Data...)
	}
	return all
}

func mergeAlbum(local, en resource) *Album {
	a := local.Attributes
	out := &Album{
		ID:        local.ID,
		Name:      a.Name,
		Artist:    a.ArtistName,
		Date:      a.ReleaseDate,
		UPC:       a.UPC,
		Label:     a.RecordLabel,
		Copyright: a.Copyright,
		Artwork:   a.Artwork,
	}
	english := map[string]resource{}
	for _, s := range en.Relationships["tracks"].Data {
		english[s.ID] = s
	}
	totals := map[int]int{}
	discs := 1
	for _, s := range local.Relationships["tracks"].Data {
		b := s.Attributes
		t := Track{
			ID:       s.ID,
			Video:    s.Type == "music-videos",
			Title:    b.Name,
			Artist:   b.ArtistName,
			Composer: b.ComposerName,
			Genre:    firstGenre(b.GenreNames),
			Date:     b.ReleaseDate,
			ISRC:     b.ISRC,
			Disc:     max(1, b.DiscNumber),
			Number:   b.TrackNumber,
			Credits:  map[string][]string{},
		}
		if !t.Video {
			totals[t.Disc]++
			discs = max(discs, t.Disc)
		}
		if len(english) > 0 {
			names := map[string]string{}
			for _, p := range artists(s) {
				names[p.ID] = p.Attributes.Name
			}
			for _, p := range artists(english[s.ID]) {
				name := names[p.ID]
				if name == "" {
					name = p.Attributes.Name
				}
				for _, role := range p.Attributes.RoleNames {
					if role == "" || strings.EqualFold(role, "Composer") || slices.Contains(t.Credits[role], name) {
						continue
					}
					t.Credits[role] = append(t.Credits[role], name)
				}
			}
		}
		out.Tracks = append(out.Tracks, t)
	}
	for i := range out.Tracks {
		t := &out.Tracks[i]
		t.Total = totals[t.Disc]
		t.Discs = discs
	}
	return out
}

func parseAlbumLyrics(sub resource) map[string]Lyrics {
	lyrics := map[string]Lyrics{}
	for _, s := range sub.Relationships["tracks"].Data {
		for _, v := range s.Relationships["lyrics"].Data {
			if l, err := ParseLyrics(v.Attributes.TTML); err == nil {
				lyrics[s.ID] = l
			}
		}
	}
	return lyrics
}

func withLyrics(base *Album, lyrics map[string]Lyrics) *Album {
	out := *base
	out.Tracks = slices.Clone(base.Tracks)
	for i := range out.Tracks {
		out.Tracks[i].Lyrics = lyrics[out.Tracks[i].ID]
	}
	return &out
}

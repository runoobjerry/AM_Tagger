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
	Request struct{ URL, Region, Locale, User string }
	entry   struct {
		request Request
		expires time.Time
		album   *Album
	}
)

type Artwork struct {
	URL           string
	Width, Height int
}

type Album struct {
	ID, Name, Artist, Date, UPC, Label, Copyright, Storefront string
	CreditsUnavailable                                        bool
	Artwork                                                   Artwork
	Tracks                                                    []Track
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

// Fetch returns an immutable album shared with the single-entry cache.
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
	c.mu.Lock()
	if e := c.last; e != nil && e.request == r && c.now().Before(e.expires) {
		c.mu.Unlock()
		return e.album, nil
	}
	c.last = nil
	c.generation++
	gen := c.generation
	c.mu.Unlock()
	if _, err := c.public(ctx); err != nil {
		return nil, err
	}
	var home string
	var local, en, sub resource
	var reuseLocal, creditsUnavailable, subFailed bool
	group, gctx := errgroup.WithContext(ctx)
	group.Go(func() error {
		var err error
		local, err = c.catalog(gctx, "", r.Region, r.Locale, id)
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
		result, err := c.catalog(gctx, "", r.Region, loc.tag, id)
		if err != nil {
			creditsUnavailable = true
			return nil //nolint:nilerr // degrade by omitting English credits without aborting the main fetch
		}
		en = result
		return nil
	})
	if strings.TrimSpace(r.User) != "" {
		group.Go(func() error {
			sf := c.storefront(gctx, r.User, false)
			if sf == "" {
				return nil
			}
			result, err := c.catalog(gctx, r.User, sf, "", id)
			if err == nil {
				home = sf
				sub = result
			} else {
				if errors.Is(err, statusError(http.StatusUnauthorized)) || errors.Is(err, statusError(http.StatusForbidden)) {
					c.clearStorefront(r.User)
				}
				subFailed = true
			}
			return nil
		})
	}
	if err = group.Wait(); err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if reuseLocal {
		en = local
	}
	album := merge(local, en, sub)
	album.Storefront = home
	album.CreditsUnavailable = creditsUnavailable
	if !creditsUnavailable && !subFailed {
		c.mu.Lock()
		if gen == c.generation {
			c.last = &entry{r, c.now().Add(10 * time.Minute), album}
		}
		c.mu.Unlock()
	}
	return album, nil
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
	c.last = nil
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

func merge(local, en, sub resource) *Album {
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
	lyrics := map[string]Lyrics{}
	for _, s := range sub.Relationships["tracks"].Data {
		for _, v := range s.Relationships["lyrics"].Data {
			if l, err := ParseLyrics(v.Attributes.TTML); err == nil {
				lyrics[s.ID] = l
			}
		}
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
			Lyrics:   lyrics[s.ID],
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
					if role == "" || strings.EqualFold(role, "Composer") || strings.EqualFold(role, "Lyrics") || slices.Contains(t.Credits[role], name) {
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

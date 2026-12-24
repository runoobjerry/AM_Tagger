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
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"
)

type (
	Request struct {
		URL, Region, Locale, LyricsLocale, User string
		Lyrics, LyricsSyllable                  bool
	}
	metaKey   struct{ ID, Region, Locale string }
	metaEntry struct {
		key     metaKey
		expires time.Time
		album   *Album
	}
	lyricsKey struct {
		ID, User, Lang string
		Syllable       bool
	}
	lyricsEntry struct {
		key     lyricsKey
		expires time.Time
		lyrics  map[string]Lyrics
	}
)

type lyricsHint uint8

const (
	lyricsHintUnknown lyricsHint = iota
	lyricsHintNone
	lyricsHintPlainOnly
)

var errNoLyrics = errors.New("no lyrics")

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
	lyricsHint                                     lyricsHint
}

var (
	albumID   = regexp.MustCompile(`^[0-9]+$`)
	albumPath = regexp.MustCompile(`^/([a-z]{2})/album/(?:[^/]+/)?([0-9]+)/?$`)
	ErrLink   = errors.New("invalid Apple Music album URL")
)

func ParseURL(link string) (string, string, error) {
	raw := strings.TrimSpace(link)
	if albumID.MatchString(raw) {
		return "", raw, nil
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return "", "", ErrLink
	}
	host := strings.ToLower(u.Hostname())
	if host != "music.apple.com" && !strings.HasSuffix(host, ".music.apple.com") {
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
	lyricsLang := strings.TrimSpace(r.LyricsLocale)
	if lyricsLang == "" {
		lyricsLang = strings.TrimSpace(r.Locale)
	}
	mk := metaKey{ID: id, Region: r.Region, Locale: r.Locale}
	lk := lyricsKey{ID: id, User: strings.TrimSpace(r.User), Lang: lyricsLang, Syllable: r.LyricsSyllable}
	base, trackLyrics, gen := c.lookupCache(mk, lk, r.Lyrics)

	needMeta := base == nil
	needLyrics := r.Lyrics && lk.User != "" && trackLyrics == nil
	if needMeta || needLyrics {
		fetchedMeta, fetchedLyrics, err := c.fetchMissing(ctx, r, mk, lk, base, needMeta, needLyrics, gen)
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
		if lk.Lang == "" && c.userToken == lk.User && c.userLang != "" {
			lk.Lang = c.userLang
		}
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

func (c *Client) fetchMissing(ctx context.Context, r Request, mk metaKey, lk lyricsKey, cachedBase *Album, needMeta, needLyrics bool, gen uint64) (*Album, map[string]Lyrics, error) {
	if !needMeta && needLyrics && len(lyricsTargets(cachedBase.Tracks)) == 0 {
		empty := map[string]Lyrics{}
		c.mu.Lock()
		if gen == c.generation {
			c.lastLyrics = &lyricsEntry{lk, c.now().Add(10 * time.Minute), empty}
		}
		c.mu.Unlock()
		return cachedBase, empty, nil
	}
	if _, err := c.public(ctx); err != nil {
		return nil, nil, err
	}
	var local, en resource
	var reuseLocal, creditsUnavailable bool
	var subSF, subLang string
	group, gctx := errgroup.WithContext(ctx)
	if needMeta {
		group.Go(func() error {
			var err error
			local, err = c.catalog(gctx, r.Region, r.Locale, lk.ID)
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
			result, err := c.catalog(gctx, r.Region, loc.tag, lk.ID)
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
			subSF, subLang = c.storefrontInfo(gctx, lk.User, false)
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, nil, err
	}
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}

	base := cachedBase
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
	if needLyrics && subSF != "" {
		lang := lk.Lang
		if lang == "" {
			lang = subLang
		}
		if fetched, ok := c.fetchAlbumLyrics(ctx, lk.User, subSF, lang, lk.Syllable, base.Tracks); ok {
			trackLyrics = fetched
			storeKey := lk
			storeKey.Lang = lang
			c.mu.Lock()
			if gen == c.generation {
				c.lastLyrics = &lyricsEntry{storeKey, c.now().Add(10 * time.Minute), trackLyrics}
			}
			c.mu.Unlock()
		}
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
		Name, ArtistName, ReleaseDate, RecordLabel, Copyright, UPC, ComposerName, ISRC string
		GenreNames, RoleNames                                                          []string
		Artwork                                                                        Artwork
		TrackNumber, DiscNumber                                                        int
		HasLyrics                                                                      *bool `json:"hasLyrics"`
		HasTimeSyncedLyrics                                                            *bool `json:"hasTimeSyncedLyrics"`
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

func (c *Client) catalog(ctx context.Context, sf, locale, id string) (resource, error) {
	q := url.Values{}
	if locale != "" {
		q.Set("l", locale)
	}
	q.Set("include[songs]", "credits")
	address := c.api + "/v1/catalog/" + sf + "/albums/" + id + "?" + q.Encode()
	var album resource
	var tracks collection
	for page := 0; ; page++ {
		var res collection
		if err := c.apiDecode(ctx, address, "", &res); err != nil {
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
		hint := lyricsHintUnknown
		if b.HasLyrics != nil && !*b.HasLyrics && (b.HasTimeSyncedLyrics == nil || !*b.HasTimeSyncedLyrics) {
			hint = lyricsHintNone
		} else if b.HasTimeSyncedLyrics != nil && !*b.HasTimeSyncedLyrics {
			hint = lyricsHintPlainOnly
		}
		t := Track{
			ID:         s.ID,
			Video:      s.Type == "music-videos",
			Title:      b.Name,
			Artist:     b.ArtistName,
			Composer:   b.ComposerName,
			Genre:      firstGenre(b.GenreNames),
			Date:       b.ReleaseDate,
			ISRC:       b.ISRC,
			Disc:       max(1, b.DiscNumber),
			Number:     b.TrackNumber,
			Credits:    map[string][]string{},
			lyricsHint: hint,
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

func isNotFoundOrEmpty(err error) bool {
	return errors.Is(err, errNoLyrics) || errors.Is(err, statusError(http.StatusNotFound))
}

func isRetryableLyricsError(err error) bool {
	if code, ok := errors.AsType[statusError](err); ok {
		return code == http.StatusTooManyRequests || code >= http.StatusInternalServerError
	}
	return false
}

func lyricsTargets(tracks []Track) []Track {
	var targets []Track
	for _, t := range tracks {
		if t.Video || t.ID == "" || t.lyricsHint == lyricsHintNone {
			continue
		}
		targets = append(targets, t)
	}
	return targets
}

func (c *Client) fetchAlbumLyrics(ctx context.Context, user, sf, lyricsLang string, syllable bool, tracks []Track) (map[string]Lyrics, bool) {
	params := url.Values{
		"extend":    {"ttmlLocalizations"},
		"l[script]": {"en-Latn"},
	}
	if lyricsLang != "" {
		params.Set("l[lyrics]", lyricsLang)
	}
	encoded := params.Encode()

	results := map[string]Lyrics{}
	targets := lyricsTargets(tracks)
	if len(targets) == 0 {
		return results, true
	}

	gctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var g errgroup.Group
	g.SetLimit(4)
	var mu sync.Mutex
	var fatal atomic.Bool
	var failed atomic.Int32

	for _, t := range targets {
		track := t
		g.Go(func() error {
			l, err := c.fetchTrackLyrics(gctx, user, sf, track.ID, syllable && track.lyricsHint != lyricsHintPlainOnly, encoded)
			if err == nil {
				mu.Lock()
				results[track.ID] = l
				mu.Unlock()
				return nil
			}
			if isNotFoundOrEmpty(err) {
				return nil
			}
			if errors.Is(err, statusError(http.StatusUnauthorized)) || errors.Is(err, statusError(http.StatusForbidden)) {
				c.clearStorefront(user)
				fatal.Store(true)
				cancel()
				return nil
			}
			failed.Add(1)
			return nil
		})
	}
	_ = g.Wait()
	if ctx.Err() != nil || fatal.Load() {
		return nil, false
	}
	if failed.Load() > 0 && len(results) == 0 {
		return nil, false
	}
	return results, true
}

func (c *Client) fetchTrackLyrics(ctx context.Context, user, sf, songID string, preferSyllable bool, encodedParams string) (Lyrics, error) {
	if !preferSyllable {
		return c.fetchLyricsEndpoint(ctx, user, sf, songID, "lyrics", encodedParams)
	}
	l, err := c.fetchLyricsEndpoint(ctx, user, sf, songID, "syllable-lyrics", encodedParams)
	if err == nil {
		return l, nil
	}
	if isNotFoundOrEmpty(err) {
		fb, fbErr := c.fetchLyricsEndpoint(ctx, user, sf, songID, "lyrics", encodedParams)
		if fbErr == nil {
			return fb, nil
		}
		if !isNotFoundOrEmpty(fbErr) {
			return Lyrics{}, fbErr
		}
	}
	return Lyrics{}, err
}

func (c *Client) fetchLyricsEndpoint(ctx context.Context, user, sf, songID, subPath, encodedParams string) (Lyrics, error) {
	address := c.api + "/v1/catalog/" + sf + "/songs/" + songID + "/" + subPath + "?" + encodedParams
	var out struct {
		Data []struct {
			Attributes struct {
				TTMLLocalizations string `json:"ttmlLocalizations"`
				TTML              string `json:"ttml"`
				Text              string `json:"text"`
			} `json:"attributes"`
		} `json:"data"`
	}
	var err error
	for attempt := range 3 {
		if attempt > 0 {
			delay := c.retryBase << (attempt - 1)
			if delay > 0 {
				timer := time.NewTimer(delay)
				select {
				case <-ctx.Done():
					timer.Stop()
					return Lyrics{}, ctx.Err()
				case <-timer.C:
				}
			}
		}
		out.Data = nil
		err = c.apiDecode(ctx, address, user, &out)
		if err == nil || !isRetryableLyricsError(err) || ctx.Err() != nil {
			break
		}
	}
	if err != nil {
		return Lyrics{}, err
	}
	if len(out.Data) > 0 {
		a := out.Data[0].Attributes
		for _, candidate := range []string{a.TTMLLocalizations, a.TTML, a.Text} {
			if strings.TrimSpace(candidate) != "" {
				return ParseLyrics(candidate)
			}
		}
	}
	return Lyrics{}, errNoLyrics
}

func withLyrics(base *Album, lyrics map[string]Lyrics) *Album {
	out := *base
	out.Tracks = slices.Clone(base.Tracks)
	for i := range out.Tracks {
		out.Tracks[i].Lyrics = lyrics[out.Tracks[i].ID]
	}
	return &out
}

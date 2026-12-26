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
	altTitle                                       string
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
	return c.fetchResolved(ctx, r, id, nil)
}

func (c *Client) fetchResolved(ctx context.Context, r Request, id string, preloaded *resource) (*Album, error) {
	lyricsLang := strings.TrimSpace(r.LyricsLocale)
	if lyricsLang == "" {
		lyricsLang = strings.TrimSpace(r.Locale)
	}
	mk := metaKey{ID: id, Region: r.Region, Locale: r.Locale}
	lk := lyricsKey{ID: id, User: strings.TrimSpace(r.User), Lang: lyricsLang, Syllable: r.LyricsSyllable}
	base, trackLyrics, lk, gen := c.lookupCache(mk, lk, r.Lyrics)

	needMeta := base == nil
	needLyrics := r.Lyrics && lk.User != "" && trackLyrics == nil
	if needMeta || needLyrics {
		fetchedMeta, fetchedLyrics, err := c.fetchMissing(ctx, r, mk, lk, base, preloaded, needMeta, needLyrics, gen)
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

func (c *Client) lookupCache(mk metaKey, lk lyricsKey, wantLyrics bool) (*Album, map[string]Lyrics, lyricsKey, uint64) {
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
	return base, trackLyrics, lk, gen
}

func (c *Client) storeLyrics(lk lyricsKey, lang string, gen uint64, lyrics map[string]Lyrics) {
	storeKey := lk
	storeKey.Lang = lang
	c.mu.Lock()
	if gen == c.generation {
		c.lastLyrics = &lyricsEntry{storeKey, c.now().Add(10 * time.Minute), lyrics}
	}
	c.mu.Unlock()
}

func (c *Client) fetchMissing(ctx context.Context, r Request, mk metaKey, lk lyricsKey, cachedBase *Album, preloaded *resource, needMeta, needLyrics bool, gen uint64) (*Album, map[string]Lyrics, error) {
	if !needMeta && needLyrics && len(lyricsTargets(cachedBase.Tracks)) == 0 {
		empty := map[string]Lyrics{}
		c.storeLyrics(lk, lk.Lang, gen, empty)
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
		if preloaded != nil {
			local = *preloaded
		} else {
			group.Go(func() error {
				var err error
				local, err = c.catalog(gctx, r.Region, r.Locale, lk.ID)
				return err
			})
		}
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
		if fetched, ok := c.fetchAlbumLyrics(ctx, lk.User, subSF, lang, lk.Syllable, lk.ID, base); ok {
			trackLyrics = fetched
			c.storeLyrics(lk, lang, gen, trackLyrics)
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
		Name, ArtistName, ReleaseDate, RecordLabel, Copyright, UPC, ComposerName, ISRC, ContentRating string
		TTMLLocalizations                                                              string `json:"ttmlLocalizations"`
		TTML                                                                           string `json:"ttml"`
		Text                                                                           string `json:"text"`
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
	return c.fetchAlbumPages(ctx, "", address, q, 0, c.apiDecode)
}

func (c *Client) decodeWithRetry(ctx context.Context, address, user string, dst any) error {
	var err error
	for attempt := range 3 {
		if attempt > 0 {
			delay := c.retryBase << (attempt - 1)
			if delay > 0 {
				timer := time.NewTimer(delay)
				select {
				case <-ctx.Done():
					timer.Stop()
					return ctx.Err()
				case <-timer.C:
				}
			}
		}
		err = c.apiDecode(ctx, address, user, dst)
		if err == nil || !isRetryableLyricsError(err) || ctx.Err() != nil {
			break
		}
	}
	return err
}

func nonVideoResourceCount(tracks []resource) int {
	n := 0
	for _, tr := range tracks {
		if tr.Type != "music-videos" {
			n++
		}
	}
	return n
}

func pickAlbum(items []resource, wantTracks int) resource {
	if len(items) == 1 {
		return items[0]
	}
	var tier []resource
	if wantTracks > 0 {
		for _, item := range items {
			if nonVideoResourceCount(item.Relationships["tracks"].Data) == wantTracks {
				tier = append(tier, item)
			}
		}
	}
	if len(tier) == 0 {
		for _, item := range items {
			if len(item.Relationships["tracks"].Data) > 0 {
				tier = append(tier, item)
			}
		}
	}
	if len(tier) == 0 {
		return items[0]
	}
	for _, item := range tier {
		if strings.EqualFold(item.Attributes.ContentRating, "explicit") {
			return item
		}
	}
	return tier[0]
}

func (c *Client) fetchAlbumPages(ctx context.Context, user, address string, q url.Values, wantTracks int, decode func(context.Context, string, string, any) error) (resource, error) {
	var album resource
	var tracks collection
	for page := 0; ; page++ {
		var res collection
		if err := decode(ctx, address, user, &res); err != nil {
			return resource{}, err
		}
		if len(res.Data) == 0 {
			return resource{}, statusError(http.StatusNotFound)
		}
		if page == 0 {
			album = pickAlbum(res.Data, wantTracks)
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
		return resource{}, statusError(http.StatusNotFound)
	}
	if album.Relationships == nil {
		album.Relationships = map[string]collection{}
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
	ch := c.flight.DoChan("locale:"+sf, func() (any, error) {
		c.mu.Lock()
		if loc, ok := c.locales[sf]; ok {
			c.mu.Unlock()
			return loc, nil
		}
		c.mu.Unlock()
		fctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var res struct {
			Data []struct {
				Attributes struct {
					DefaultLanguageTag    string   `json:"defaultLanguageTag"`
					SupportedLanguageTags []string `json:"supportedLanguageTags"`
				} `json:"attributes"`
			} `json:"data"`
		}
		if err := c.apiDecode(fctx, c.api+"/v1/storefronts/"+sf, "", &res); err != nil {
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
	})
	select {
	case <-ctx.Done():
		return storefrontLocale{}, ctx.Err()
	case r := <-ch:
		if r.Err != nil {
			return storefrontLocale{}, r.Err
		}
		return r.Val.(storefrontLocale), nil
	}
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
			altTitle:   english[s.ID].Attributes.Name,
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

func (c *Client) fetchAlbumLyrics(ctx context.Context, user, sf, lyricsLang string, syllable bool, albumID string, album *Album) (map[string]Lyrics, bool) {
	targets := lyricsTargets(album.Tracks)
	if len(targets) == 0 {
		return map[string]Lyrics{}, true
	}

	wantSyllable := syllable && slices.ContainsFunc(targets, func(t Track) bool { return t.lyricsHint != lyricsHintPlainOnly })
	q := url.Values{
		"l[script]": {"en-Latn"},
	}
	if lyricsLang != "" {
		q.Set("l[lyrics]", lyricsLang)
	}
	if wantSyllable {
		q.Set("include[songs]", "syllable-lyrics,lyrics")
		q.Set("extend[syllable-lyrics]", "ttmlLocalizations")
		q.Set("extend[lyrics]", "ttmlLocalizations")
	} else {
		q.Set("include[songs]", "lyrics")
		q.Set("extend[lyrics]", "ttmlLocalizations")
	}

	wantTracks := 0
	for _, tr := range album.Tracks {
		if !tr.Video {
			wantTracks++
		}
	}
	address := c.api + "/v1/catalog/" + sf + "/albums/" + albumID + "?" + q.Encode()
	fetched, err := c.fetchAlbumPages(ctx, user, address, q, wantTracks, c.decodeWithRetry)
	if errors.Is(err, statusError(http.StatusNotFound)) {
		if candidates := upcCandidates(album.UPC); len(candidates) > 0 {
			pageQ := q
			uq := maps.Clone(q)
			if enLoc, locErr := c.englishLocale(ctx, sf); locErr == nil && enLoc.tag != "" {
				pageQ = maps.Clone(q)
				pageQ.Set("l", enLoc.tag)
				uq.Set("l", enLoc.tag)
			}
			uq.Set("filter[upc]", strings.Join(candidates, ","))
			address := c.api + "/v1/catalog/" + sf + "/albums?" + uq.Encode()
			fetched, err = c.fetchAlbumPages(ctx, user, address, pageQ, wantTracks, c.decodeWithRetry)
		}
	}
	if err != nil {
		if errors.Is(err, statusError(http.StatusUnauthorized)) || errors.Is(err, statusError(http.StatusForbidden)) {
			c.clearStorefront(user)
			return nil, false
		}
		if errors.Is(err, statusError(http.StatusNotFound)) {
			return map[string]Lyrics{}, true
		}
		return nil, false
	}
	return extractBatchLyrics(targets, wantTracks, fetched.Relationships["tracks"].Data, syllable), true
}

func normalizeISRC(s string) string {
	return strings.ToUpper(strings.TrimSpace(s))
}

func normalizeTitle(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func titleMatches(t Track, name string) bool {
	want := normalizeTitle(name)
	if want == "" {
		return false
	}
	if got := normalizeTitle(t.Title); got != "" && got == want {
		return true
	}
	if got := normalizeTitle(t.altTitle); got != "" && got == want {
		return true
	}
	return false
}

func extractBatchLyrics(targets []Track, wantTracks int, songs []resource, syllable bool) map[string]Lyrics {
	byID := make(map[string]resource, len(songs))
	byISRC := make(map[string]resource, len(songs))
	dupISRC := map[string]bool{}
	byPos := make(map[[2]int]resource, len(songs))
	dupPos := map[[2]int]bool{}
	nonVideoCount := 0
	for _, s := range songs {
		if s.Type == "music-videos" {
			continue
		}
		nonVideoCount++
		byID[s.ID] = s
		if isrc := normalizeISRC(s.Attributes.ISRC); isrc != "" {
			if _, exists := byISRC[isrc]; exists {
				dupISRC[isrc] = true
			} else {
				byISRC[isrc] = s
			}
		}
		pos := [2]int{max(1, s.Attributes.DiscNumber), s.Attributes.TrackNumber}
		if pos[1] > 0 {
			if _, exists := byPos[pos]; exists {
				dupPos[pos] = true
			} else {
				byPos[pos] = s
			}
		}
	}

	sameCount := wantTracks > 0 && nonVideoCount == wantTracks
	results := make(map[string]Lyrics, len(targets))
	for _, t := range targets {
		song, ok := byID[t.ID]
		if !ok {
			if isrc := normalizeISRC(t.ISRC); isrc != "" && !dupISRC[isrc] {
				song, ok = byISRC[isrc]
			}
		}
		if !ok && sameCount && t.Number > 0 {
			pos := [2]int{t.Disc, t.Number}
			if candidate, exists := byPos[pos]; exists && !dupPos[pos] && titleMatches(t, candidate.Attributes.Name) {
				song, ok = candidate, true
			}
		}
		if !ok {
			continue
		}
		if l, found := parseSongLyrics(song, syllable && t.lyricsHint != lyricsHintPlainOnly); found {
			results[t.ID] = l
		}
	}
	return results
}

func parseSongLyrics(song resource, preferSyllable bool) (Lyrics, bool) {
	keys := []string{"lyrics"}
	if preferSyllable {
		keys = []string{"syllable-lyrics", "lyrics"}
	}
	for _, key := range keys {
		rel := song.Relationships[key]
		if len(rel.Data) == 0 {
			continue
		}
		a := rel.Data[0].Attributes
		for _, candidate := range []string{a.TTMLLocalizations, a.TTML, a.Text} {
			if strings.TrimSpace(candidate) != "" {
				if l, err := ParseLyrics(candidate); err == nil {
					return l, true
				}
			}
		}
	}
	return Lyrics{}, false
}

func withLyrics(base *Album, lyrics map[string]Lyrics) *Album {
	out := *base
	out.Tracks = slices.Clone(base.Tracks)
	for i := range out.Tracks {
		out.Tracks[i].Lyrics = lyrics[out.Tracks[i].ID]
	}
	return &out
}

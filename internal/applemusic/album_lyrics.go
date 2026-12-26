package applemusic

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

func nonVideoTrackCount(tracks []Track) int {
	n := 0
	for _, tr := range tracks {
		if !tr.Video {
			n++
		}
	}
	return n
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

	wantTracks := nonVideoTrackCount(album.Tracks)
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

package applemusic

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

type LyricsRenderOptions struct {
	Format     string
	Syllable   bool
	Extra      string
	Replace    bool
	TargetLang string
}

type lyricSpan struct {
	begin     int64
	beginPrec int
	end       int64
	endPrec   int
	hasEnd    bool
	text      string
}

type lyricLine struct {
	key     string
	ms      int64
	msPrec  int
	endMs   int64
	endPrec int
	hasEnd  bool
	timed   bool
	text    string
	spans   []lyricSpan
}

type localizedLine struct {
	text  string
	spans []lyricSpan
}

type localizedTrack struct {
	lang    string
	primary string
	script  string
	lines   map[string]localizedLine
}

type Lyrics struct {
	Raw, Text        string
	validTTML        bool
	lines            []lyricLine
	subtitles        []localizedTrack
	replacements     []localizedTrack
	transliterations []localizedTrack
}

func (l Lyrics) ValidTTML() bool {
	return l.validTTML
}

func timestamp(s string) (int64, int, bool) {
	trimmed := strings.TrimSuffix(strings.TrimSpace(s), "s")
	parts := strings.Split(trimmed, ":")
	var seconds float64
	for _, v := range parts {
		n, err := strconv.ParseFloat(v, 64)
		if err != nil || n < 0 || math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, 0, false
		}
		seconds = seconds*60 + n
	}
	prec := 2
	if _, frac, ok := strings.Cut(parts[len(parts)-1], "."); ok && len(frac) >= 3 {
		prec = 3
	}
	return int64(math.Round(seconds * 1000)), prec, true
}

func attrValue(attrs []xml.Attr, local string) string {
	for _, a := range attrs {
		if a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

func parseInline(d *xml.Decoder) (string, []lyricSpan, int64, int, bool, error) {
	var plain strings.Builder
	var spans []lyricSpan
	var firstBegin int64
	var firstBeginPrec int
	var hasFirstBegin bool
	var active *lyricSpan
	activeDepth := 0
	depth := 1

	for depth > 0 {
		tok, err := d.Token()
		if err != nil {
			return "", nil, 0, 0, false, err
		}
		switch x := tok.(type) {
		case xml.StartElement:
			depth++
			switch x.Name.Local {
			case "br":
				plain.WriteByte('\n')
				if active != nil {
					active.text += "\n"
				}
			case "span":
				if active == nil {
					if b, bp, ok := timestamp(attrValue(x.Attr, "begin")); ok {
						e, ep, hasE := timestamp(attrValue(x.Attr, "end"))
						active = &lyricSpan{begin: b, beginPrec: bp, end: e, endPrec: ep, hasEnd: hasE}
						activeDepth = depth
						if !hasFirstBegin {
							firstBegin = b
							firstBeginPrec = bp
							hasFirstBegin = true
						}
					}
				}
			}
		case xml.CharData:
			s := string(x)
			if strings.ContainsAny(s, "\r\n") && strings.TrimSpace(s) == "" {
				continue
			}
			plain.WriteString(s)
			if active != nil {
				active.text += s
			} else if len(spans) > 0 && strings.TrimSpace(s) == "" {
				spans[len(spans)-1].text += s
			}
		case xml.EndElement:
			if active != nil && depth == activeDepth {
				if active.text != "" {
					spans = append(spans, *active)
				}
				active = nil
			}
			depth--
		}
	}

	text := strings.TrimSpace(plain.String())
	if len(spans) > 0 {
		spans[0].text = strings.TrimLeft(spans[0].text, " \t")
		spans[len(spans)-1].text = strings.TrimRight(spans[len(spans)-1].text, " \t")
	}
	return text, spans, firstBegin, firstBeginPrec, hasFirstBegin, nil
}

func parseLocalizedTrack(d *xml.Decoder, lang string) (localizedTrack, error) {
	norm := normalizeLangTag(lang)
	primary, script := splitLangTag(norm)
	track := localizedTrack{
		lang:    norm,
		primary: primary,
		script:  script,
		lines:   map[string]localizedLine{},
	}
	depth := 1
	for depth > 0 {
		tok, err := d.Token()
		if err != nil {
			return localizedTrack{}, err
		}
		switch x := tok.(type) {
		case xml.StartElement:
			if x.Name.Local == "text" {
				key := attrValue(x.Attr, "for")
				text, spans, _, _, _, err := parseInline(d)
				if err != nil {
					return localizedTrack{}, err
				}
				if key != "" && text != "" {
					track.lines[key] = localizedLine{text: text, spans: spans}
				}
				continue
			}
			depth++
		case xml.EndElement:
			depth--
		}
	}
	return track, nil
}

func parseParagraph(d *xml.Decoder, attrs []xml.Attr) (lyricLine, bool, error) {
	ms, msPrec, timed := timestamp(attrValue(attrs, "begin"))
	endMs, endPrec, hasEnd := timestamp(attrValue(attrs, "end"))
	text, spans, firstSpanBegin, firstSpanPrec, hasSpanBegin, err := parseInline(d)
	if err != nil {
		return lyricLine{}, false, err
	}
	if !timed && hasSpanBegin {
		ms, msPrec, timed = firstSpanBegin, firstSpanPrec, true
	}
	if text == "" {
		return lyricLine{}, false, nil
	}
	return lyricLine{
		key:     attrValue(attrs, "key"),
		ms:      ms,
		msPrec:  msPrec,
		endMs:   endMs,
		endPrec: endPrec,
		hasEnd:  hasEnd,
		timed:   timed,
		text:    text,
		spans:   spans,
	}, true, nil
}

func (l *Lyrics) parseMetadataTag(d *xml.Decoder, x xml.StartElement) error {
	switch x.Name.Local {
	case "translation":
		track, err := parseLocalizedTrack(d, attrValue(x.Attr, "lang"))
		if err != nil || len(track.lines) == 0 {
			return err
		}
		if strings.EqualFold(attrValue(x.Attr, "type"), "replacement") {
			l.replacements = append(l.replacements, track)
		} else {
			l.subtitles = append(l.subtitles, track)
		}
	case "transliteration":
		track, err := parseLocalizedTrack(d, attrValue(x.Attr, "lang"))
		if err != nil || len(track.lines) == 0 {
			return err
		}
		l.transliterations = append(l.transliterations, track)
	}
	return nil
}

func ParseLyrics(raw string) (Lyrics, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return Lyrics{}, nil
	}
	if !strings.HasPrefix(trimmed, "<") {
		return Lyrics{Raw: raw, Text: trimmed}, nil
	}

	l := Lyrics{Raw: raw}
	d := xml.NewDecoder(strings.NewReader(raw))
	var plainLines []string
	var rootName string
	var timingNone, hasTimedLine bool
	inMetadata := 0

	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Lyrics{}, err
		}
		switch x := tok.(type) {
		case xml.StartElement:
			if rootName == "" {
				rootName = x.Name.Local
				timingNone = strings.EqualFold(attrValue(x.Attr, "timing"), "None")
			}
			switch {
			case x.Name.Local == "iTunesMetadata":
				inMetadata++
			case inMetadata > 0:
				if err := l.parseMetadataTag(d, x); err != nil {
					return Lyrics{}, err
				}
			case x.Name.Local == "p":
				ln, ok, err := parseParagraph(d, x.Attr)
				if err != nil {
					return Lyrics{}, err
				}
				if ok {
					plainLines = append(plainLines, ln.text)
					hasTimedLine = hasTimedLine || ln.timed
					l.lines = append(l.lines, ln)
				}
			}
		case xml.EndElement:
			if x.Name.Local == "iTunesMetadata" {
				inMetadata--
			}
		}
	}

	l.Text = strings.Join(plainLines, "\n")
	l.validTTML = rootName == "tt" && !timingNone && hasTimedLine
	return l, nil
}

func normalizeLangTag(tag string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(tag), "_", "-"))
}

func splitLangTag(norm string) (primary, script string) {
	parts := strings.Split(norm, "-")
	if parts[0] == "" {
		return "", ""
	}
	primary = parts[0]
	if len(parts) >= 2 && len(parts[1]) == 4 {
		script = parts[1]
	}
	return primary, script
}

func matchTrack(tracks []localizedTrack, targetLang string) *localizedTrack {
	if len(tracks) == 0 {
		return nil
	}
	target := normalizeLangTag(targetLang)
	if target == "" {
		return &tracks[0]
	}
	wantPrimary, wantScript := splitLangTag(target)
	bestIdx := 0
	bestRank := 0
	for i := range tracks {
		tr := &tracks[i]
		rank := 0
		switch {
		case tr.lang == target:
			return tr
		case wantScript != "" && tr.primary == wantPrimary && tr.script == wantScript:
			rank = 3
		case tr.primary == wantPrimary && (wantScript == "" || tr.script == ""):
			rank = 2
		case tr.primary == wantPrimary:
			rank = 1
		}
		if rank > bestRank {
			bestRank = rank
			bestIdx = i
		}
	}
	return &tracks[bestIdx]
}

func (l Lyrics) EmbeddedText(replace bool, targetLang string) string {
	if !replace || len(l.replacements) == 0 || len(l.lines) == 0 {
		return l.Text
	}
	rep := matchTrack(l.replacements, targetLang)
	out := make([]string, 0, len(l.lines))
	for _, ln := range l.lines {
		text := ln.text
		if ln.key != "" {
			if r, ok := rep.lines[ln.key]; ok {
				text = r.text
			}
		}
		out = append(out, text)
	}
	return strings.Join(out, "\n")
}

func formatLRCStamp(ms int64, precision int) string {
	if precision == 3 {
		return fmt.Sprintf("%02d:%02d.%03d", ms/60000, ms/1000%60, ms%1000)
	}
	return fmt.Sprintf("%02d:%02d.%02d", ms/60000, ms/1000%60, ms%1000/10)
}

func renderSpans(b *strings.Builder, spans []lyricSpan, fallbackEnd int64, fallbackEndPrec int, hasFallbackEnd bool) {
	for _, sp := range spans {
		b.WriteByte('<')
		b.WriteString(formatLRCStamp(sp.begin, sp.beginPrec))
		b.WriteByte('>')
		b.WriteString(sp.text)
	}
	last := spans[len(spans)-1]
	if last.hasEnd {
		b.WriteByte('<')
		b.WriteString(formatLRCStamp(last.end, last.endPrec))
		b.WriteByte('>')
	} else if hasFallbackEnd {
		b.WriteByte('<')
		b.WriteString(formatLRCStamp(fallbackEnd, fallbackEndPrec))
		b.WriteByte('>')
	}
}

func (l Lyrics) Render(opts LyricsRenderOptions) string {
	switch opts.Format {
	case "ttml":
		if !l.validTTML {
			return ""
		}
		return l.Raw
	default:
		return l.renderLRC(opts)
	}
}

func writeLRCLine(b *strings.Builder, stamp, text string, spans []lyricSpan, ln lyricLine, syllable bool) {
	b.WriteString(stamp)
	if syllable && len(spans) > 0 {
		renderSpans(b, spans, ln.endMs, ln.endPrec, ln.hasEnd)
	} else {
		b.WriteString(text)
	}
	b.WriteByte('\n')
}

func (l Lyrics) renderLRC(opts LyricsRenderOptions) string {
	if len(l.lines) == 0 {
		return l.Text
	}
	hasTimed := false
	for _, ln := range l.lines {
		if ln.timed {
			hasTimed = true
			break
		}
	}

	var rep, sub, translit *localizedTrack
	if opts.Replace {
		rep = matchTrack(l.replacements, opts.TargetLang)
	}
	if opts.Extra == "translation" || opts.Extra == "both" {
		sub = matchTrack(l.subtitles, opts.TargetLang)
	}
	if (opts.Extra == "transliteration" || opts.Extra == "both") && len(l.transliterations) > 0 {
		translit = &l.transliterations[0]
	}

	syllable := hasTimed && opts.Syllable
	var b strings.Builder
	for _, ln := range l.lines {
		if hasTimed && !ln.timed {
			continue
		}
		var stamp string
		if hasTimed {
			stamp = "[" + formatLRCStamp(ln.ms, ln.msPrec) + "]"
		}
		text, spans := ln.text, ln.spans
		if rep != nil && ln.key != "" {
			if r, ok := rep.lines[ln.key]; ok {
				text, spans = r.text, r.spans
			}
		}
		writeLRCLine(&b, stamp, text, spans, ln, syllable)

		if translit != nil && ln.key != "" {
			if tr, ok := translit.lines[ln.key]; ok {
				writeLRCLine(&b, stamp, tr.text, tr.spans, ln, syllable)
			}
		}
		if sub != nil && ln.key != "" {
			if s, ok := sub.lines[ln.key]; ok {
				writeLRCLine(&b, stamp, s.text, nil, ln, false)
			}
		}
	}
	return strings.TrimSuffix(b.String(), "\n")
}

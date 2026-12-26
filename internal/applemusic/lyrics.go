package applemusic

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"

	"am-tagger/internal/config"
)

type LyricsRenderOptions struct {
	Format     string
	Syllable   bool
	Extra      string
	Replace    bool
	TargetLang string
}

type stamp struct {
	ms   int64
	prec int
	ok   bool
}

type lyricSpan struct {
	begin, end stamp
	text       string
}

type lyricLine struct {
	key        string
	begin, end stamp
	text       string
	spans      []lyricSpan
}

type localizedLine struct {
	text   string
	spans  []lyricSpan
	rawXML string
}

type localizedTrack struct {
	lang    string
	ordinal int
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

func parseStamp(s string) stamp {
	trimmed := strings.TrimSuffix(strings.TrimSpace(s), "s")
	parts := strings.Split(trimmed, ":")
	var seconds float64
	for _, v := range parts {
		n, err := strconv.ParseFloat(v, 64)
		if err != nil || n < 0 || math.IsNaN(n) || math.IsInf(n, 0) {
			return stamp{}
		}
		seconds = seconds*60 + n
	}
	prec := 2
	if _, frac, ok := strings.Cut(parts[len(parts)-1], "."); ok && len(frac) >= 3 {
		prec = 3
	}
	return stamp{ms: int64(math.Round(seconds * 1000)), prec: prec, ok: true}
}

func attrValue(attrs []xml.Attr, local string) string {
	for _, a := range attrs {
		if a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

func parseInline(d *xml.Decoder, raw string, openEnd int) (string, []lyricSpan, stamp, string, error) {
	var plain strings.Builder
	var spans []lyricSpan
	var firstBegin stamp
	var active *lyricSpan
	var rawInner string
	activeDepth := 0
	depth := 1

	for depth > 0 {
		prevOff := int(d.InputOffset())
		tok, err := d.Token()
		if err != nil {
			return "", nil, stamp{}, "", err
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
					if b := parseStamp(attrValue(x.Attr, "begin")); b.ok {
						active = &lyricSpan{begin: b, end: parseStamp(attrValue(x.Attr, "end"))}
						activeDepth = depth
						if !firstBegin.ok {
							firstBegin = b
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
			if depth == 0 {
				if endOff := int(d.InputOffset()); endOff > prevOff {
					if idx := strings.LastIndexByte(raw[prevOff:endOff], '<'); idx >= 0 && prevOff+idx >= openEnd {
						rawInner = raw[openEnd : prevOff+idx]
					}
				}
			}
		}
	}

	text := strings.TrimSpace(plain.String())
	if len(spans) > 0 {
		spans[0].text = strings.TrimLeft(spans[0].text, " \t")
		spans[len(spans)-1].text = strings.TrimRight(spans[len(spans)-1].text, " \t")
	}
	return text, spans, firstBegin, rawInner, nil
}

func parseLocalizedTrack(d *xml.Decoder, raw, lang string, ordinal int) (localizedTrack, error) {
	track := localizedTrack{
		lang:    strings.TrimSpace(lang),
		ordinal: ordinal,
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
				text, spans, _, rawXML, err := parseInline(d, raw, int(d.InputOffset()))
				if err != nil {
					return localizedTrack{}, err
				}
				if key != "" && text != "" {
					track.lines[key] = localizedLine{text: text, spans: spans, rawXML: rawXML}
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

func parseParagraph(d *xml.Decoder, raw string, attrs []xml.Attr, openEnd int) (lyricLine, bool, error) {
	begin := parseStamp(attrValue(attrs, "begin"))
	end := parseStamp(attrValue(attrs, "end"))
	text, spans, firstSpanBegin, _, err := parseInline(d, raw, openEnd)
	if err != nil {
		return lyricLine{}, false, err
	}
	if !begin.ok && firstSpanBegin.ok {
		begin = firstSpanBegin
	}
	if text == "" {
		return lyricLine{}, false, nil
	}
	return lyricLine{
		key:   attrValue(attrs, "key"),
		begin: begin,
		end:   end,
		text:  text,
		spans: spans,
	}, true, nil
}

func (l *Lyrics) parseMetaTrack(d *xml.Decoder, raw string, x xml.StartElement, ord int) error {
	track, err := parseLocalizedTrack(d, raw, attrValue(x.Attr, "lang"), ord)
	if err != nil || len(track.lines) == 0 {
		return err
	}
	switch {
	case x.Name.Local == "transliteration":
		l.transliterations = append(l.transliterations, track)
	case strings.EqualFold(attrValue(x.Attr, "type"), "replacement"):
		l.replacements = append(l.replacements, track)
	default:
		l.subtitles = append(l.subtitles, track)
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
	inMetadata, transOrd, translitOrd := 0, 0, 0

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
			case inMetadata > 0 && x.Name.Local == "translation":
				if err := l.parseMetaTrack(d, raw, x, transOrd); err != nil {
					return Lyrics{}, err
				}
				transOrd++
			case inMetadata > 0 && x.Name.Local == "transliteration":
				if err := l.parseMetaTrack(d, raw, x, translitOrd); err != nil {
					return Lyrics{}, err
				}
				translitOrd++
			case x.Name.Local == "p":
				ln, ok, err := parseParagraph(d, raw, x.Attr, int(d.InputOffset()))
				if err != nil {
					return Lyrics{}, err
				}
				if ok {
					plainLines = append(plainLines, ln.text)
					hasTimedLine = hasTimedLine || ln.begin.ok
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
	bestIdx, bestRank := 0, 0
	for i := range tracks {
		norm := normalizeLangTag(tracks[i].lang)
		if norm == target {
			return &tracks[i]
		}
		primary, script := splitLangTag(norm)
		rank := 0
		switch {
		case wantScript != "" && primary == wantPrimary && script == wantScript:
			rank = 3
		case primary == wantPrimary && (wantScript == "" || script == ""):
			rank = 2
		case primary == wantPrimary:
			rank = 1
		}
		if rank > bestRank {
			bestRank = rank
			bestIdx = i
		}
	}
	return &tracks[bestIdx]
}

func (l Lyrics) selectTracks(opts LyricsRenderOptions) (rep, sub, translit *localizedTrack) {
	if opts.Replace {
		rep = matchTrack(l.replacements, opts.TargetLang)
	}
	if opts.Extra == config.LyricsExtraTranslation || opts.Extra == config.LyricsExtraBoth {
		sub = matchTrack(l.subtitles, opts.TargetLang)
	}
	if (opts.Extra == config.LyricsExtraTransliteration || opts.Extra == config.LyricsExtraBoth) && len(l.transliterations) > 0 {
		translit = &l.transliterations[0]
	}
	return rep, sub, translit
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

func (s stamp) formatLRC() string {
	if s.prec == 3 {
		return fmt.Sprintf("%02d:%02d.%03d", s.ms/60000, s.ms/1000%60, s.ms%1000)
	}
	return fmt.Sprintf("%02d:%02d.%02d", s.ms/60000, s.ms/1000%60, s.ms%1000/10)
}

func renderSpans(b *strings.Builder, spans []lyricSpan, fallbackEnd stamp) {
	for _, sp := range spans {
		b.WriteByte('<')
		b.WriteString(sp.begin.formatLRC())
		b.WriteByte('>')
		b.WriteString(sp.text)
	}
	end := spans[len(spans)-1].end
	if !end.ok {
		end = fallbackEnd
	}
	if end.ok {
		b.WriteByte('<')
		b.WriteString(end.formatLRC())
		b.WriteByte('>')
	}
}

func (l Lyrics) Render(opts LyricsRenderOptions) string {
	switch opts.Format {
	case config.LyricsFormatTTML:
		return l.renderTTML(opts)
	default:
		return l.renderLRC(opts)
	}
}

var xmlLangAttr = regexp.MustCompile(`(\sxml:lang\s*=\s*)(?:"[^"]*"|'[^']*')`)

func replaceXMLLang(openTag, newLang string) string {
	var esc strings.Builder
	_ = xml.EscapeText(&esc, []byte(newLang))
	escaped := esc.String()
	if loc := xmlLangAttr.FindStringSubmatchIndex(openTag); loc != nil {
		return openTag[:loc[3]] + `"` + escaped + `"` + openTag[loc[1]:]
	}
	if strings.HasSuffix(openTag, "/>") {
		return openTag[:len(openTag)-2] + ` xml:lang="` + escaped + `"/>`
	}
	if strings.HasSuffix(openTag, ">") {
		return openTag[:len(openTag)-1] + ` xml:lang="` + escaped + `">`
	}
	return openTag
}

func (l Lyrics) hasReplacement(rep *localizedTrack) bool {
	if rep == nil || rep.lang == "" {
		return false
	}
	for _, ln := range l.lines {
		if ln.key != "" && rep.lines[ln.key].rawXML != "" {
			return true
		}
	}
	return false
}

func trackOrdinal(tr *localizedTrack) int {
	if tr == nil {
		return -1
	}
	return tr.ordinal
}

func shouldDropMeta(local string, keepSub, keepTranslit int, transOrd, translitOrd *int) bool {
	switch local {
	case "translations":
		return keepSub < 0
	case "transliterations":
		return keepTranslit < 0
	case "translation":
		drop := *transOrd != keepSub
		*transOrd++
		return drop
	case "transliteration":
		drop := *translitOrd != keepTranslit
		*translitOrd++
		return drop
	default:
		return false
	}
}

func replacementXML(rep *localizedTrack, attrs []xml.Attr, openTag string) string {
	if rep == nil || strings.HasSuffix(openTag, "/>") {
		return ""
	}
	if key := attrValue(attrs, "key"); key != "" {
		return rep.lines[key].rawXML
	}
	return ""
}

func (l Lyrics) renderTTML(opts LyricsRenderOptions) string {
	if !l.validTTML {
		return ""
	}
	rep, sub, translit := l.selectTracks(opts)
	if rep == nil && len(l.subtitles) == 0 && len(l.replacements) == 0 && len(l.transliterations) == 0 {
		return l.Raw
	}

	needLangUpdate := l.hasReplacement(rep)
	keepSub, keepTranslit := trackOrdinal(sub), trackOrdinal(translit)

	var b strings.Builder
	b.Grow(len(l.Raw))
	d := xml.NewDecoder(strings.NewReader(l.Raw))
	cursor, inMeta, transOrd, translitOrd := 0, 0, 0, 0
	seenRoot := false

	for {
		prevOff := int(d.InputOffset())
		tok, err := d.Token()
		if err != nil {
			break
		}
		endOff := int(d.InputOffset())
		switch x := tok.(type) {
		case xml.StartElement:
			elemStart := prevOff + max(0, strings.IndexByte(l.Raw[prevOff:endOff], '<'))
			if !seenRoot {
				seenRoot = true
				if needLangUpdate {
					b.WriteString(l.Raw[cursor:elemStart])
					b.WriteString(replaceXMLLang(l.Raw[elemStart:endOff], rep.lang))
					cursor = endOff
				}
				continue
			}
			switch {
			case x.Name.Local == "iTunesMetadata":
				inMeta++
			case inMeta > 0 && shouldDropMeta(x.Name.Local, keepSub, keepTranslit, &transOrd, &translitOrd):
				b.WriteString(l.Raw[cursor:elemStart])
				if err := d.Skip(); err != nil {
					return l.Raw
				}
				cursor = int(d.InputOffset())
			case x.Name.Local == "p":
				if repl := replacementXML(rep, x.Attr, l.Raw[elemStart:endOff]); repl != "" {
					b.WriteString(l.Raw[cursor:endOff])
					if err := d.Skip(); err != nil {
						return l.Raw
					}
					b.WriteString(repl)
					b.WriteString("</p>")
					cursor = int(d.InputOffset())
				}
			}
		case xml.EndElement:
			if x.Name.Local == "iTunesMetadata" {
				inMeta--
			}
		}
	}
	b.WriteString(l.Raw[cursor:])
	return b.String()
}

func writeLRCLine(b *strings.Builder, prefix, text string, spans []lyricSpan, end stamp, syllable bool) {
	b.WriteString(prefix)
	if syllable && len(spans) > 0 {
		renderSpans(b, spans, end)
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
		if ln.begin.ok {
			hasTimed = true
			break
		}
	}

	rep, sub, translit := l.selectTracks(opts)
	syllable := hasTimed && opts.Syllable
	var b strings.Builder
	for _, ln := range l.lines {
		if hasTimed && !ln.begin.ok {
			continue
		}
		var prefix string
		if hasTimed {
			prefix = "[" + ln.begin.formatLRC() + "]"
		}
		text, spans := ln.text, ln.spans
		if rep != nil && ln.key != "" {
			if r, ok := rep.lines[ln.key]; ok {
				text, spans = r.text, r.spans
			}
		}
		writeLRCLine(&b, prefix, text, spans, ln.end, syllable)

		if translit != nil && ln.key != "" {
			if tr, ok := translit.lines[ln.key]; ok {
				writeLRCLine(&b, prefix, tr.text, tr.spans, ln.end, syllable)
			}
		}
		if sub != nil && ln.key != "" {
			if s, ok := sub.lines[ln.key]; ok {
				writeLRCLine(&b, prefix, s.text, nil, ln.end, false)
			}
		}
	}
	return strings.TrimSuffix(b.String(), "\n")
}

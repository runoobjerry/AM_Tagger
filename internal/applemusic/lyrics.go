package applemusic

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
)

type line struct {
	ms   int64
	text string
}

type Lyrics struct {
	Raw, Text string
	Writers   []string
	lines     []line
}

func timestamp(s string) (int64, bool) {
	parts := strings.Split(strings.TrimSuffix(s, "s"), ":")
	var seconds float64
	for _, v := range parts {
		n, err := strconv.ParseFloat(v, 64)
		if err != nil || n < 0 || math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, false
		}
		seconds = seconds*60 + n
	}
	return int64(math.Round(seconds * 1000)), true
}

func ParseLyrics(raw string) (Lyrics, error) {
	l := Lyrics{Raw: raw}
	d := xml.NewDecoder(strings.NewReader(raw))
	var text strings.Builder
	var lines []string
	var inLine, timed bool
	var ms int64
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
			switch x.Name.Local {
			case "songwriter", "writer":
				var name string
				if err := d.DecodeElement(&name, &x); err != nil {
					return Lyrics{}, err
				}
				if name = strings.TrimSpace(name); name != "" && !slices.Contains(l.Writers, name) {
					l.Writers = append(l.Writers, name)
				}
			case "p":
				inLine = true
				timed = false
				text.Reset()
			case "br":
				if inLine {
					text.WriteByte('\n')
				}
			}
			if inLine && !timed {
				for _, a := range x.Attr {
					if a.Name.Local == "begin" {
						ms, timed = timestamp(a.Value)
					}
				}
			}
		case xml.CharData:
			if inLine {
				text.Write(x)
			}
		case xml.EndElement:
			if x.Name.Local == "p" {
				inLine = false
				if s := strings.TrimSpace(text.String()); s != "" {
					lines = append(lines, s)
					if timed {
						l.lines = append(l.lines, line{ms, s})
					}
				}
			}
		}
	}
	l.Text = strings.Join(lines, "\n")
	return l, nil
}

func (l Lyrics) Render(format string, precision int) string {
	switch format {
	case "ttml":
		return l.Raw
	case "txt":
		return l.Text
	}
	if len(l.lines) == 0 {
		return l.Text
	}
	var b strings.Builder
	for _, v := range l.lines {
		fmt.Fprintf(&b, "[%02d:%02d.", v.ms/60000, v.ms/1000%60)
		if precision == 3 {
			fmt.Fprintf(&b, "%03d", v.ms%1000)
		} else {
			fmt.Fprintf(&b, "%02d", v.ms%1000/10)
		}
		fmt.Fprintf(&b, "]%s\n", v.text)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/abema/go-mp4"
)

const (
	mp4DataTypeBinary uint32 = 0
	mp4DataTypeUTF8   uint32 = 1
	mp4DataTypeJPEG   uint32 = 13
	mp4DataTypePNG    uint32 = 14

	mp4ITunesMean = "com.apple.iTunes"
	mp4MaxMoovLen = 256 << 20 // 256 MiB safety bound for in-memory moov processing
)

var (
	ErrInvalidMP4 = errors.New("invalid MP4 file")

	boxTypeFreeform = mp4.StrToBoxType("----")
	boxTypeMean     = mp4.StrToBoxType("mean")
	boxTypeName     = mp4.StrToBoxType("name")
	boxTypeTitle    = mp4.BoxType{0xA9, 'n', 'a', 'm'}
	boxTypeArtist   = mp4.BoxType{0xA9, 'A', 'R', 'T'}
	boxTypeAlbum    = mp4.BoxType{0xA9, 'a', 'l', 'b'}
	boxTypeAlbArt   = mp4.StrToBoxType("aART")
	boxTypeComposer = mp4.BoxType{0xA9, 'w', 'r', 't'}
	boxTypeGenre    = mp4.BoxType{0xA9, 'g', 'e', 'n'}
	boxTypeGnre     = mp4.StrToBoxType("gnre")
	boxTypeDate     = mp4.BoxType{0xA9, 'd', 'a', 'y'}
	boxTypeTrack    = mp4.StrToBoxType("trkn")
	boxTypeDisc     = mp4.StrToBoxType("disk")
	boxTypeCopy     = mp4.StrToBoxType("cprt")
	boxTypeLyrics   = mp4.BoxType{0xA9, 'l', 'y', 'r'}
	boxTypeCover    = mp4.StrToBoxType("covr")
	boxTypeAdvisory = mp4.StrToBoxType("rtng")
	boxTypePlID     = mp4.StrToBoxType("plID")
	boxTypeAtID     = mp4.StrToBoxType("atID")
	boxTypeCnID     = mp4.StrToBoxType("cnID")
)

// mp4Picture represents a single covr data sub-atom payload.
type mp4Picture struct {
	dataType uint32
	dataLang uint32
	data     []byte
}

// mp4Tags models parsed iTunes ilst metadata used by AM Tagger.
type mp4Tags struct {
	Title          []string
	Artist         []string
	Album          []string
	AlbumArtist    []string
	Composer       []string
	Genre          []string
	Date           []string
	TrackNumber    uint16
	TrackTotal     uint16
	DiscNumber     uint16
	DiscTotal      uint16
	Copyright      []string
	Lyrics         []string
	ItunesAdvisory uint8
	ItunesAlbumID  uint64
	ItunesArtistID uint64
	CatalogID      uint64
	Custom         map[string][]string
	Pictures       []mp4Picture
}

type mp4RawBox struct {
	typ     mp4.BoxType
	payload []byte
}

type mp4DataAtom struct {
	dataType uint32
	dataLang uint32
	data     []byte
}

func readM4ATags(path string) (map[string][]string, error) {
	m, err := readMP4Meta(path)
	if err != nil {
		return nil, err
	}
	return m.toTagMap(), nil
}

func readMP4Meta(path string) (*mp4Tags, error) {
	f, err := os.Open(path) //nolint:gosec // G304: path is already validated by inspect()
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	topBoxes, moovIdx, err := scanMP4TopLevel(f)
	if err != nil {
		return nil, err
	}
	moovRaw, err := readBoxPayload(f, topBoxes[moovIdx])
	if err != nil {
		return nil, err
	}
	ilstPayload, found, err := findIlstPayload(moovRaw)
	if err != nil {
		return nil, err
	}
	if !found {
		return &mp4Tags{}, nil
	}
	return parseIlst(ilstPayload)
}

func (m *mp4Tags) toTagMap() map[string][]string {
	tags := map[string][]string{}
	set := func(k string, vals []string) {
		if len(vals) > 0 {
			tags[k] = slices.Clone(vals)
		}
	}
	set("TITLE", m.Title)
	set("ARTIST", m.Artist)
	set("ALBUM", m.Album)
	set("ALBUMARTIST", m.AlbumArtist)
	set("COMPOSER", m.Composer)
	set("GENRE", m.Genre)
	set("DATE", m.Date)
	set("COPYRIGHT", m.Copyright)
	set("LYRICS", m.Lyrics)
	if m.TrackNumber > 0 || m.TrackTotal > 0 {
		if m.TrackTotal > 0 {
			tags["TRACKNUMBER"] = []string{fmt.Sprintf("%d/%d", m.TrackNumber, m.TrackTotal)}
		} else {
			tags["TRACKNUMBER"] = []string{strconv.FormatUint(uint64(m.TrackNumber), 10)}
		}
	}
	if m.DiscNumber > 0 || m.DiscTotal > 0 {
		if m.DiscTotal > 0 {
			tags["DISCNUMBER"] = []string{fmt.Sprintf("%d/%d", m.DiscNumber, m.DiscTotal)}
		} else {
			tags["DISCNUMBER"] = []string{strconv.FormatUint(uint64(m.DiscNumber), 10)}
		}
	}
	for k, vals := range m.Custom {
		if len(vals) > 0 {
			tags[k] = slices.Clone(vals)
		}
	}
	if m.ItunesAlbumID > 0 {
		id := strconv.FormatUint(m.ItunesAlbumID, 10)
		if !slices.Contains(tags["ITUNESALBUMID"], id) {
			tags["ITUNESALBUMID"] = append([]string{id}, tags["ITUNESALBUMID"]...)
		}
	}
	return tags
}

func scanMP4TopLevel(r io.ReadSeeker) ([]mp4.BoxInfo, int, error) {
	fileSize, err := r.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, -1, err
	}
	if fileSize < mp4.SmallHeaderSize {
		return nil, -1, fmt.Errorf("%w: file too small", ErrInvalidMP4)
	}
	if _, err = r.Seek(0, io.SeekStart); err != nil {
		return nil, -1, err
	}
	var (
		boxes   []mp4.BoxInfo
		hasFtyp bool
		moovIdx = -1
		pos     uint64
		total   = uint64(fileSize)
	)
	for pos < total {
		if total-pos < mp4.SmallHeaderSize {
			return nil, -1, fmt.Errorf("%w: truncated top-level box header", ErrInvalidMP4)
		}
		bi, err := mp4.ReadBoxInfo(r)
		if err != nil {
			return nil, -1, fmt.Errorf("%w: %w", ErrInvalidMP4, err)
		}
		if bi.Size < bi.HeaderSize || bi.Offset+bi.Size > total {
			return nil, -1, fmt.Errorf("%w: invalid box size for %s", ErrInvalidMP4, bi.Type.String())
		}
		if bi.Type == mp4.BoxTypeFtyp() {
			hasFtyp = true
		}
		if bi.Type == mp4.BoxTypeMoov() && moovIdx < 0 {
			moovIdx = len(boxes)
		}
		boxes = append(boxes, *bi)
		pos = bi.Offset + bi.Size
		if _, err = bi.SeekToEnd(r); err != nil {
			return nil, -1, err
		}
	}
	if !hasFtyp || moovIdx < 0 {
		return nil, -1, fmt.Errorf("%w: missing ftyp or moov box", ErrInvalidMP4)
	}
	return boxes, moovIdx, nil
}

func readBoxPayload(r io.ReadSeeker, bi mp4.BoxInfo) ([]byte, error) {
	payloadSize := bi.Size - bi.HeaderSize
	if payloadSize > mp4MaxMoovLen {
		return nil, fmt.Errorf("%w: %s box exceeds size limit (%d bytes)", ErrInvalidMP4, bi.Type.String(), payloadSize)
	}
	if _, err := bi.SeekToPayload(r); err != nil {
		return nil, err
	}
	buf := make([]byte, payloadSize)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidMP4, err)
	}
	return buf, nil
}

func splitRawBoxes(data []byte) ([]mp4RawBox, error) {
	var boxes []mp4RawBox
	br := bytes.NewReader(data)
	total := uint64(len(data))
	var pos uint64
	for pos < total {
		if total-pos < mp4.SmallHeaderSize {
			return nil, fmt.Errorf("%w: truncated child box header", ErrInvalidMP4)
		}
		bi, err := mp4.ReadBoxInfo(br)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidMP4, err)
		}
		if bi.Size < bi.HeaderSize || bi.Offset+bi.Size > total {
			return nil, fmt.Errorf("%w: child box %s exceeds parent bounds", ErrInvalidMP4, bi.Type.String())
		}
		start := bi.Offset + bi.HeaderSize
		end := bi.Offset + bi.Size
		boxes = append(boxes, mp4RawBox{
			typ:     bi.Type,
			payload: data[start:end],
		})
		pos = end
		if _, err = bi.SeekToEnd(br); err != nil {
			return nil, err
		}
	}
	return boxes, nil
}

func encodeRawBox(typ mp4.BoxType, payload []byte) []byte {
	total := uint64(mp4.SmallHeaderSize) + uint64(len(payload))
	bi := &mp4.BoxInfo{
		Type: typ,
		Size: total,
	}
	if total > math.MaxUint32 {
		bi.HeaderSize = mp4.LargeHeaderSize
		bi.Size = uint64(mp4.LargeHeaderSize) + uint64(len(payload))
	}
	hdr := mp4.EncodeBoxInfo(bi)
	out := make([]byte, 0, len(hdr)+len(payload))
	out = append(out, hdr...)
	out = append(out, payload...)
	return out
}

func splitMetaPayload(metaPayload []byte) ([]byte, []mp4RawBox, error) {
	if len(metaPayload) < 4 {
		return nil, nil, fmt.Errorf("%w: truncated meta box", ErrInvalidMP4)
	}
	kids, err := splitRawBoxes(metaPayload[4:])
	if err != nil {
		return nil, nil, err
	}
	return metaPayload[:4], kids, nil
}

func findIlstPayload(moovPayload []byte) ([]byte, bool, error) {
	moovChildren, err := splitRawBoxes(moovPayload)
	if err != nil {
		return nil, false, err
	}
	for _, b := range moovChildren {
		if b.typ != mp4.BoxTypeUdta() {
			continue
		}
		udtaChildren, err := splitRawBoxes(b.payload)
		if err != nil {
			return nil, false, err
		}
		for _, u := range udtaChildren {
			if u.typ != mp4.BoxTypeMeta() {
				continue
			}
			_, metaChildren, err := splitMetaPayload(u.payload)
			if err != nil {
				return nil, false, err
			}
			for _, m := range metaChildren {
				if m.typ == mp4.BoxTypeIlst() {
					return m.payload, true, nil
				}
			}
		}
	}
	return nil, false, nil
}

func parseDataAtoms(payload []byte) ([]mp4DataAtom, error) {
	children, err := splitRawBoxes(payload)
	if err != nil {
		return nil, err
	}
	var out []mp4DataAtom
	for _, c := range children {
		if c.typ != mp4.BoxTypeData() || len(c.payload) < 8 {
			continue
		}
		out = append(out, mp4DataAtom{
			dataType: binary.BigEndian.Uint32(c.payload[:4]),
			dataLang: binary.BigEndian.Uint32(c.payload[4:8]),
			data:     c.payload[8:],
		})
	}
	return out, nil
}

func decodeTextData(atoms []mp4DataAtom) []string {
	var out []string
	for _, a := range atoms {
		if a.dataType == mp4DataTypeUTF8 || a.dataType == mp4DataTypeBinary {
			out = append(out, string(a.data))
		}
	}
	return out
}

func decodeUintBE(b []byte) uint64 {
	var v uint64
	for _, x := range b {
		v = (v << 8) | uint64(x)
	}
	return v
}

func parseFreeformAtom(payload []byte) (mean, name string, values []string, ok bool, err error) {
	children, err := splitRawBoxes(payload)
	if err != nil {
		return "", "", nil, false, err
	}
	var dataAtoms []mp4DataAtom
	for _, c := range children {
		switch c.typ {
		case boxTypeMean:
			if len(c.payload) >= 4 {
				mean = string(c.payload[4:])
			}
		case boxTypeName:
			if len(c.payload) >= 4 {
				name = string(c.payload[4:])
			}
		case mp4.BoxTypeData():
			if len(c.payload) >= 8 {
				dataAtoms = append(dataAtoms, mp4DataAtom{
					dataType: binary.BigEndian.Uint32(c.payload[:4]),
					dataLang: binary.BigEndian.Uint32(c.payload[4:8]),
					data:     c.payload[8:],
				})
			}
		}
	}
	if mean == "" || name == "" {
		return mean, name, nil, false, nil
	}
	return mean, name, decodeTextData(dataAtoms), true, nil
}

func parseIlst(ilstPayload []byte) (*mp4Tags, error) {
	items, err := splitRawBoxes(ilstPayload)
	if err != nil {
		return nil, err
	}
	m := &mp4Tags{Custom: map[string][]string{}}
	for _, item := range items {
		if err := applyIlstItem(m, item); err != nil {
			return nil, err
		}
	}
	return m, nil
}

func applyIlstItem(m *mp4Tags, item mp4RawBox) error {
	if item.typ == boxTypeFreeform {
		mean, name, vals, ok, err := parseFreeformAtom(item.payload)
		if err != nil {
			return err
		}
		if ok && strings.EqualFold(mean, mp4ITunesMean) && len(vals) > 0 {
			k := strings.ToUpper(name)
			m.Custom[k] = append(m.Custom[k], vals...)
		}
		return nil
	}
	atoms, err := parseDataAtoms(item.payload)
	if err != nil {
		return err
	}
	if len(atoms) == 0 {
		return nil
	}
	switch item.typ {
	case boxTypeTitle:
		m.Title = append(m.Title, decodeTextData(atoms)...)
	case boxTypeArtist:
		m.Artist = append(m.Artist, decodeTextData(atoms)...)
	case boxTypeAlbum:
		m.Album = append(m.Album, decodeTextData(atoms)...)
	case boxTypeAlbArt:
		m.AlbumArtist = append(m.AlbumArtist, decodeTextData(atoms)...)
	case boxTypeComposer:
		m.Composer = append(m.Composer, decodeTextData(atoms)...)
	case boxTypeGenre:
		m.Genre = append(m.Genre, decodeTextData(atoms)...)
	case boxTypeDate:
		m.Date = append(m.Date, decodeTextData(atoms)...)
	case boxTypeCopy:
		m.Copyright = append(m.Copyright, decodeTextData(atoms)...)
	case boxTypeLyrics:
		m.Lyrics = append(m.Lyrics, decodeTextData(atoms)...)
	case boxTypeTrack:
		m.TrackNumber, m.TrackTotal = decodePairBytes(atoms[0].data)
	case boxTypeDisc:
		m.DiscNumber, m.DiscTotal = decodePairBytes(atoms[0].data)
	case boxTypeCover:
		for _, a := range atoms {
			m.Pictures = append(m.Pictures, mp4Picture{
				dataType: a.dataType,
				dataLang: a.dataLang,
				data:     slices.Clone(a.data),
			})
		}
	default:
		applyIlstIntItem(m, item.typ, atoms[0].data)
	}
	return nil
}

func applyIlstIntItem(m *mp4Tags, typ mp4.BoxType, data []byte) {
	if len(data) == 0 {
		return
	}
	switch typ {
	case boxTypeAdvisory:
		m.ItunesAdvisory = data[len(data)-1]
	case boxTypePlID:
		if len(data) <= 8 {
			m.ItunesAlbumID = decodeUintBE(data)
		}
	case boxTypeAtID:
		if len(data) <= 8 {
			m.ItunesArtistID = decodeUintBE(data)
		}
	case boxTypeCnID:
		if len(data) <= 8 {
			m.CatalogID = decodeUintBE(data)
		}
	}
}

func decodePairBytes(data []byte) (num, total uint16) {
	if len(data) >= 4 {
		num = binary.BigEndian.Uint16(data[2:4])
	}
	if len(data) >= 6 {
		total = binary.BigEndian.Uint16(data[4:6])
	}
	return num, total
}

func encodeDataAtom(dataType, dataLang uint32, data []byte) []byte {
	payload := make([]byte, 8+len(data))
	binary.BigEndian.PutUint32(payload[:4], dataType)
	binary.BigEndian.PutUint32(payload[4:8], dataLang)
	copy(payload[8:], data)
	return encodeRawBox(mp4.BoxTypeData(), payload)
}

func encodeTextBox(typ mp4.BoxType, values []string) []byte {
	var body []byte
	for _, v := range values {
		body = append(body, encodeDataAtom(mp4DataTypeUTF8, 0, []byte(v))...)
	}
	return encodeRawBox(typ, body)
}

func encodePairBox(typ mp4.BoxType, num, total uint16, eightBytes bool) []byte {
	size := 6
	if eightBytes {
		size = 8
	}
	data := make([]byte, size)
	binary.BigEndian.PutUint16(data[2:4], num)
	binary.BigEndian.PutUint16(data[4:6], total)
	return encodeRawBox(typ, encodeDataAtom(mp4DataTypeBinary, 0, data))
}

func encodeFreeformBox(mean, name string, values []string) []byte {
	meanPayload := make([]byte, 4+len(mean))
	copy(meanPayload[4:], mean)
	namePayload := make([]byte, 4+len(name))
	copy(namePayload[4:], name)

	var body []byte
	body = append(body, encodeRawBox(boxTypeMean, meanPayload)...)
	body = append(body, encodeRawBox(boxTypeName, namePayload)...)
	for _, v := range values {
		body = append(body, encodeDataAtom(mp4DataTypeUTF8, 0, []byte(v))...)
	}
	return encodeRawBox(boxTypeFreeform, body)
}

func detectMP4ImageType(data []byte) uint32 {
	if len(data) >= 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n" {
		return mp4DataTypePNG
	}
	return mp4DataTypeJPEG
}

func encodeCoverBox(pics []mp4Picture) []byte {
	var body []byte
	for _, p := range pics {
		if len(p.data) == 0 {
			continue
		}
		body = append(body, encodeDataAtom(p.dataType, p.dataLang, p.data)...)
	}
	if len(body) == 0 {
		return nil
	}
	return encodeRawBox(boxTypeCover, body)
}

func parsePairValue(s string) (uint16, uint16, bool) {
	a, b, _ := strings.Cut(strings.TrimSpace(s), "/")
	n1, err1 := strconv.ParseUint(strings.TrimSpace(a), 10, 16)
	var n2 uint64
	var err2 error
	if strings.TrimSpace(b) != "" {
		n2, err2 = strconv.ParseUint(strings.TrimSpace(b), 10, 16)
	}
	if err1 != nil && err2 != nil {
		return 0, 0, false
	}
	if err1 != nil {
		n1 = 0
	}
	if err2 != nil {
		n2 = 0
	}
	if n1 == 0 && n2 == 0 {
		return 0, 0, false
	}
	return uint16(n1), uint16(n2), true
}

func standardBoxForKey(key string) (mp4.BoxType, bool) {
	switch key {
	case "TITLE":
		return boxTypeTitle, true
	case "ARTIST":
		return boxTypeArtist, true
	case "ALBUM":
		return boxTypeAlbum, true
	case "ALBUMARTIST":
		return boxTypeAlbArt, true
	case "COMPOSER":
		return boxTypeComposer, true
	case "GENRE":
		return boxTypeGenre, true
	case "DATE":
		return boxTypeDate, true
	case "TRACKNUMBER":
		return boxTypeTrack, true
	case "DISCNUMBER":
		return boxTypeDisc, true
	case "COPYRIGHT":
		return boxTypeCopy, true
	case "LYRICS":
		return boxTypeLyrics, true
	default:
		return mp4.BoxType{}, false
	}
}

func retainExistingIlst(existingIlst []byte, replacedStd map[mp4.BoxType]bool, replacedCustom map[string]bool, replaceCover bool) (kept []byte, pictures []mp4Picture, err error) {
	items, err := splitRawBoxes(existingIlst)
	if err != nil {
		return nil, nil, err
	}
	for _, item := range items {
		switch {
		case item.typ == boxTypeCover:
			if !replaceCover {
				kept = append(kept, encodeRawBox(item.typ, item.payload)...)
				continue
			}
			atoms, err := parseDataAtoms(item.payload)
			if err != nil {
				return nil, nil, err
			}
			for _, a := range atoms {
				pictures = append(pictures, mp4Picture{
					dataType: a.dataType,
					dataLang: a.dataLang,
					data:     slices.Clone(a.data),
				})
			}
		case item.typ == boxTypeFreeform:
			mean, name, _, ok, err := parseFreeformAtom(item.payload)
			if err != nil {
				return nil, nil, err
			}
			if !ok || !strings.EqualFold(mean, mp4ITunesMean) || !replacedCustom[strings.ToUpper(name)] {
				kept = append(kept, encodeRawBox(item.typ, item.payload)...)
			}
		case !replacedStd[item.typ]:
			kept = append(kept, encodeRawBox(item.typ, item.payload)...)
		}
	}
	return kept, pictures, nil
}

func buildMP4Ilst(existingIlst []byte, tags map[string][]string, clearExisting bool, cover []byte) ([]byte, error) {
	replacedStd := map[mp4.BoxType]bool{}
	replacedCustom := map[string]bool{}
	for k := range tags {
		upper := strings.ToUpper(k)
		if bt, ok := standardBoxForKey(upper); ok {
			replacedStd[bt] = true
			if bt == boxTypeGenre {
				replacedStd[boxTypeGnre] = true
			}
		} else {
			replacedCustom[upper] = true
		}
	}

	var (
		out      []byte
		pictures []mp4Picture
		err      error
	)
	if !clearExisting && len(existingIlst) > 0 {
		out, pictures, err = retainExistingIlst(existingIlst, replacedStd, replacedCustom, len(cover) > 0)
		if err != nil {
			return nil, err
		}
	}

	for _, key := range slices.Sorted(maps.Keys(tags)) {
		vals := tags[key]
		if len(vals) == 0 {
			continue
		}
		out = appendEncodedTag(out, strings.ToUpper(key), vals)
	}

	if len(cover) > 0 {
		pic := mp4Picture{
			dataType: detectMP4ImageType(cover),
			data:     cover,
		}
		if len(pictures) > 0 {
			pictures[0] = pic
		} else {
			pictures = append(pictures, pic)
		}
		out = append(out, encodeCoverBox(pictures)...)
	}

	return out, nil
}

func appendEncodedTag(out []byte, upper string, vals []string) []byte {
	switch upper {
	case "TITLE", "ARTIST", "ALBUM", "ALBUMARTIST", "COMPOSER", "GENRE", "DATE", "COPYRIGHT", "LYRICS":
		bt, _ := standardBoxForKey(upper)
		return append(out, encodeTextBox(bt, vals)...)
	case "TRACKNUMBER":
		if num, total, ok := parsePairValue(vals[0]); ok {
			return append(out, encodePairBox(boxTypeTrack, num, total, true)...)
		}
		return out
	case "DISCNUMBER":
		if num, total, ok := parsePairValue(vals[0]); ok {
			return append(out, encodePairBox(boxTypeDisc, num, total, false)...)
		}
		return out
	default:
		return append(out, encodeFreeformBox(mp4ITunesMean, upper, vals)...)
	}
}

func buildDefaultMetaHdlr() ([]byte, error) {
	var buf bytes.Buffer
	h := &mp4.Hdlr{
		HandlerType: [4]byte{'m', 'd', 'i', 'r'},
	}
	if _, err := mp4.Marshal(&buf, h, mp4.Context{}); err != nil {
		return nil, err
	}
	return encodeRawBox(mp4.BoxTypeHdlr(), buf.Bytes()), nil
}

func rebuildMetaBox(existingMeta []byte, tags map[string][]string, clearExisting bool, cover []byte) ([]byte, error) {
	var (
		fullHdr  = []byte{0, 0, 0, 0}
		children []mp4RawBox
		err      error
	)
	if len(existingMeta) > 0 {
		fullHdr, children, err = splitMetaPayload(existingMeta)
		if err != nil {
			return nil, err
		}
	}

	var (
		existingIlst []byte
		hasHdlr      bool
		kept         []mp4RawBox
	)
	for _, c := range children {
		switch c.typ {
		case mp4.BoxTypeIlst():
			existingIlst = c.payload
		case mp4.BoxTypeHdlr():
			hasHdlr = true
			kept = append(kept, c)
		default:
			kept = append(kept, c)
		}
	}

	newIlst, err := buildMP4Ilst(existingIlst, tags, clearExisting, cover)
	if err != nil {
		return nil, err
	}

	var payload []byte
	payload = append(payload, fullHdr...)
	if !hasHdlr {
		hdlrBox, err := buildDefaultMetaHdlr()
		if err != nil {
			return nil, err
		}
		payload = append(payload, hdlrBox...)
	}
	for _, c := range kept {
		payload = append(payload, encodeRawBox(c.typ, c.payload)...)
	}
	payload = append(payload, encodeRawBox(mp4.BoxTypeIlst(), newIlst)...)
	return encodeRawBox(mp4.BoxTypeMeta(), payload), nil
}

func rebuildUdtaBox(existingUdta []byte, tags map[string][]string, clearExisting bool, cover []byte) ([]byte, error) {
	var (
		children []mp4RawBox
		err      error
	)
	if len(existingUdta) > 0 {
		children, err = splitRawBoxes(existingUdta)
		if err != nil {
			return nil, err
		}
	}

	var (
		payload  []byte
		replaced bool
	)
	for _, c := range children {
		if c.typ == mp4.BoxTypeMeta() && !replaced {
			metaBox, err := rebuildMetaBox(c.payload, tags, clearExisting, cover)
			if err != nil {
				return nil, err
			}
			payload = append(payload, metaBox...)
			replaced = true
			continue
		}
		payload = append(payload, encodeRawBox(c.typ, c.payload)...)
	}
	if !replaced {
		metaBox, err := rebuildMetaBox(nil, tags, clearExisting, cover)
		if err != nil {
			return nil, err
		}
		payload = append(payload, metaBox...)
	}
	return encodeRawBox(mp4.BoxTypeUdta(), payload), nil
}

func rebuildMoovWithoutOffsets(moovPayload []byte, tags map[string][]string, clearExisting bool, cover []byte) ([]byte, error) {
	children, err := splitRawBoxes(moovPayload)
	if err != nil {
		return nil, err
	}
	var (
		payload  []byte
		replaced bool
	)
	for _, c := range children {
		if c.typ == mp4.BoxTypeUdta() && !replaced {
			udtaBox, err := rebuildUdtaBox(c.payload, tags, clearExisting, cover)
			if err != nil {
				return nil, err
			}
			payload = append(payload, udtaBox...)
			replaced = true
			continue
		}
		payload = append(payload, encodeRawBox(c.typ, c.payload)...)
	}
	if !replaced {
		udtaBox, err := rebuildUdtaBox(nil, tags, clearExisting, cover)
		if err != nil {
			return nil, err
		}
		payload = append(payload, udtaBox...)
	}
	return encodeRawBox(mp4.BoxTypeMoov(), payload), nil
}

// patchMoovChunkOffsets updates every trak/mdia/minf/stbl/{stco,co64} offset pointing
// at or after oldMoovEnd. If a 32-bit stco entry would overflow uint32, it fails cleanly.
func patchMoovChunkOffsets(moovBox []byte, oldMoovSize, oldMoovEnd uint64) ([]byte, error) {
	delta := int64(len(moovBox)) - int64(oldMoovSize) //nolint:gosec // moov size is bounded by mp4MaxMoovLen
	if delta == 0 {
		return moovBox, nil
	}
	return rewriteMoovChunkBoxes(moovBox, delta, oldMoovEnd)
}

func shiftChunkOffset(off uint64, delta int64, oldMoovEnd uint64) (uint64, error) {
	if off < oldMoovEnd {
		return off, nil
	}
	if delta >= 0 {
		u := uint64(delta)
		if off > math.MaxUint64-u {
			return 0, fmt.Errorf("%w: chunk offset overflow", ErrInvalidMP4)
		}
		return off + u, nil
	}
	neg := uint64(-delta)
	if off < neg {
		return 0, fmt.Errorf("%w: chunk offset underflow", ErrInvalidMP4)
	}
	return off - neg, nil
}

func rewriteMoovChunkBoxes(moovBox []byte, delta int64, oldMoovEnd uint64) ([]byte, error) {
	boxes, err := splitRawBoxes(moovBox)
	if err != nil || len(boxes) != 1 || boxes[0].typ != mp4.BoxTypeMoov() {
		return nil, fmt.Errorf("%w: expected single moov box", ErrInvalidMP4)
	}
	return rewriteBoxTree(boxes[0].typ, boxes[0].payload, 0, delta, oldMoovEnd)
}

func isChunkPathContainer(depth int, typ mp4.BoxType) bool {
	switch depth {
	case 0:
		return typ == mp4.BoxTypeMoov()
	case 1:
		return typ == mp4.BoxTypeTrak()
	case 2:
		return typ == mp4.BoxTypeMdia()
	case 3:
		return typ == mp4.BoxTypeMinf()
	case 4:
		return typ == mp4.BoxTypeStbl()
	default:
		return false
	}
}

func rewriteBoxTree(typ mp4.BoxType, payload []byte, depth int, delta int64, oldMoovEnd uint64) ([]byte, error) {
	if isChunkPathContainer(depth, typ) {
		children, err := splitRawBoxes(payload)
		if err != nil {
			return nil, err
		}
		var out []byte
		for _, c := range children {
			b, err := rewriteBoxTree(c.typ, c.payload, depth+1, delta, oldMoovEnd)
			if err != nil {
				return nil, err
			}
			out = append(out, b...)
		}
		return encodeRawBox(typ, out), nil
	}
	if depth == 5 && typ == mp4.BoxTypeStco() {
		return rewriteStcoBox(payload, delta, oldMoovEnd)
	}
	if depth == 5 && typ == mp4.BoxTypeCo64() {
		return rewriteCo64Box(payload, delta, oldMoovEnd)
	}
	return encodeRawBox(typ, payload), nil
}

func rewriteStcoBox(payload []byte, delta int64, oldMoovEnd uint64) ([]byte, error) {
	var stco mp4.Stco
	if _, err := mp4.Unmarshal(bytes.NewReader(payload), uint64(len(payload)), &stco, mp4.Context{}); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidMP4, err)
	}
	for i, off := range stco.ChunkOffset {
		shifted, err := shiftChunkOffset(uint64(off), delta, oldMoovEnd)
		if err != nil {
			return nil, err
		}
		if shifted > math.MaxUint32 {
			return nil, fmt.Errorf("%w: stco offset exceeds uint32", ErrInvalidMP4)
		}
		stco.ChunkOffset[i] = uint32(shifted)
	}
	var buf bytes.Buffer
	if _, err := mp4.Marshal(&buf, &stco, mp4.Context{}); err != nil {
		return nil, err
	}
	return encodeRawBox(mp4.BoxTypeStco(), buf.Bytes()), nil
}

func rewriteCo64Box(payload []byte, delta int64, oldMoovEnd uint64) ([]byte, error) {
	var co64 mp4.Co64
	if _, err := mp4.Unmarshal(bytes.NewReader(payload), uint64(len(payload)), &co64, mp4.Context{}); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidMP4, err)
	}
	for i, off := range co64.ChunkOffset {
		shifted, err := shiftChunkOffset(off, delta, oldMoovEnd)
		if err != nil {
			return nil, err
		}
		co64.ChunkOffset[i] = shifted
	}
	var buf bytes.Buffer
	if _, err := mp4.Marshal(&buf, &co64, mp4.Context{}); err != nil {
		return nil, err
	}
	return encodeRawBox(mp4.BoxTypeCo64(), buf.Bytes()), nil
}

func writeM4AAudio(root, stage *os.Root, old, name string, want os.FileInfo, tags map[string][]string, clearExisting bool, cover []byte) (os.FileInfo, error) {
	src, err := root.Open(old)
	if err != nil {
		return nil, err
	}
	defer func() { _ = src.Close() }()

	info, err := src.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(info, want) {
		return nil, ErrChanged
	}

	topBoxes, moovIdx, err := scanMP4TopLevel(src)
	if err != nil {
		return nil, err
	}
	oldMoov := topBoxes[moovIdx]
	moovPayload, err := readBoxPayload(src, oldMoov)
	if err != nil {
		return nil, err
	}

	newMoov, err := rebuildMoovWithoutOffsets(moovPayload, tags, clearExisting, cover)
	if err != nil {
		return nil, err
	}
	newMoov, err = patchMoovChunkOffsets(newMoov, oldMoov.Size, oldMoov.Offset+oldMoov.Size)
	if err != nil {
		return nil, err
	}

	dst, err := stage.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, want.Mode().Perm())
	if err != nil {
		return nil, err
	}

	writeErr := func() error {
		for i, bi := range topBoxes {
			if i == moovIdx {
				if _, err := dst.Write(newMoov); err != nil {
					return err
				}
				continue
			}
			if _, err := bi.SeekToStart(src); err != nil {
				return err
			}
			if _, err := io.CopyN(dst, src, int64(bi.Size)); err != nil { //nolint:gosec // bi.Size <= file size validated by scanMP4TopLevel
				return err
			}
		}
		return nil
	}()

	var id os.FileInfo
	if writeErr == nil {
		id, writeErr = dst.Stat()
	}
	if closeErr := dst.Close(); writeErr == nil {
		writeErr = closeErr
	}
	return id, writeErr
}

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

type mp4RawBox struct {
	typ     mp4.BoxType
	payload []byte
}

type mp4DataAtom struct {
	dataType uint32
	dataLang uint32
	data     []byte
}

func readM4AIlst(path string) ([]byte, bool, error) {
	f, err := os.Open(path) //nolint:gosec // G304: path is already validated by inspect()
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = f.Close() }()

	topBoxes, moovIdx, err := scanMP4TopLevel(f)
	if err != nil {
		return nil, false, err
	}
	moovRaw, err := readBoxPayload(f, topBoxes[moovIdx])
	if err != nil {
		return nil, false, err
	}
	return findIlstPayload(moovRaw)
}

func readM4ATags(path string) (map[string][]string, error) {
	ilstPayload, found, err := readM4AIlst(path)
	if err != nil || !found {
		return map[string][]string{}, err
	}
	return parseIlstTags(ilstPayload)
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

func encodedBoxSize(payloadLen uint64) uint64 {
	total := uint64(mp4.SmallHeaderSize) + payloadLen
	if total > math.MaxUint32 {
		return uint64(mp4.LargeHeaderSize) + payloadLen
	}
	return total
}

func encodeRawBox(typ mp4.BoxType, payload []byte) []byte {
	size := encodedBoxSize(uint64(len(payload)))
	bi := &mp4.BoxInfo{
		Type: typ,
		Size: size,
	}
	if size > math.MaxUint32 {
		bi.HeaderSize = mp4.LargeHeaderSize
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

func parseFreeformAtom(payload []byte, wantValues bool) (mean, name string, values []string, err error) {
	children, err := splitRawBoxes(payload)
	if err != nil {
		return "", "", nil, err
	}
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
			if !wantValues || len(c.payload) < 8 {
				continue
			}
			dt := binary.BigEndian.Uint32(c.payload[:4])
			if dt == mp4DataTypeUTF8 || dt == mp4DataTypeBinary {
				values = append(values, string(c.payload[8:]))
			}
		}
	}
	if mean == "" || name == "" {
		return "", "", nil, nil
	}
	return mean, name, values, nil
}

func standardKeyForTextBox(typ mp4.BoxType) (string, bool) {
	switch typ {
	case boxTypeTitle:
		return "TITLE", true
	case boxTypeArtist:
		return "ARTIST", true
	case boxTypeAlbum:
		return "ALBUM", true
	case boxTypeAlbArt:
		return "ALBUMARTIST", true
	case boxTypeComposer:
		return "COMPOSER", true
	case boxTypeGenre:
		return "GENRE", true
	case boxTypeDate:
		return "DATE", true
	case boxTypeCopy:
		return "COPYRIGHT", true
	case boxTypeLyrics:
		return "LYRICS", true
	default:
		return "", false
	}
}

func formatPairValue(num, total uint16) string {
	if num == 0 && total == 0 {
		return ""
	}
	if total > 0 {
		return fmt.Sprintf("%d/%d", num, total)
	}
	return strconv.FormatUint(uint64(num), 10)
}

func parseIlstTags(ilstPayload []byte) (map[string][]string, error) {
	items, err := splitRawBoxes(ilstPayload)
	if err != nil {
		return nil, err
	}
	tags := map[string][]string{}
	var plID uint64
	for _, item := range items {
		if item.typ == boxTypeFreeform {
			mean, name, vals, err := parseFreeformAtom(item.payload, true)
			if err != nil {
				return nil, err
			}
			if strings.EqualFold(mean, mp4ITunesMean) && len(vals) > 0 {
				k := strings.ToUpper(name)
				tags[k] = append(tags[k], vals...)
			}
			continue
		}
		if key, ok := standardKeyForTextBox(item.typ); ok {
			atoms, err := parseDataAtoms(item.payload)
			if err != nil {
				return nil, err
			}
			if vals := decodeTextData(atoms); len(vals) > 0 {
				tags[key] = append(tags[key], vals...)
			}
			continue
		}
		switch item.typ {
		case boxTypeTrack, boxTypeDisc, boxTypeAdvisory, boxTypePlID, boxTypeAtID, boxTypeCnID:
			atoms, err := parseDataAtoms(item.payload)
			if err != nil {
				return nil, err
			}
			if len(atoms) == 0 {
				continue
			}
			applyIlstBinaryTag(tags, item.typ, atoms[0].data, &plID)
		}
	}
	if plID > 0 {
		id := strconv.FormatUint(plID, 10)
		if !slices.Contains(tags["ITUNESALBUMID"], id) {
			tags["ITUNESALBUMID"] = append([]string{id}, tags["ITUNESALBUMID"]...)
		}
	}
	return tags, nil
}

func applyIlstBinaryTag(tags map[string][]string, typ mp4.BoxType, data []byte, plID *uint64) {
	switch typ {
	case boxTypeTrack:
		if v := formatPairValue(decodePairBytes(data)); v != "" {
			tags["TRACKNUMBER"] = []string{v}
		}
	case boxTypeDisc:
		if v := formatPairValue(decodePairBytes(data)); v != "" {
			tags["DISCNUMBER"] = []string{v}
		}
	case boxTypeAdvisory:
		if len(data) > 0 {
			tags["ITUNESADVISORY"] = []string{strconv.FormatUint(uint64(data[len(data)-1]), 10)}
		}
	case boxTypePlID:
		if len(data) > 0 && len(data) <= 8 {
			*plID = decodeUintBE(data)
		}
	case boxTypeAtID:
		if len(data) > 0 && len(data) <= 8 {
			tags["ITUNESARTISTID"] = []string{strconv.FormatUint(decodeUintBE(data), 10)}
		}
	case boxTypeCnID:
		if len(data) > 0 && len(data) <= 8 {
			tags["ITUNESCATALOGID"] = []string{strconv.FormatUint(decodeUintBE(data), 10)}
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
	a, b, _ := strings.Cut(s, "/")
	n1, err1 := strconv.ParseUint(strings.TrimSpace(a), 10, 16)
	if err1 != nil {
		n1 = 0
	}
	n2, err2 := strconv.ParseUint(strings.TrimSpace(b), 10, 16)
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

func retainExistingIlst(existingIlst []byte, tags map[string][]string, replaceCover bool) (kept []byte, secondaryPics []mp4Picture, err error) {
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
			for _, a := range atoms[min(1, len(atoms)):] {
				secondaryPics = append(secondaryPics, mp4Picture(a))
			}
		case item.typ == boxTypeFreeform:
			mean, name, _, err := parseFreeformAtom(item.payload, false)
			if err != nil {
				return nil, nil, err
			}
			if !strings.EqualFold(mean, mp4ITunesMean) || !replacedCustom[strings.ToUpper(name)] {
				kept = append(kept, encodeRawBox(item.typ, item.payload)...)
			}
		case !replacedStd[item.typ]:
			kept = append(kept, encodeRawBox(item.typ, item.payload)...)
		}
	}
	return kept, secondaryPics, nil
}

func buildMP4Ilst(existingIlst []byte, tags map[string][]string, clearExisting bool, cover []byte) ([]byte, error) {
	var (
		out           []byte
		secondaryPics []mp4Picture
		err           error
	)
	if !clearExisting && len(existingIlst) > 0 {
		out, secondaryPics, err = retainExistingIlst(existingIlst, tags, len(cover) > 0)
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
		pics := make([]mp4Picture, 0, 1+len(secondaryPics))
		pics = append(pics, mp4Picture{
			dataType: detectMP4ImageType(cover),
			data:     cover,
		})
		pics = append(pics, secondaryPics...)
		out = append(out, encodeCoverBox(pics)...)
	}

	return out, nil
}

func appendEncodedTag(out []byte, upper string, vals []string) []byte {
	switch upper {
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
		if bt, ok := standardBoxForKey(upper); ok {
			return append(out, encodeTextBox(bt, vals)...)
		}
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

func rebuildUdtaPayload(existingUdta []byte, tags map[string][]string, clearExisting bool, cover []byte) ([]byte, error) {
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
	return payload, nil
}

// rebuildMoov replaces/creates udta.meta.ilst and shifts every trak's stco/co64
// offsets pointing at or after oldMoovEnd in a single moov assembly pass.
func rebuildMoov(moovPayload []byte, oldMoovSize, oldMoovEnd uint64, tags map[string][]string, clearExisting bool, cover []byte) ([]byte, error) {
	children, err := splitRawBoxes(moovPayload)
	if err != nil {
		return nil, err
	}
	replaced := false
	for i := range children {
		if children[i].typ == mp4.BoxTypeUdta() {
			udtaPayload, err := rebuildUdtaPayload(children[i].payload, tags, clearExisting, cover)
			if err != nil {
				return nil, err
			}
			children[i].payload = udtaPayload
			replaced = true
			break
		}
	}
	if !replaced {
		udtaPayload, err := rebuildUdtaPayload(nil, tags, clearExisting, cover)
		if err != nil {
			return nil, err
		}
		children = append(children, mp4RawBox{typ: mp4.BoxTypeUdta(), payload: udtaPayload})
	}

	var payloadLen uint64
	for _, c := range children {
		payloadLen += encodedBoxSize(uint64(len(c.payload)))
	}
	newMoovSize := encodedBoxSize(payloadLen)
	delta := int64(newMoovSize) - int64(oldMoovSize) //nolint:gosec // moov size is bounded by mp4MaxMoovLen

	if delta != 0 {
		for i := range children {
			if children[i].typ != mp4.BoxTypeTrak() {
				continue
			}
			rewritten, err := rewriteTrakPayload(children[i].payload, delta, oldMoovEnd)
			if err != nil {
				return nil, err
			}
			children[i].payload = rewritten
		}
	}

	payload := make([]byte, 0, payloadLen)
	for _, c := range children {
		payload = append(payload, encodeRawBox(c.typ, c.payload)...)
	}
	return encodeRawBox(mp4.BoxTypeMoov(), payload), nil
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

func rewriteTrakPayload(trakPayload []byte, delta int64, oldMoovEnd uint64) ([]byte, error) {
	return rewriteTrakChildren(trakPayload, 0, delta, oldMoovEnd)
}

func isTrakPathContainer(depth int, typ mp4.BoxType) bool {
	switch depth {
	case 0:
		return typ == mp4.BoxTypeMdia()
	case 1:
		return typ == mp4.BoxTypeMinf()
	case 2:
		return typ == mp4.BoxTypeStbl()
	default:
		return false
	}
}

func rewriteTrakChildren(payload []byte, depth int, delta int64, oldMoovEnd uint64) ([]byte, error) {
	children, err := splitRawBoxes(payload)
	if err != nil {
		return nil, err
	}
	var out []byte
	for _, c := range children {
		switch {
		case isTrakPathContainer(depth, c.typ):
			sub, err := rewriteTrakChildren(c.payload, depth+1, delta, oldMoovEnd)
			if err != nil {
				return nil, err
			}
			out = append(out, encodeRawBox(c.typ, sub)...)
		case depth == 3 && c.typ == mp4.BoxTypeStco():
			b, err := rewriteStcoBox(c.payload, delta, oldMoovEnd)
			if err != nil {
				return nil, err
			}
			out = append(out, b...)
		case depth == 3 && c.typ == mp4.BoxTypeCo64():
			b, err := rewriteCo64Box(c.payload, delta, oldMoovEnd)
			if err != nil {
				return nil, err
			}
			out = append(out, b...)
		default:
			out = append(out, encodeRawBox(c.typ, c.payload)...)
		}
	}
	return out, nil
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

	newMoov, err := rebuildMoov(moovPayload, oldMoov.Size, oldMoov.Offset+oldMoov.Size, tags, clearExisting, cover)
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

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
	mp4DataTypeInt    uint32 = 21

	mp4ITunesMean      = "com.apple.iTunes"
	mp4MaxMoovLen      = 256 << 20 // 256 MiB safety bound for in-memory moov processing
	mp4FreePaddingSize = 4096      // default free box padding appended on full rewrite
	mp4MaxInPlaceFree  = 16 << 20  // max free padding kept in-place before reclaiming space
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

func seekM4AChild(r io.ReadSeeker, start, end uint64, want mp4.BoxType) (mp4.BoxInfo, bool, error) {
	if _, err := r.Seek(int64(start), io.SeekStart); err != nil { //nolint:gosec // start <= validated file size
		return mp4.BoxInfo{}, false, err
	}
	pos := start
	for pos < end {
		if end-pos < mp4.SmallHeaderSize {
			return mp4.BoxInfo{}, false, fmt.Errorf("%w: truncated child box header", ErrInvalidMP4)
		}
		bi, err := mp4.ReadBoxInfo(r)
		if err != nil {
			return mp4.BoxInfo{}, false, fmt.Errorf("%w: %w", ErrInvalidMP4, err)
		}
		if bi.Size < bi.HeaderSize || bi.Offset+bi.Size > end {
			return mp4.BoxInfo{}, false, fmt.Errorf("%w: child box %s exceeds parent bounds", ErrInvalidMP4, bi.Type.String())
		}
		if bi.Type == want {
			return *bi, true, nil
		}
		pos = bi.Offset + bi.Size
		if _, err = bi.SeekToEnd(r); err != nil {
			return mp4.BoxInfo{}, false, err
		}
	}
	return mp4.BoxInfo{}, false, nil
}

func seekM4AIlst(r io.ReadSeeker) (mp4.BoxInfo, bool, error) {
	topBoxes, moovIdx, err := scanMP4TopLevel(r)
	if err != nil {
		return mp4.BoxInfo{}, false, err
	}
	moov := topBoxes[moovIdx]
	udta, ok, err := seekM4AChild(r, moov.Offset+moov.HeaderSize, moov.Offset+moov.Size, mp4.BoxTypeUdta())
	if err != nil || !ok {
		return mp4.BoxInfo{}, false, err
	}
	meta, ok, err := seekM4AChild(r, udta.Offset+udta.HeaderSize, udta.Offset+udta.Size, mp4.BoxTypeMeta())
	if err != nil || !ok {
		return mp4.BoxInfo{}, false, err
	}
	if meta.Size-meta.HeaderSize < 4 {
		return mp4.BoxInfo{}, false, fmt.Errorf("%w: truncated meta box", ErrInvalidMP4)
	}
	return seekM4AChild(r, meta.Offset+meta.HeaderSize+4, meta.Offset+meta.Size, mp4.BoxTypeIlst())
}

func readM4AIlst(path string) ([]byte, bool, error) {
	f, err := os.Open(path) //nolint:gosec // G304: path is already validated by inspect()
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = f.Close() }()

	ilst, found, err := seekM4AIlst(f)
	if err != nil || !found {
		return nil, false, err
	}
	payload, err := readBoxPayload(f, ilst)
	if err != nil {
		return nil, false, err
	}
	return payload, true, nil
}

func readM4ATags(path string) (map[string][]string, error) {
	f, err := os.Open(path) //nolint:gosec // G304: path is already validated by inspect()
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return readM4ATagsFrom(f)
}

func isWantedIlstItem(typ mp4.BoxType) bool {
	if typ == boxTypeFreeform {
		return true
	}
	if _, ok := standardKeyForTextBox(typ); ok {
		return true
	}
	switch typ {
	case boxTypeTrack, boxTypeDisc, boxTypeAdvisory, boxTypePlID, boxTypeAtID, boxTypeCnID:
		return true
	default:
		return false
	}
}

func readM4ATagsFrom(r io.ReadSeeker) (map[string][]string, error) {
	ilst, found, err := seekM4AIlst(r)
	if err != nil || !found {
		return map[string][]string{}, err
	}
	start := ilst.Offset + ilst.HeaderSize
	end := ilst.Offset + ilst.Size
	if _, err := r.Seek(int64(start), io.SeekStart); err != nil { //nolint:gosec // start <= validated file size
		return nil, err
	}
	tags := map[string][]string{}
	var (
		plID uint64
		pos  = start
	)
	for pos < end {
		if end-pos < mp4.SmallHeaderSize {
			return nil, fmt.Errorf("%w: truncated child box header", ErrInvalidMP4)
		}
		bi, err := mp4.ReadBoxInfo(r)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidMP4, err)
		}
		if bi.Size < bi.HeaderSize || bi.Offset+bi.Size > end {
			return nil, fmt.Errorf("%w: child box %s exceeds parent bounds", ErrInvalidMP4, bi.Type.String())
		}
		pos = bi.Offset + bi.Size
		if !isWantedIlstItem(bi.Type) {
			if _, err = bi.SeekToEnd(r); err != nil {
				return nil, err
			}
			continue
		}
		payload, err := readBoxPayload(r, *bi)
		if err != nil {
			return nil, err
		}
		if err := parseIlstItem(tags, mp4RawBox{typ: bi.Type, payload: payload}, &plID); err != nil {
			return nil, err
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

func appendRawBox(dst []byte, typ mp4.BoxType, payload []byte) []byte {
	size := encodedBoxSize(uint64(len(payload)))
	bi := &mp4.BoxInfo{
		Type: typ,
		Size: size,
	}
	if size > math.MaxUint32 {
		bi.HeaderSize = mp4.LargeHeaderSize
	}
	dst = append(dst, mp4.EncodeBoxInfo(bi)...)
	return append(dst, payload...)
}

func encodeRawBox(typ mp4.BoxType, payload []byte) []byte {
	out := make([]byte, 0, encodedBoxSize(uint64(len(payload))))
	return appendRawBox(out, typ, payload)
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

func parseIlstItem(tags map[string][]string, item mp4RawBox, plID *uint64) error {
	if item.typ == boxTypeFreeform {
		mean, name, vals, err := parseFreeformAtom(item.payload, true)
		if err != nil {
			return err
		}
		if strings.EqualFold(mean, mp4ITunesMean) && len(vals) > 0 {
			k := strings.ToUpper(name)
			tags[k] = append(tags[k], vals...)
		}
		return nil
	}
	if key, ok := standardKeyForTextBox(item.typ); ok {
		atoms, err := parseDataAtoms(item.payload)
		if err != nil {
			return err
		}
		if vals := decodeTextData(atoms); len(vals) > 0 {
			tags[key] = append(tags[key], vals...)
		}
		return nil
	}
	switch item.typ {
	case boxTypeTrack, boxTypeDisc, boxTypeAdvisory, boxTypePlID, boxTypeAtID, boxTypeCnID:
		atoms, err := parseDataAtoms(item.payload)
		if err != nil {
			return err
		}
		if len(atoms) > 0 {
			applyIlstBinaryTag(tags, item.typ, atoms[0].data, plID)
		}
	}
	return nil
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

func appendDataAtom(dst []byte, dataType, dataLang uint32, data []byte) []byte {
	payloadLen := uint64(8 + len(data))
	size := encodedBoxSize(payloadLen)
	bi := &mp4.BoxInfo{Type: mp4.BoxTypeData(), Size: size}
	if size > math.MaxUint32 {
		bi.HeaderSize = mp4.LargeHeaderSize
	}
	dst = append(dst, mp4.EncodeBoxInfo(bi)...)
	dst = binary.BigEndian.AppendUint32(dst, dataType)
	dst = binary.BigEndian.AppendUint32(dst, dataLang)
	return append(dst, data...)
}

func encodeDataAtom(dataType, dataLang uint32, data []byte) []byte {
	out := make([]byte, 0, encodedBoxSize(uint64(8+len(data))))
	return appendDataAtom(out, dataType, dataLang, data)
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

func encodeUintBox(typ mp4.BoxType, v uint64, width int) []byte {
	data := make([]byte, width)
	for i := width - 1; i >= 0; i-- {
		data[i] = byte(v)
		v >>= 8
	}
	return encodeRawBox(typ, encodeDataAtom(mp4DataTypeInt, 0, data))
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
	if detectPictureMIME(data) == "image/png" {
		return mp4DataTypePNG
	}
	return mp4DataTypeJPEG
}

func appendCoverBox(dst []byte, pics []mp4Picture) []byte {
	var bodyLen uint64
	for _, p := range pics {
		if len(p.data) == 0 {
			continue
		}
		bodyLen += encodedBoxSize(uint64(8 + len(p.data)))
	}
	if bodyLen == 0 {
		return dst
	}
	size := encodedBoxSize(bodyLen)
	bi := &mp4.BoxInfo{Type: boxTypeCover, Size: size}
	if size > math.MaxUint32 {
		bi.HeaderSize = mp4.LargeHeaderSize
	}
	dst = slices.Grow(dst, int(size)) //nolint:gosec // cover size is bounded by caller
	dst = append(dst, mp4.EncodeBoxInfo(bi)...)
	for _, p := range pics {
		if len(p.data) == 0 {
			continue
		}
		dst = appendDataAtom(dst, p.dataType, p.dataLang, p.data)
	}
	return dst
}

func encodeCoverBox(pics []mp4Picture) []byte {
	return appendCoverBox(nil, pics)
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
	case "ITUNESADVISORY":
		return boxTypeAdvisory, true
	case "ITUNESALBUMID":
		return boxTypePlID, true
	case "ITUNESCATALOGID":
		return boxTypeCnID, true
	case "ITUNESARTISTID":
		return boxTypeAtID, true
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
		out = appendCoverBox(out, pics)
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
	case "ITUNESADVISORY":
		if v, err := strconv.ParseUint(strings.TrimSpace(vals[0]), 10, 8); err == nil {
			return append(out, encodeUintBox(boxTypeAdvisory, v, 1)...)
		}
		return out
	case "ITUNESALBUMID":
		if v, err := strconv.ParseUint(strings.TrimSpace(vals[0]), 10, 64); err == nil {
			return append(out, encodeUintBox(boxTypePlID, v, 8)...)
		}
		return out
	case "ITUNESCATALOGID", "ITUNESARTISTID":
		if v, err := strconv.ParseUint(strings.TrimSpace(vals[0]), 10, 64); err == nil {
			bt, _ := standardBoxForKey(upper)
			width := 4
			if v > math.MaxUint32 {
				width = 8
			}
			return append(out, encodeUintBox(bt, v, width)...)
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
		case mp4.BoxTypeFree():
			// Reclaim existing free padding; caller pads at moov/top level as needed.
		default:
			kept = append(kept, c)
		}
	}

	newIlst, err := buildMP4Ilst(existingIlst, tags, clearExisting, cover)
	if err != nil {
		return nil, err
	}

	var hdlrBox []byte
	if !hasHdlr {
		hdlrBox, err = buildDefaultMetaHdlr()
		if err != nil {
			return nil, err
		}
	}
	payloadLen := uint64(len(fullHdr) + len(hdlrBox))
	for _, c := range kept {
		payloadLen += encodedBoxSize(uint64(len(c.payload)))
	}
	payloadLen += encodedBoxSize(uint64(len(newIlst)))

	size := encodedBoxSize(payloadLen)
	bi := &mp4.BoxInfo{Type: mp4.BoxTypeMeta(), Size: size}
	if size > math.MaxUint32 {
		bi.HeaderSize = mp4.LargeHeaderSize
	}
	out := make([]byte, 0, size)
	out = append(out, mp4.EncodeBoxInfo(bi)...)
	out = append(out, fullHdr...)
	out = append(out, hdlrBox...)
	for _, c := range kept {
		out = appendRawBox(out, c.typ, c.payload)
	}
	out = appendRawBox(out, mp4.BoxTypeIlst(), newIlst)
	return out, nil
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
		metaBox  []byte
		kept     []mp4RawBox
		replaced bool
	)
	for _, c := range children {
		if c.typ == mp4.BoxTypeFree() {
			continue
		}
		if c.typ == mp4.BoxTypeMeta() && !replaced {
			metaBox, err = rebuildMetaBox(c.payload, tags, clearExisting, cover)
			if err != nil {
				return nil, err
			}
			replaced = true
			continue
		}
		kept = append(kept, c)
	}
	if !replaced {
		metaBox, err = rebuildMetaBox(nil, tags, clearExisting, cover)
		if err != nil {
			return nil, err
		}
	}

	payloadLen := uint64(len(metaBox))
	for _, c := range kept {
		payloadLen += encodedBoxSize(uint64(len(c.payload)))
	}
	payload := make([]byte, 0, payloadLen)
	for _, c := range kept {
		payload = appendRawBox(payload, c.typ, c.payload)
	}
	payload = append(payload, metaBox...)
	return payload, nil
}

func buildMoovChildren(moovPayload []byte, tags map[string][]string, clearExisting bool, cover []byte) ([]mp4RawBox, uint64, error) {
	rawChildren, err := splitRawBoxes(moovPayload)
	if err != nil {
		return nil, 0, err
	}
	children := make([]mp4RawBox, 0, len(rawChildren)+1)
	replaced := false
	for _, c := range rawChildren {
		if c.typ == mp4.BoxTypeFree() {
			continue
		}
		if c.typ == mp4.BoxTypeUdta() && !replaced {
			udtaPayload, err := rebuildUdtaPayload(c.payload, tags, clearExisting, cover)
			if err != nil {
				return nil, 0, err
			}
			c.payload = udtaPayload
			replaced = true
		}
		children = append(children, c)
	}
	if !replaced {
		udtaPayload, err := rebuildUdtaPayload(nil, tags, clearExisting, cover)
		if err != nil {
			return nil, 0, err
		}
		children = append(children, mp4RawBox{typ: mp4.BoxTypeUdta(), payload: udtaPayload})
	}

	var payloadLen uint64
	for _, c := range children {
		payloadLen += encodedBoxSize(uint64(len(c.payload)))
	}
	return children, payloadLen, nil
}

func appendMoovBox(dst []byte, children []mp4RawBox, payloadLen uint64) []byte {
	size := encodedBoxSize(payloadLen)
	bi := &mp4.BoxInfo{Type: mp4.BoxTypeMoov(), Size: size}
	if size > math.MaxUint32 {
		bi.HeaderSize = mp4.LargeHeaderSize
	}
	dst = slices.Grow(dst, int(size)) //nolint:gosec // moov size is bounded by mp4MaxMoovLen
	dst = append(dst, mp4.EncodeBoxInfo(bi)...)
	for _, c := range children {
		dst = appendRawBox(dst, c.typ, c.payload)
	}
	return dst
}

func encodeMoovBox(children []mp4RawBox, payloadLen uint64) []byte {
	return appendMoovBox(nil, children, payloadLen)
}

func makeFreeBox(totalSize uint64) []byte {
	return encodeRawBox(mp4.BoxTypeFree(), make([]byte, totalSize-mp4.SmallHeaderSize))
}

// finalizeMoovForRewrite appends default free padding, shifts trak stco/co64
// offsets pointing at or after oldMoovEnd, and encodes the full moov box.
func finalizeMoovForRewrite(children []mp4RawBox, payloadLen, oldMoovSize, oldMoovEnd uint64) ([]byte, error) {
	children = append(children, mp4RawBox{typ: mp4.BoxTypeFree(), payload: make([]byte, mp4FreePaddingSize-mp4.SmallHeaderSize)})
	payloadLen += mp4FreePaddingSize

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
	return encodeMoovBox(children, payloadLen), nil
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

// planM4AInPlace checks whether the rebuilt moov can be written directly into
// the existing file without moving mdat. It returns the exact bytes to write at
// topBoxes[moovIdx].Offset, an optional file truncation size (-1 if none), and
// whether an in-place write is possible.
func planM4AInPlace(topBoxes []mp4.BoxInfo, moovIdx int, children []mp4RawBox, corePayloadLen uint64) ([]byte, int64, bool) {
	oldMoov := topBoxes[moovIdx]
	coreMoovSize := encodedBoxSize(corePayloadLen)

	// Fast path 1: moov is at the end of the file (only optional free boxes after it).
	isTrailing := true
	for _, bi := range topBoxes[moovIdx+1:] {
		if bi.Type != mp4.BoxTypeFree() {
			isTrailing = false
			break
		}
	}
	if isTrailing {
		newMoov := encodeMoovBox(children, corePayloadLen)
		last := topBoxes[len(topBoxes)-1]
		origEnd := int64(last.Offset + last.Size)             //nolint:gosec // validated file size
		newEnd := int64(oldMoov.Offset) + int64(len(newMoov)) //nolint:gosec // validated offset
		truncateTo := int64(-1)
		if newEnd < origEnd {
			truncateTo = newEnd
		}
		return newMoov, truncateTo, true
	}

	// Fast path 2: new moov fits inside existing moov box (pad internally with free box).
	if coreMoovSize <= oldMoov.Size {
		rem := oldMoov.Size - coreMoovSize
		if rem == 0 || (rem >= mp4.SmallHeaderSize && rem <= mp4MaxInPlaceFree) {
			if rem >= mp4.SmallHeaderSize {
				children = append(children, mp4RawBox{typ: mp4.BoxTypeFree(), payload: make([]byte, rem-mp4.SmallHeaderSize)})
				corePayloadLen += rem
			}
			return encodeMoovBox(children, corePayloadLen), -1, true
		}
	}

	// Fast path 3: new moov fits into existing moov plus contiguous following top-level free boxes.
	avail := oldMoov.Size
	for _, bi := range topBoxes[moovIdx+1:] {
		if bi.Type != mp4.BoxTypeFree() {
			break
		}
		avail += bi.Size
	}
	if avail > oldMoov.Size && coreMoovSize <= avail {
		rem := avail - coreMoovSize
		if rem == 0 || (rem >= mp4.SmallHeaderSize && rem <= mp4MaxInPlaceFree) {
			out := make([]byte, 0, avail)
			out = appendMoovBox(out, children, corePayloadLen)
			if rem >= mp4.SmallHeaderSize {
				out = appendRawBox(out, mp4.BoxTypeFree(), make([]byte, rem-mp4.SmallHeaderSize))
			}
			return out, -1, true
		}
	}

	return nil, -1, false
}

type mp4Format struct{}

func (mp4Format) readTags(path string) (map[string][]string, error) {
	return readM4ATags(path)
}

func (mp4Format) writeAudio(req writeRequest) (bool, os.FileInfo, error) {
	tags := mp4TagsFromUpdate(req.update)
	return writeM4AAudio(
		req.root, req.stage, req.oldName, req.stageName, req.wantInfo,
		tags, req.update.Clear, req.update.Cover, req.beforeInPlace,
	)
}

func mp4TagsFromUpdate(u TagUpdate) map[string][]string {
	tags := map[string][]string{}
	set := func(key, val string) {
		if val != "" {
			tags[key] = []string{val}
		}
	}
	setMulti := func(key string, vals []string) {
		if len(vals) == 0 {
			return
		}
		if u.M4ASingleValue {
			tags[key] = []string{strings.Join(vals, ", ")}
			return
		}
		tags[key] = vals
	}
	set("TITLE", u.Title)
	setMulti("ARTIST", u.Artists)
	set("ALBUM", u.Album)
	setMulti("ALBUMARTIST", u.AlbumArtists)
	setMulti("COMPOSER", u.Composers)
	set("GENRE", u.Genre)
	set("DATE", u.Date)
	if u.HasTrack {
		tags["TRACKNUMBER"] = []string{fmt.Sprintf("%d/%d", u.Track, u.TrackTotal)}
	}
	if u.HasDisc {
		tags["DISCNUMBER"] = []string{fmt.Sprintf("%d/%d", u.Disc, u.DiscTotal)}
	}
	set("ISRC", u.ISRC)
	set("UPC", u.UPC)
	set("LABEL", u.Label)
	set("COPYRIGHT", u.Copyright)
	set("ITUNESADVISORY", u.Advisory)
	set("ITUNESALBUMID", u.ITunesAlbumID)
	set("ITUNESCATALOGID", u.ITunesCatalogID)
	set("ITUNESARTISTID", u.ITunesArtistID)
	set("LYRICS", u.Lyrics)
	for _, key := range slices.Sorted(maps.Keys(u.Credits)) {
		if key == "" || strings.ContainsRune(key, 0) {
			continue
		}
		tags[key] = append(tags[key], u.Credits[key]...)
	}
	return tags
}

func writeM4AAudio(root, stage *os.Root, old, name string, want os.FileInfo, tags map[string][]string, clearExisting bool, cover []byte, beforeInPlace func() error) (bool, os.FileInfo, error) {
	src, err := openCheckedAudio(root, old, os.O_RDWR, want)
	if err != nil {
		return false, nil, err
	}
	defer func() {
		if src != nil {
			_ = src.Close()
		}
	}()

	topBoxes, moovIdx, err := scanMP4TopLevel(src)
	if err != nil {
		return false, nil, err
	}
	oldMoov := topBoxes[moovIdx]
	moovPayload, err := readBoxPayload(src, oldMoov)
	if err != nil {
		return false, nil, err
	}

	children, corePayloadLen, err := buildMoovChildren(moovPayload, tags, clearExisting, cover)
	if err != nil {
		return false, nil, err
	}

	if inPlaceBytes, truncateTo, ok := planM4AInPlace(topBoxes, moovIdx, children, corePayloadLen); ok {
		if beforeInPlace != nil {
			if err := beforeInPlace(); err != nil {
				return false, nil, err
			}
		}
		_, writeErr := src.WriteAt(inPlaceBytes, int64(oldMoov.Offset)) //nolint:gosec // box offset fits int64 file offset
		if writeErr == nil && truncateTo >= 0 {
			writeErr = src.Truncate(truncateTo)
		}
		closeErr := src.Close()
		src = nil
		if writeErr != nil {
			return true, nil, writeErr
		}
		return true, nil, closeErr
	}

	// Fallback: full staged rewrite with default free padding and chunk offset adjustment.
	newMoov, err := finalizeMoovForRewrite(children, corePayloadLen, oldMoov.Size, oldMoov.Offset+oldMoov.Size)
	if err != nil {
		return false, nil, err
	}

	dst, err := stage.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, want.Mode().Perm())
	if err != nil {
		return false, nil, err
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
			if _, err := copyLargeN(dst, src, int64(bi.Size)); err != nil { //nolint:gosec // bi.Size <= file size validated by scanMP4TopLevel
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
	if srcCloseErr := src.Close(); writeErr == nil {
		writeErr = srcCloseErr
	}
	src = nil
	return false, id, writeErr
}

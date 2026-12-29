package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/abema/go-mp4"

	"am-tagger/internal/config"
)

type parsedFLACPicture struct {
	picType uint32
	mime    string
	desc    string
	width   uint32
	height  uint32
	depth   uint32
	data    []byte
}

func readTagsForTest(t *testing.T, path string) map[string][]string {
	t.Helper()
	var (
		tags map[string][]string
		err  error
	)
	if isFLAC(path) {
		tags, err = readFLACTags(path)
	} else {
		tags, err = readM4ATags(path)
	}
	must(t, err)
	return tags
}

func parseFLACPictureBlock(t *testing.T, raw []byte) parsedFLACPicture {
	t.Helper()
	if len(raw) < 32 {
		t.Fatalf("truncated FLAC picture block: %d bytes", len(raw))
	}
	off := 0
	u32 := func() uint32 {
		if off+4 > len(raw) {
			t.Fatalf("truncated FLAC picture uint32 at %d", off)
		}
		v := binary.BigEndian.Uint32(raw[off : off+4])
		off += 4
		return v
	}
	picType := u32()
	mimeLen := int(u32())
	mime := string(raw[off : off+mimeLen])
	off += mimeLen
	descLen := int(u32())
	desc := string(raw[off : off+descLen])
	off += descLen
	width := u32()
	height := u32()
	depth := u32()
	_ = u32() // indexed color count
	dataLen := int(u32())
	data := slices.Clone(raw[off : off+dataLen])
	return parsedFLACPicture{
		picType: picType,
		mime:    mime,
		desc:    desc,
		width:   width,
		height:  height,
		depth:   depth,
		data:    data,
	}
}

func parseFLACSampleRate(t *testing.T, streamInfo []byte) uint32 {
	t.Helper()
	if len(streamInfo) != flacStreamInfoSize {
		t.Fatalf("unexpected STREAMINFO size: %d", len(streamInfo))
	}
	// Bits 80..99 (bytes 10..12 top 20 bits) store sample rate in Hz.
	return (uint32(streamInfo[10]) << 12) | (uint32(streamInfo[11]) << 4) | (uint32(streamInfo[12]) >> 4)
}

func encodeTestFLACPictureBlock(picType uint32, mime, desc string, imgData []byte) []byte {
	buf := make([]byte, 0, 32+len(mime)+len(desc)+len(imgData))
	buf = binary.BigEndian.AppendUint32(buf, picType)
	buf = binary.BigEndian.AppendUint32(buf, checkedUint32(len(mime)))
	buf = append(buf, mime...)
	buf = binary.BigEndian.AppendUint32(buf, checkedUint32(len(desc)))
	buf = append(buf, desc...)
	buf = binary.BigEndian.AppendUint32(buf, 0)
	buf = binary.BigEndian.AppendUint32(buf, 0)
	buf = binary.BigEndian.AppendUint32(buf, 0)
	buf = binary.BigEndian.AppendUint32(buf, 0)
	buf = binary.BigEndian.AppendUint32(buf, checkedUint32(len(imgData)))
	buf = append(buf, imgData...)
	return buf
}

func writeFLACFixture(t *testing.T, path string, comments map[string][]string, pictures [][]byte) {
	t.Helper()
	orig, err := os.ReadFile(path)
	must(t, err)
	br := bytes.NewReader(orig)
	hdr, err := parseFLACHeader(br)
	must(t, err)
	audio, err := io.ReadAll(br)
	must(t, err)

	var entries []vorbisEntry
	for k, vals := range comments {
		for _, v := range vals {
			entries = append(entries, vorbisEntry{key: k, val: v})
		}
	}
	blocks := []flacBlock{{kind: flacBlockStreamInfo, data: hdr.streamInfo}}
	blocks = append(blocks, hdr.other...)
	if len(entries) > 0 {
		vc, err := encodeVorbisComment(hdr.vendor, entries)
		must(t, err)
		blocks = append(blocks, flacBlock{kind: flacBlockVorbis, data: vc})
	}
	for _, pic := range pictures {
		blocks = append(blocks, flacBlock{kind: flacBlockPicture, data: pic})
	}

	var out bytes.Buffer
	out.WriteString(flacMagic)
	for i, blk := range blocks {
		first := blk.kind & 0x7F
		if i == len(blocks)-1 {
			first |= 0x80
		}
		u := checkedUint32(len(blk.data))
		out.Write([]byte{first, byte((u >> 16) & 0xFF), byte((u >> 8) & 0xFF), byte(u & 0xFF)})
		out.Write(blk.data)
	}
	out.Write(audio)
	must(t, os.WriteFile(path, out.Bytes(), 0o644))
}

func readM4APicturesForTest(t *testing.T, path string) []mp4Picture {
	t.Helper()
	ilst, found, err := readM4AIlst(path)
	must(t, err)
	if !found {
		return nil
	}
	items, err := splitRawBoxes(ilst)
	must(t, err)
	var pics []mp4Picture
	for _, item := range items {
		if item.typ != boxTypeCover {
			continue
		}
		atoms, err := parseDataAtoms(item.payload)
		must(t, err)
		for _, a := range atoms {
			pics = append(pics, mp4Picture(a))
		}
	}
	return pics
}

func readFLACPicturesForTest(t *testing.T, path string) ([]parsedFLACPicture, uint32) {
	t.Helper()
	raw, err := os.ReadFile(path)
	must(t, err)
	hdr, err := parseFLACHeader(bytes.NewReader(raw))
	must(t, err)
	pics := make([]parsedFLACPicture, 0, len(hdr.pictures))
	for _, p := range hdr.pictures {
		pics = append(pics, parseFLACPictureBlock(t, p))
	}
	return pics, parseFLACSampleRate(t, hdr.streamInfo)
}

func extractMP4MdatAndOffsets(t *testing.T, path string) (mdat []byte, stcoOffsets [][]uint32, co64Offsets [][]uint64) {
	t.Helper()
	f, err := os.Open(path)
	must(t, err)
	defer func() { _ = f.Close() }()

	top, _, err := scanMP4TopLevel(f)
	must(t, err)
	var mdatBox mp4.BoxInfo
	foundMdat := false
	for _, bi := range top {
		if bi.Type == mp4.BoxTypeMdat() {
			mdatBox = bi
			foundMdat = true
			mdat, err = readBoxPayload(f, bi)
			must(t, err)
			break
		}
	}
	if !foundMdat {
		t.Fatal("missing mdat box")
	}

	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	stcos, err := mp4.ExtractBoxWithPayload(f, nil, mp4.BoxPath{
		mp4.BoxTypeMoov(), mp4.BoxTypeTrak(), mp4.BoxTypeMdia(), mp4.BoxTypeMinf(), mp4.BoxTypeStbl(), mp4.BoxTypeStco(),
	})
	must(t, err)
	for _, b := range stcos {
		s, ok := b.Payload.(*mp4.Stco)
		if !ok {
			t.Fatalf("unexpected stco payload type %T", b.Payload)
		}
		stcoOffsets = append(stcoOffsets, slices.Clone(s.ChunkOffset))
		for _, off := range s.ChunkOffset {
			u := uint64(off)
			if u < mdatBox.Offset+mdatBox.HeaderSize || u >= mdatBox.Offset+mdatBox.Size {
				t.Fatalf("stco offset %d outside mdat payload [%d, %d)", u, mdatBox.Offset+mdatBox.HeaderSize, mdatBox.Offset+mdatBox.Size)
			}
		}
	}

	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	co64s, err := mp4.ExtractBoxWithPayload(f, nil, mp4.BoxPath{
		mp4.BoxTypeMoov(), mp4.BoxTypeTrak(), mp4.BoxTypeMdia(), mp4.BoxTypeMinf(), mp4.BoxTypeStbl(), mp4.BoxTypeCo64(),
	})
	must(t, err)
	for _, b := range co64s {
		c, ok := b.Payload.(*mp4.Co64)
		if !ok {
			t.Fatalf("unexpected co64 payload type %T", b.Payload)
		}
		co64Offsets = append(co64Offsets, slices.Clone(c.ChunkOffset))
		for _, off := range c.ChunkOffset {
			if off < mdatBox.Offset+mdatBox.HeaderSize || off >= mdatBox.Offset+mdatBox.Size {
				t.Fatalf("co64 offset %d outside mdat payload [%d, %d)", off, mdatBox.Offset+mdatBox.HeaderSize, mdatBox.Offset+mdatBox.Size)
			}
		}
	}
	return mdat, stcoOffsets, co64Offsets
}

func patchMoovPayloadForTest(t *testing.T, moovPayload []byte, delta int64, oldMoovEnd uint64) []byte {
	t.Helper()
	kids, err := splitRawBoxes(moovPayload)
	must(t, err)
	var out []byte
	for _, k := range kids {
		payload := k.payload
		if k.typ == mp4.BoxTypeTrak() && delta != 0 {
			payload, err = rewriteTrakPayload(payload, delta, oldMoovEnd)
			must(t, err)
		}
		out = append(out, encodeRawBox(k.typ, payload)...)
	}
	return encodeRawBox(mp4.BoxTypeMoov(), out)
}

func injectRawIlstItems(t *testing.T, path string, extraItems []mp4RawBox) {
	t.Helper()
	f, err := os.Open(path)
	must(t, err)
	top, moovIdx, err := scanMP4TopLevel(f)
	must(t, err)
	oldMoov := top[moovIdx]
	moovPayload, err := readBoxPayload(f, oldMoov)
	must(t, err)

	moovKids, err := splitRawBoxes(moovPayload)
	must(t, err)
	var newMoovPayload []byte
	for _, c := range moovKids {
		if c.typ != mp4.BoxTypeUdta() {
			newMoovPayload = append(newMoovPayload, encodeRawBox(c.typ, c.payload)...)
			continue
		}
		udtaKids, err := splitRawBoxes(c.payload)
		must(t, err)
		var newUdta []byte
		for _, u := range udtaKids {
			if u.typ != mp4.BoxTypeMeta() {
				newUdta = append(newUdta, encodeRawBox(u.typ, u.payload)...)
				continue
			}
			fullHdr, metaKids, err := splitMetaPayload(u.payload)
			must(t, err)
			var newMeta []byte
			newMeta = append(newMeta, fullHdr...)
			for _, m := range metaKids {
				if m.typ != mp4.BoxTypeIlst() {
					newMeta = append(newMeta, encodeRawBox(m.typ, m.payload)...)
					continue
				}
				var newIlst []byte
				newIlst = append(newIlst, m.payload...)
				for _, extra := range extraItems {
					newIlst = append(newIlst, encodeRawBox(extra.typ, extra.payload)...)
				}
				newMeta = append(newMeta, encodeRawBox(mp4.BoxTypeIlst(), newIlst)...)
			}
			newUdta = append(newUdta, encodeRawBox(mp4.BoxTypeMeta(), newMeta)...)
		}
		newMoovPayload = append(newMoovPayload, encodeRawBox(mp4.BoxTypeUdta(), newUdta)...)
	}

	newMoovSize := encodedBoxSize(uint64(len(newMoovPayload)))
	newMoov := patchMoovPayloadForTest(t, newMoovPayload, int64(newMoovSize)-int64(oldMoov.Size), oldMoov.Offset+oldMoov.Size)

	var out bytes.Buffer
	for i, bi := range top {
		if i == moovIdx {
			out.Write(newMoov)
			continue
		}
		_, err := bi.SeekToStart(f)
		must(t, err)
		_, err = io.CopyN(&out, f, int64(bi.Size))
		must(t, err)
	}
	must(t, f.Close())
	must(t, os.WriteFile(path, out.Bytes(), 0o644))
}

func TestM4APreservesAudioAndUnknownAtoms(t *testing.T) {
	b := sample(t, "preserve.m4a")
	p := b.Files[0].Path
	origMdat, _, _ := extractMP4MdatAndOffsets(t, p)

	// Inject unknown/vendor/iTunes atoms: ©grp, sonm, rtng (Explicit), cnID, atID, and a non-iTunes ---- atom.
	var cnidBytes, atidBytes [4]byte
	binary.BigEndian.PutUint32(cnidBytes[:], 1440857790)
	binary.BigEndian.PutUint32(atidBytes[:], 159260351)
	injectRawIlstItems(t, p, []mp4RawBox{
		{typ: mp4.BoxType{0xA9, 'g', 'r', 'p'}, payload: encodeDataAtom(mp4DataTypeUTF8, 0, []byte("Group A"))},
		{typ: mp4.StrToBoxType("sonm"), payload: encodeDataAtom(mp4DataTypeUTF8, 0, []byte("Sort Title"))},
		{typ: boxTypeAdvisory, payload: encodeDataAtom(21, 0, []byte{1})},
		{typ: boxTypeCnID, payload: encodeDataAtom(21, 0, cnidBytes[:])},
		{typ: boxTypeAtID, payload: encodeDataAtom(21, 0, atidBytes[:])},
		{typ: boxTypeFreeform, payload: func() []byte {
			raw := encodeFreeformBox("org.example.custom", "REPLAYGAIN", []string{"-6.5 dB"})
			return raw[8:]
		}()},
	})

	var err error
	b.Files, err = Scan([]string{p})
	must(t, err)
	b.Options.Clear = false
	b.Options.Fields = map[string]bool{config.FieldTitle: true}
	r := b.Write(t.Context(), nil)
	must(t, r.Items[0].Err)

	afterMdat, stcos, _ := extractMP4MdatAndOffsets(t, p)
	if !bytes.Equal(origMdat, afterMdat) {
		t.Fatal("M4A audio payload changed after incremental rewrite")
	}
	if len(stcos) == 0 || len(stcos[0]) == 0 {
		t.Fatal("expected valid stco chunk offsets")
	}

	tags := readTagsForTest(t, p)
	if !slices.Equal(tags["TITLE"], []string{"春"}) {
		t.Fatalf("expected updated title, got %v", tags["TITLE"])
	}
	if !slices.Equal(tags["ITUNESADVISORY"], []string{"1"}) || !slices.Equal(tags["ITUNESCATALOGID"], []string{"1440857790"}) || !slices.Equal(tags["ITUNESARTISTID"], []string{"159260351"}) {
		t.Fatalf("expected rtng/cnID/atID parsed & preserved, got %v", tags)
	}
	raw, err := os.ReadFile(p)
	must(t, err)
	for _, want := range []string{"Group A", "Sort Title", "org.example.custom", "-6.5 dB", "Lavf60.16.100"} {
		if !bytes.Contains(raw, []byte(want)) {
			t.Fatalf("incremental write dropped existing atom marker %q", want)
		}
	}
}

func TestM4AIncrementalCoverPreservesSecondaryPictures(t *testing.T) {
	b := sample(t, "covers.m4a")
	p := b.Files[0].Path

	var frontJPG, backPNG, newFrontJPG bytes.Buffer
	must(t, jpeg.Encode(&frontJPG, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil))
	must(t, png.Encode(&backPNG, image.NewRGBA(image.Rect(0, 0, 3, 3))))
	must(t, jpeg.Encode(&newFrontJPG, image.NewRGBA(image.Rect(0, 0, 4, 4)), nil))

	covrPayload := encodeCoverBox([]mp4Picture{
		{dataType: mp4DataTypeJPEG, data: frontJPG.Bytes()},
		{dataType: mp4DataTypePNG, data: backPNG.Bytes()},
	})[8:]
	injectRawIlstItems(t, p, []mp4RawBox{{typ: boxTypeCover, payload: covrPayload}})

	var err error
	b.Files, err = Scan([]string{p})
	must(t, err)
	b.Options.Clear = false
	b.Options.Fields = map[string]bool{config.FieldCover: true}
	b.Cover = newFrontJPG.Bytes()
	r := b.Write(t.Context(), nil)
	must(t, r.Items[0].Err)

	pics := readM4APicturesForTest(t, p)
	if len(pics) != 2 {
		t.Fatalf("expected 2 pictures preserved, got %d", len(pics))
	}
	if pics[0].dataType != mp4DataTypeJPEG || !bytes.Equal(pics[0].data, newFrontJPG.Bytes()) {
		t.Fatalf("front cover not replaced at index 0: type=%d", pics[0].dataType)
	}
	if pics[1].dataType != mp4DataTypePNG || !bytes.Equal(pics[1].data, backPNG.Bytes()) {
		t.Fatalf("secondary cover not preserved at index 1: type=%d", pics[1].dataType)
	}

	// Clear mode removes all embedded covers.
	b.Files, err = Scan([]string{p})
	must(t, err)
	b.Options.Clear = true
	b.Options.Fields = map[string]bool{}
	b.Cover = nil
	r = b.Write(t.Context(), nil)
	must(t, r.Items[0].Err)

	pics = readM4APicturesForTest(t, p)
	if len(pics) != 0 {
		t.Fatalf("expected all covers cleared, got %d", len(pics))
	}
}

func buildMP4LayoutForTest(t *testing.T, origRaw []byte, stripUdta, mdatBeforeMoov bool) []byte {
	t.Helper()
	br := bytes.NewReader(origRaw)
	top, moovIdx, err := scanMP4TopLevel(br)
	must(t, err)
	oldMoov := top[moovIdx]
	moovPayload, err := readBoxPayload(br, oldMoov)
	must(t, err)

	if stripUdta {
		kids, err := splitRawBoxes(moovPayload)
		must(t, err)
		var kept []byte
		for _, k := range kids {
			if k.typ == mp4.BoxTypeUdta() {
				continue
			}
			kept = append(kept, encodeRawBox(k.typ, k.payload)...)
		}
		moovPayload = kept
	}
	moovBox := encodeRawBox(mp4.BoxTypeMoov(), moovPayload)

	var ftypRaw, mdatRaw []byte
	var mdatOldOffset uint64
	for i, bi := range top {
		if i == moovIdx {
			continue
		}
		_, err := bi.SeekToStart(br)
		must(t, err)
		buf := make([]byte, bi.Size)
		_, err = io.ReadFull(br, buf)
		must(t, err)
		if bi.Type == mp4.BoxTypeFtyp() {
			ftypRaw = buf
		} else if bi.Type == mp4.BoxTypeMdat() {
			mdatRaw = buf
			mdatOldOffset = bi.Offset
		}
	}

	var mdatNewOffset uint64
	if mdatBeforeMoov {
		mdatNewOffset = uint64(len(ftypRaw))
	} else {
		mdatNewOffset = uint64(len(ftypRaw) + len(moovBox))
	}
	delta := int64(mdatNewOffset) - int64(mdatOldOffset)
	moovBox = patchMoovPayloadForTest(t, moovPayload, delta, 0)

	var out bytes.Buffer
	out.Write(ftypRaw)
	if mdatBeforeMoov {
		out.Write(mdatRaw)
		out.Write(moovBox)
	} else {
		out.Write(moovBox)
		out.Write(mdatRaw)
	}
	return out.Bytes()
}

func TestM4AContainerLayoutsBareAndNonFaststart(t *testing.T) {
	origRaw, err := os.ReadFile("../../testdata/silence.m4a")
	must(t, err)

	var coverBuf bytes.Buffer
	must(t, jpeg.Encode(&coverBuf, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil))

	for _, tc := range []struct {
		name           string
		stripUdta      bool
		mdatBeforeMoov bool
	}{
		{name: "bare-faststart", stripUdta: true, mdatBeforeMoov: false},
		{name: "non-faststart", stripUdta: false, mdatBeforeMoov: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := sample(t, tc.name+".m4a")
			p := b.Files[0].Path
			must(t, os.WriteFile(p, buildMP4LayoutForTest(t, origRaw, tc.stripUdta, tc.mdatBeforeMoov), 0o644))
			origMdat, origStco, _ := extractMP4MdatAndOffsets(t, p)

			var err error
			b.Files, err = Scan([]string{p})
			must(t, err)
			b.Cover = coverBuf.Bytes()
			r := b.Write(t.Context(), nil)
			must(t, r.Items[0].Err)

			afterMdat, afterStco, _ := extractMP4MdatAndOffsets(t, p)
			if !bytes.Equal(origMdat, afterMdat) {
				t.Fatal("mdat audio payload changed")
			}
			if tc.mdatBeforeMoov && !slices.Equal(origStco[0], afterStco[0]) {
				t.Fatalf("non-faststart stco should stay unchanged: before=%v after=%v", origStco[0], afterStco[0])
			}
			if !tc.mdatBeforeMoov && slices.Equal(origStco[0], afterStco[0]) {
				t.Fatalf("faststart stco should shift after adding tags/cover: %v", afterStco[0])
			}

			tags := readTagsForTest(t, p)
			pics := readM4APicturesForTest(t, p)
			if !slices.Equal(tags["TITLE"], []string{"春"}) || len(pics) != 1 || !bytes.Equal(pics[0].data, coverBuf.Bytes()) {
				t.Fatalf("unexpected tags/cover after layout write: tags=%v pics=%d", tags, len(pics))
			}
		})
	}
}

func TestM4A64BitPlIDAndGnreCleanup(t *testing.T) {
	b := sample(t, "plid.m4a")
	p := b.Files[0].Path

	// 3,000,000,001 exceeds math.MaxInt32 (2,147,483,647); stale gnre should be stripped when writing ©gen.
	var plidBytes [8]byte
	binary.BigEndian.PutUint64(plidBytes[:], 3000000001)
	var gnreBytes [2]byte
	binary.BigEndian.PutUint16(gnreBytes[:], 14)

	injectRawIlstItems(t, p, []mp4RawBox{
		{typ: boxTypePlID, payload: encodeDataAtom(21, 0, plidBytes[:])},
		{typ: boxTypeGnre, payload: encodeDataAtom(mp4DataTypeBinary, 0, gnreBytes[:])},
	})

	files, err := Scan([]string{p})
	must(t, err)
	if files[0].Values[config.FieldITunesAlbumID] != "3000000001" {
		t.Fatalf("64-bit plID failed to scan: %+v", files[0].Values)
	}

	// Writing GENRE writes ©gen and strips stale gnre atom.
	b.Files = files
	b.Options.Fields = map[string]bool{config.FieldGenre: true}
	b.Album.Tracks[0].Genre = "Electronic"
	r := b.Write(t.Context(), nil)
	must(t, r.Items[0].Err)

	tags := readTagsForTest(t, p)
	if !slices.Equal(tags["GENRE"], []string{"Electronic"}) {
		t.Fatalf("expected updated genre, got %v", tags["GENRE"])
	}
	raw, err := os.ReadFile(p)
	must(t, err)
	if bytes.Contains(raw, []byte("gnre")) {
		t.Fatal("stale gnre box was not removed when writing custom genre")
	}
}

func convertStcoToCo64ForTest(t *testing.T, moovPayload []byte) []byte {
	t.Helper()
	var walk func(payload []byte, depth int) []byte
	walk = func(payload []byte, depth int) []byte {
		kids, err := splitRawBoxes(payload)
		must(t, err)
		var out []byte
		for _, k := range kids {
			switch {
			case isTrakPathContainer(depth, k.typ):
				out = append(out, encodeRawBox(k.typ, walk(k.payload, depth+1))...)
			case depth == 3 && k.typ == mp4.BoxTypeStco():
				var stco mp4.Stco
				_, err := mp4.Unmarshal(bytes.NewReader(k.payload), uint64(len(k.payload)), &stco, mp4.Context{})
				must(t, err)
				co64 := mp4.Co64{
					FullBox:     stco.FullBox,
					EntryCount:  stco.EntryCount,
					ChunkOffset: make([]uint64, len(stco.ChunkOffset)),
				}
				for i, off := range stco.ChunkOffset {
					co64.ChunkOffset[i] = uint64(off)
				}
				var buf bytes.Buffer
				_, err = mp4.Marshal(&buf, &co64, mp4.Context{})
				must(t, err)
				out = append(out, encodeRawBox(mp4.BoxTypeCo64(), buf.Bytes())...)
			default:
				out = append(out, encodeRawBox(k.typ, k.payload)...)
			}
		}
		return out
	}
	kids, err := splitRawBoxes(moovPayload)
	must(t, err)
	var out []byte
	for _, k := range kids {
		payload := k.payload
		if k.typ == mp4.BoxTypeTrak() {
			payload = walk(payload, 0)
		}
		out = append(out, encodeRawBox(k.typ, payload)...)
	}
	return encodeRawBox(mp4.BoxTypeMoov(), out)
}

func TestM4ACo64MultiTrackAndStcoOverflow(t *testing.T) {
	// 1) Multi-track faststart (moov before mdat) co64 rewriting on a real M4A fixture.
	origRaw, err := os.ReadFile("../../testdata/silence.m4a")
	must(t, err)
	br := bytes.NewReader(origRaw)
	top, moovIdx, err := scanMP4TopLevel(br)
	must(t, err)
	oldMoov := top[moovIdx]
	moovPayload, err := readBoxPayload(br, oldMoov)
	must(t, err)

	// Convert stco to co64 and duplicate the trak box to verify multi-track co64 patching.
	co64Moov := convertStcoToCo64ForTest(t, moovPayload)
	kids, err := splitRawBoxes(co64Moov[8:])
	must(t, err)
	var multiPayload []byte
	for _, k := range kids {
		multiPayload = append(multiPayload, encodeRawBox(k.typ, k.payload)...)
		if k.typ == mp4.BoxTypeTrak() {
			multiPayload = append(multiPayload, encodeRawBox(k.typ, k.payload)...)
		}
	}
	multiMoov := encodeRawBox(mp4.BoxTypeMoov(), multiPayload)

	var ftypRaw, mdatRaw []byte
	var mdatOldOffset uint64
	for i, bi := range top {
		if i == moovIdx {
			continue
		}
		_, err := bi.SeekToStart(br)
		must(t, err)
		buf := make([]byte, bi.Size)
		_, err = io.ReadFull(br, buf)
		must(t, err)
		if bi.Type == mp4.BoxTypeFtyp() {
			ftypRaw = buf
		} else if bi.Type == mp4.BoxTypeMdat() {
			mdatRaw = buf
			mdatOldOffset = bi.Offset
		}
	}
	mdatNewOffset := uint64(len(ftypRaw) + len(multiMoov))
	multiMoov = patchMoovPayloadForTest(t, multiPayload, int64(mdatNewOffset)-int64(mdatOldOffset), 0)

	b := sample(t, "co64-multi.m4a")
	p := b.Files[0].Path
	var out bytes.Buffer
	out.Write(ftypRaw)
	out.Write(multiMoov)
	out.Write(mdatRaw)
	must(t, os.WriteFile(p, out.Bytes(), 0o644))
	origMdat, _, origCo64 := extractMP4MdatAndOffsets(t, p)
	if len(origCo64) != 2 {
		t.Fatalf("expected 2 co64 tracks, got %d", len(origCo64))
	}

	b.Files, err = Scan([]string{p})
	must(t, err)
	r := b.Write(t.Context(), nil)
	must(t, r.Items[0].Err)

	afterMdat, _, afterCo64 := extractMP4MdatAndOffsets(t, p)
	if !bytes.Equal(origMdat, afterMdat) {
		t.Fatal("co64 multi-track mdat changed")
	}
	if len(afterCo64) != 2 || afterCo64[0][0] <= origCo64[0][0] || afterCo64[1][0] <= origCo64[1][0] {
		t.Fatalf("expected both tracks' co64 offsets shifted, before=%v after=%v", origCo64, afterCo64)
	}

	// 2) Verify stco exceeding uint32 fails cleanly with ErrInvalidMP4 instead of silently truncating.
	nearMax := uint32(math.MaxUint32 - 16)
	var stcoBuf bytes.Buffer
	_, err = mp4.Marshal(&stcoBuf, &mp4.Stco{EntryCount: 1, ChunkOffset: []uint32{nearMax}}, mp4.Context{})
	must(t, err)
	stbl := encodeRawBox(mp4.BoxTypeStbl(), encodeRawBox(mp4.BoxTypeStco(), stcoBuf.Bytes()))
	minf := encodeRawBox(mp4.BoxTypeMinf(), stbl)
	mdia := encodeRawBox(mp4.BoxTypeMdia(), minf)
	if _, err := rewriteTrakPayload(mdia, 100, 100); !errors.Is(err, ErrInvalidMP4) {
		t.Fatalf("expected ErrInvalidMP4 when stco exceeds uint32, got %v", err)
	}
}

func TestM4ARejectsInvalidContainer(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)

	badPath := filepath.Join(dir, "not-mp4.m4a")
	must(t, os.WriteFile(badPath, []byte("not an mp4 file at all"), 0o644))
	files, scanErr := Scan([]string{badPath})
	if len(files) != 0 || !errors.Is(scanErr, ErrInvalidMP4) {
		t.Fatalf("expected ErrInvalidMP4 for invalid m4a, got files=%d err=%v", len(files), scanErr)
	}

	truncPath := filepath.Join(dir, "trunc.m4a")
	must(t, os.WriteFile(truncPath, []byte{0, 0, 0, 12, 'f', 't', 'y', 'p', 'M', '4', 'A', ' '}, 0o644))
	if _, err := readM4ATags(truncPath); !errors.Is(err, ErrInvalidMP4) {
		t.Fatalf("expected ErrInvalidMP4 for moov-less m4a, got %v", err)
	}
}

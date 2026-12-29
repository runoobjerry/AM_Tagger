package media

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
)

const (
	flacMagic           = "fLaC"
	flacBlockStreamInfo = 0
	flacBlockPadding    = 1
	flacBlockVorbis     = 4
	flacBlockPicture    = 6
	flacBlockInvalid    = 127
	flacStreamInfoSize  = 34
	flacPaddingSize     = 4096
)

var ErrInvalidFLAC = errors.New("invalid FLAC file")

type flacFormat struct{}

func (flacFormat) readTags(path string) (map[string][]string, error) {
	return readFLACTags(path)
}

func (flacFormat) writeAudio(req writeRequest) (bool, os.FileInfo, error) {
	tags := flacTagsFromUpdate(req.update)
	return writeFLACAudio(
		req.root, req.stage, req.oldName, req.stageName, req.wantInfo,
		tags, req.update.Clear, req.update.Cover, req.beforeInPlace,
	)
}

func flacTagsFromUpdate(u TagUpdate) map[string][]string {
	tags := map[string][]string{}
	set := func(key, val string) {
		if val != "" {
			tags[key] = []string{val}
		}
	}
	set("TITLE", u.Title)
	if len(u.Artists) > 0 {
		tags["ARTIST"] = u.Artists
	}
	set("ALBUM", u.Album)
	if len(u.AlbumArtists) > 0 {
		tags["ALBUMARTIST"] = u.AlbumArtists
	}
	if len(u.Composers) > 0 {
		tags["COMPOSER"] = u.Composers
	}
	set("GENRE", u.Genre)
	set("DATE", u.Date)
	if u.HasTrack {
		if u.Track > 0 {
			tags["TRACKNUMBER"] = []string{strconv.Itoa(u.Track)}
		}
		if u.TrackTotal > 0 {
			tags["TRACKTOTAL"] = []string{strconv.Itoa(u.TrackTotal)}
			tags["TOTALTRACKS"] = nil
		}
	}
	if u.HasDisc {
		if u.Disc > 0 {
			tags["DISCNUMBER"] = []string{strconv.Itoa(u.Disc)}
		}
		if u.DiscTotal > 0 {
			tags["DISCTOTAL"] = []string{strconv.Itoa(u.DiscTotal)}
			tags["TOTALDISCS"] = nil
		}
	}
	set("ISRC", u.ISRC)
	if u.UPC != "" {
		tags["BARCODE"] = []string{u.UPC}
		tags["UPC"] = nil
	}
	set("LABEL", u.Label)
	set("COPYRIGHT", u.Copyright)
	set("ITUNESADVISORY", u.Advisory)
	set("ITUNESALBUMID", u.ITunesAlbumID)
	set("ITUNESCATALOGID", u.ITunesCatalogID)
	set("ITUNESARTISTID", u.ITunesArtistID)
	set("LYRICS", u.Lyrics)
	for _, key := range slices.Sorted(maps.Keys(u.Credits)) {
		if !isValidVorbisKey(key) {
			continue
		}
		tags[key] = append(tags[key], u.Credits[key]...)
	}
	return tags
}

type flacBlock struct {
	kind byte
	data []byte
}

type flacHeader struct {
	audioOffset int64
	streamInfo  []byte
	other       []flacBlock
	vendor      string
	comments    []vorbisEntry
	pictures    [][]byte
}

func walkFLACBlocks(r io.Reader, visit func(kind byte, length uint32) error) error {
	var magic [4]byte
	if _, err := io.ReadFull(r, magic[:]); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidFLAC, err)
	}
	if string(magic[:]) != flacMagic {
		return fmt.Errorf("%w: missing fLaC signature", ErrInvalidFLAC)
	}
	for index := 0; ; index++ {
		var hdr [4]byte
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			return fmt.Errorf("%w: truncated block header: %w", ErrInvalidFLAC, err)
		}
		isLast := hdr[0]&0x80 != 0
		kind := hdr[0] & 0x7F
		length := uint32(hdr[1])<<16 | uint32(hdr[2])<<8 | uint32(hdr[3])
		if kind == flacBlockInvalid {
			return fmt.Errorf("%w: invalid block type", ErrInvalidFLAC)
		}
		if index == 0 && (kind != flacBlockStreamInfo || length != flacStreamInfoSize) {
			return fmt.Errorf("%w: missing STREAMINFO block", ErrInvalidFLAC)
		}
		if err := visit(kind, length); err != nil {
			return err
		}
		if isLast {
			return nil
		}
	}
}

func readFLACTags(path string) (map[string][]string, error) {
	f, err := os.Open(path) //nolint:gosec // G304: path is already validated by inspect()
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := info.Size()
	tags := map[string][]string{}
	offset := int64(4)

	err = walkFLACBlocks(f, func(kind byte, length uint32) error {
		n := int64(length)
		offset += 4
		if offset+n > size {
			return fmt.Errorf("%w: block exceeds file size", ErrInvalidFLAC)
		}
		if kind == flacBlockVorbis {
			data := make([]byte, length)
			if _, err := io.ReadFull(f, data); err != nil {
				return fmt.Errorf("%w: %w", ErrInvalidFLAC, err)
			}
			_, entries, err := parseVorbisComment(data)
			if err != nil {
				return err
			}
			for _, e := range entries {
				k := strings.ToUpper(e.key)
				tags[k] = append(tags[k], e.val)
			}
		} else if n > 0 {
			if _, err := f.Seek(n, io.SeekCurrent); err != nil {
				return err
			}
		}
		offset += n
		return nil
	})
	if err != nil {
		return nil, err
	}
	return tags, nil
}

func parseFLACHeader(r io.Reader) (*flacHeader, error) {
	h := &flacHeader{audioOffset: int64(len(flacMagic))}
	err := walkFLACBlocks(r, func(kind byte, length uint32) error {
		h.audioOffset += 4 + int64(length)
		if kind == flacBlockPadding {
			if _, err := io.CopyN(io.Discard, r, int64(length)); err != nil {
				return fmt.Errorf("%w: %w", ErrInvalidFLAC, err)
			}
			return nil
		}
		data := make([]byte, length)
		if _, err := io.ReadFull(r, data); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidFLAC, err)
		}
		switch kind {
		case flacBlockStreamInfo:
			if h.streamInfo == nil {
				h.streamInfo = data
			}
		case flacBlockVorbis:
			vendor, entries, err := parseVorbisComment(data)
			if err != nil {
				return err
			}
			if h.vendor == "" {
				h.vendor = vendor
			}
			h.comments = append(h.comments, entries...)
		case flacBlockPicture:
			h.pictures = append(h.pictures, data)
		default:
			h.other = append(h.other, flacBlock{kind: kind, data: data})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return h, nil
}

func buildFLACBlocks(h *flacHeader, tags map[string][]string, clearExisting bool, cover []byte) ([]flacBlock, error) {
	var entries []vorbisEntry
	if !clearExisting {
		for _, e := range h.comments {
			if _, replaced := tags[strings.ToUpper(e.key)]; replaced {
				continue
			}
			entries = append(entries, e)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(tags)) {
		for _, v := range tags[key] {
			entries = append(entries, vorbisEntry{key: key, val: v})
		}
	}

	blocks := make([]flacBlock, 0, 2+len(h.other)+len(h.pictures)+2)
	blocks = append(blocks, flacBlock{kind: flacBlockStreamInfo, data: h.streamInfo})
	blocks = append(blocks, h.other...)

	if len(entries) > 0 {
		vc, err := encodeVorbisComment(h.vendor, entries)
		if err != nil {
			return nil, err
		}
		blocks = append(blocks, flacBlock{kind: flacBlockVorbis, data: vc})
	}

	var pictures [][]byte
	if !clearExisting {
		pictures = slices.Clone(h.pictures)
	}
	if len(cover) > 0 {
		pic, err := encodeFLACPicture(cover)
		if err != nil {
			return nil, err
		}
		if len(pictures) > 0 {
			pictures[0] = pic
		} else {
			pictures = append(pictures, pic)
		}
	}
	for _, pic := range pictures {
		blocks = append(blocks, flacBlock{kind: flacBlockPicture, data: pic})
	}
	return blocks, nil
}

func flacHeaderSize(blocks []flacBlock) int64 {
	total := int64(len(flacMagic))
	for _, blk := range blocks {
		total += 4 + int64(len(blk.data))
	}
	return total
}

func encodeFLACHeader(blocks []flacBlock) []byte {
	buf := make([]byte, 0, flacHeaderSize(blocks))
	buf = append(buf, flacMagic...)
	for i, blk := range blocks {
		first := blk.kind & 0x7F
		if i == len(blocks)-1 {
			first |= 0x80
		}
		u := checkedUint32(len(blk.data))
		buf = append(buf, first, byte((u>>16)&0xFF), byte((u>>8)&0xFF), byte(u&0xFF))
		buf = append(buf, blk.data...)
	}
	return buf
}

func writeFLACAudio(root, stage *os.Root, old, name string, want os.FileInfo, tags map[string][]string, clearExisting bool, cover []byte, beforeInPlace func() error) (bool, os.FileInfo, error) {
	src, err := openCheckedAudio(root, old, os.O_RDWR, want)
	if err != nil {
		return false, nil, err
	}
	defer func() {
		if src != nil {
			_ = src.Close()
		}
	}()

	br := bufio.NewReaderSize(src, 64*1024)
	header, err := parseFLACHeader(br)
	if err != nil {
		return false, nil, err
	}
	blocks, err := buildFLACBlocks(header, tags, clearExisting, cover)
	if err != nil {
		return false, nil, err
	}

	rem := header.audioOffset - flacHeaderSize(blocks)
	if rem == 0 || (rem >= 4 && rem-4 <= vorbisMaxBlockSize) {
		if rem >= 4 {
			blocks = append(blocks, flacBlock{kind: flacBlockPadding, data: make([]byte, rem-4)})
		}
		encoded := encodeFLACHeader(blocks)
		if beforeInPlace != nil {
			if err := beforeInPlace(); err != nil {
				return false, nil, err
			}
		}
		_, writeErr := src.WriteAt(encoded, 0)
		closeErr := src.Close()
		src = nil
		if writeErr != nil {
			return true, nil, writeErr
		}
		return true, nil, closeErr
	}

	// Header does not fit in existing metadata region; fall back to staged full rewrite.
	blocks = append(blocks, flacBlock{kind: flacBlockPadding, data: make([]byte, flacPaddingSize)})
	encoded := encodeFLACHeader(blocks)

	dst, err := stage.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, want.Mode().Perm())
	if err != nil {
		return false, nil, err
	}

	writeErr := func() error {
		if _, err := dst.Write(encoded); err != nil {
			return err
		}
		if _, err := src.Seek(header.audioOffset, io.SeekStart); err != nil {
			return err
		}
		_, err := copyLarge(dst, src)
		return err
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

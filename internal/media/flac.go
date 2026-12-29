package media

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg" // register JPEG decoder for picture dimensions
	_ "image/png"  // register PNG decoder for picture dimensions
	"io"
	"maps"
	"math"
	"os"
	"slices"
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
	flacMaxBlockSize    = (1 << 24) - 1
	flacPaddingSize     = 4096
	flacPictureFront    = 3
	flacDefaultVendor   = "AM Tagger"
)

var ErrInvalidFLAC = errors.New("invalid FLAC file")

type flacBlock struct {
	kind byte
	data []byte
}

type vorbisEntry struct {
	key, val string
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

func parseVorbisComment(data []byte) (string, []vorbisEntry, error) {
	if len(data) < 4 {
		return "", nil, fmt.Errorf("%w: truncated Vorbis comment", ErrInvalidFLAC)
	}
	vendorLen := binary.LittleEndian.Uint32(data[:4])
	rest := data[4:]
	if uint64(vendorLen) > uint64(len(rest)) {
		return "", nil, fmt.Errorf("%w: invalid Vorbis vendor length", ErrInvalidFLAC)
	}
	vendor := string(rest[:vendorLen])
	rest = rest[vendorLen:]

	if len(rest) < 4 {
		return "", nil, fmt.Errorf("%w: missing Vorbis comment count", ErrInvalidFLAC)
	}
	count := binary.LittleEndian.Uint32(rest[:4])
	rest = rest[4:]
	// Each entry needs at least 4 bytes for its length prefix.
	if uint64(count)*4 > uint64(len(rest)) {
		return "", nil, fmt.Errorf("%w: invalid Vorbis comment count", ErrInvalidFLAC)
	}

	entries := make([]vorbisEntry, 0, count)
	for range count {
		if len(rest) < 4 {
			return "", nil, fmt.Errorf("%w: truncated Vorbis entry length", ErrInvalidFLAC)
		}
		n := binary.LittleEndian.Uint32(rest[:4])
		rest = rest[4:]
		if uint64(n) > uint64(len(rest)) {
			return "", nil, fmt.Errorf("%w: truncated Vorbis entry", ErrInvalidFLAC)
		}
		if k, v, ok := strings.Cut(string(rest[:n]), "="); ok && k != "" {
			entries = append(entries, vorbisEntry{key: k, val: v})
		}
		rest = rest[n:]
	}
	return vendor, entries, nil
}

func checkedUint32(n int) uint32 {
	if n < 0 || n > math.MaxUint32 {
		panic("flac: integer out of uint32 range")
	}
	return uint32(n)
}

func encodeVorbisComment(vendor string, entries []vorbisEntry) ([]byte, error) {
	if vendor == "" {
		vendor = flacDefaultVendor
	}
	size := 4 + len(vendor) + 4
	for _, e := range entries {
		size += 4 + len(e.key) + 1 + len(e.val)
	}
	if size > flacMaxBlockSize {
		return nil, fmt.Errorf("FLAC Vorbis comment exceeds 16 MiB limit (%d bytes)", size)
	}
	buf := make([]byte, 0, size)
	buf = binary.LittleEndian.AppendUint32(buf, checkedUint32(len(vendor)))
	buf = append(buf, vendor...)
	buf = binary.LittleEndian.AppendUint32(buf, checkedUint32(len(entries)))
	for _, e := range entries {
		buf = binary.LittleEndian.AppendUint32(buf, checkedUint32(len(e.key)+1+len(e.val)))
		buf = append(buf, e.key...)
		buf = append(buf, '=')
		buf = append(buf, e.val...)
	}
	return buf, nil
}

func detectPictureMIME(data []byte) string {
	switch {
	case len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		return "image/jpeg"
	case len(data) >= 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n":
		return "image/png"
	case len(data) >= 6 && (string(data[:6]) == "GIF87a" || string(data[:6]) == "GIF89a"):
		return "image/gif"
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "image/webp"
	default:
		return "application/octet-stream"
	}
}

func encodeFLACPicture(cover []byte) ([]byte, error) {
	mime := detectPictureMIME(cover)
	size := 32 + len(mime) + len(cover)
	if size > flacMaxBlockSize {
		return nil, fmt.Errorf("FLAC cover exceeds 16 MiB limit (%d bytes)", size)
	}
	var width, height, depth uint32
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(cover)); err == nil && cfg.Width > 0 && cfg.Height > 0 {
		width = checkedUint32(cfg.Width)
		height = checkedUint32(cfg.Height)
		switch cfg.ColorModel {
		case color.RGBAModel, color.NRGBAModel:
			depth = 32
		case color.YCbCrModel:
			depth = 24
		case color.GrayModel:
			depth = 8
		}
	}
	buf := make([]byte, 0, size)
	buf = binary.BigEndian.AppendUint32(buf, flacPictureFront)
	buf = binary.BigEndian.AppendUint32(buf, checkedUint32(len(mime)))
	buf = append(buf, mime...)
	buf = binary.BigEndian.AppendUint32(buf, 0) // empty description
	buf = binary.BigEndian.AppendUint32(buf, width)
	buf = binary.BigEndian.AppendUint32(buf, height)
	buf = binary.BigEndian.AppendUint32(buf, depth)
	buf = binary.BigEndian.AppendUint32(buf, 0) // non-indexed color count
	buf = binary.BigEndian.AppendUint32(buf, checkedUint32(len(cover)))
	buf = append(buf, cover...)
	return buf, nil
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
	if rem == 0 || (rem >= 4 && rem-4 <= flacMaxBlockSize) {
		if rem >= 4 {
			blocks = append(blocks, flacBlock{kind: flacBlockPadding, data: make([]byte, rem-4)})
		}
		encoded := encodeFLACHeader(blocks)
		if beforeInPlace != nil {
			if err := beforeInPlace(); err != nil {
				return false, nil, err
			}
		}
		writeErr := writeFullAt(src, encoded, 0)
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

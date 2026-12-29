package media

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg" // register JPEG decoder for picture dimensions
	_ "image/png"  // register PNG decoder for picture dimensions
	"math"
	"net/http"
	"strings"
)

const (
	vorbisMaxBlockSize  = (1 << 24) - 1
	pictureTypeFront    = 3
	vorbisDefaultVendor = "AM Tagger"
)

type vorbisEntry struct {
	key, val string
}

func isValidVorbisKey(key string) bool {
	if key == "" {
		return false
	}
	for i := range len(key) {
		c := key[i]
		if c < 0x20 || c > 0x7D || c == '=' {
			return false
		}
	}
	return true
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
		panic("media: integer out of uint32 range")
	}
	return uint32(n)
}

func encodeVorbisComment(vendor string, entries []vorbisEntry) ([]byte, error) {
	if vendor == "" {
		vendor = vorbisDefaultVendor
	}
	size := 4 + len(vendor) + 4
	for _, e := range entries {
		size += 4 + len(e.key) + 1 + len(e.val)
	}
	if size > vorbisMaxBlockSize {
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
	if mime := http.DetectContentType(data); strings.HasPrefix(mime, "image/") {
		return mime
	}
	return "application/octet-stream"
}

func encodeFLACPicture(cover []byte) ([]byte, error) {
	mime := detectPictureMIME(cover)
	size := 32 + len(mime) + len(cover)
	if size > vorbisMaxBlockSize {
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
	buf = binary.BigEndian.AppendUint32(buf, pictureTypeFront)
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

package applemusic

import (
	"bytes"
	"context"
	"errors"
	"image/jpeg"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

var ErrCover = errors.New("cover unavailable")

func (c *Client) DownloadCover(ctx context.Context, a Artwork, maxSide int) ([]byte, error) {
	if a.URL == "" {
		return nil, nil
	}
	w, h := scaledArtwork(a.Width, a.Height, maxSide)
	address := strings.NewReplacer("{w}", strconv.Itoa(w), "{h}", strconv.Itoa(h), "{f}", "jpg").Replace(a.URL)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, ErrCover
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrCover
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, ErrCover
	}
	b, err := readLimited(resp.Body, resp.ContentLength, 64<<20)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrCover
	}
	if _, err = jpeg.DecodeConfig(bytes.NewReader(b)); err != nil || !bytes.HasSuffix(b, []byte{0xff, 0xd9}) {
		return nil, ErrCover
	}
	return b, nil
}

func scaledArtwork(w, h, maxSide int) (int, int) {
	if maxSide <= 0 || w <= 0 || h <= 0 || (w <= maxSide && h <= maxSide) {
		return w, h
	}
	if w >= h {
		return maxSide, max(1, h*maxSide/w)
	}
	return max(1, w*maxSide/h), maxSide
}

func readLimited(r io.Reader, contentLength, limit int64) ([]byte, error) {
	lr := io.LimitReader(r, limit)
	if contentLength > 0 && contentLength <= limit {
		buf := bytes.NewBuffer(make([]byte, 0, contentLength))
		if _, err := io.Copy(buf, lr); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	}
	return io.ReadAll(lr)
}

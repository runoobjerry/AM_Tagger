package applemusic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"am-tagger/internal/config"
)

const (
	website           = "https://music.apple.com"
	api               = "https://amp-api.music.apple.com"
	searchAPI         = "https://itunes.apple.com"
	userAgent         = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 Version/18.0 Safari/605.1.15"
	publicFreshWindow = 5 * time.Minute
)

var (
	jwt                   = regexp.MustCompile(`\beyJ[\w-]+\.[\w-]+\.[\w-]+`)
	script                = regexp.MustCompile(`(?i)<script[^>]+src=["']([^"']+\.js(?:\?[^"']*)?)["']`)
	region                = regexp.MustCompile(`^[a-z]{2}$`)
	ErrAuth               = errors.New("public authentication failed")
	ErrRegion             = errors.New("invalid Apple Music region")
	ErrRequest            = errors.New("Apple Music request failed") //nolint:staticcheck // ST1005: Apple Music is a proper noun
	ErrNetwork            = fmt.Errorf("%w: network failure", ErrRequest)
	ErrInvalidResponse    = fmt.Errorf("%w: invalid response", ErrRequest)
	ErrForbidden          = errors.New("access denied")
	ErrRateLimited        = errors.New("too many requests")
	ErrServiceUnavailable = errors.New("service unavailable")
)

type statusError int

func (s statusError) Error() string { return fmt.Sprintf("%s (HTTP %d)", ErrRequest, int(s)) }
func (s statusError) Unwrap() error { return ErrRequest }

func (s statusError) Is(target error) bool {
	return target == s.category()
}

func (s statusError) category() error {
	switch s {
	case http.StatusUnauthorized:
		return ErrAuth
	case http.StatusForbidden:
		return ErrForbidden
	case http.StatusTooManyRequests:
		return ErrRateLimited
	}
	if s >= 500 && s < 600 {
		return ErrServiceUnavailable
	}
	return ErrRequest
}

// Keep request URLs and response contents out of errors.
func requestError(ctx context.Context, err, fallback error) error {
	if cause := ctx.Err(); cause != nil {
		return cause
	}
	if e, ok := errors.AsType[net.Error](err); ok {
		if e.Timeout() {
			return context.DeadlineExceeded
		}
		return ErrNetwork
	}
	return fallback
}

type Client struct {
	http                        *http.Client
	web, api, search, cachePath string
	now                         func() time.Time
	retryBase                   time.Duration
	flight                      singleflight.Group
	mu                          sync.Mutex
	token                       tokenCache
	tokenFreshUntil             time.Time
	userToken                   string
	userRegion                  string
	locales                     map[string]storefrontLocale
	lastMeta                    *metaEntry
	lastLyrics                  *lyricsEntry
	generation                  uint64
}

type storefrontLocale struct {
	tag       string
	isDefault bool
}

type tokenCache struct {
	JWT     string    `json:"jwt"`
	Expires time.Time `json:"expires"`
}

func NewClient(tokenCachePath string) *Client {
	c := &Client{web: website, api: api, search: searchAPI, now: time.Now, retryBase: 200 * time.Millisecond, cachePath: tokenCachePath}
	c.http = &http.Client{
		Timeout: 25 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			first := via[0].URL
			if len(via) > 5 || req.URL.Host != first.Host || req.URL.Scheme != first.Scheme {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
	return c
}

func flightDo[T any](ctx context.Context, g *singleflight.Group, key string, fn func(context.Context) (T, error)) (T, error) {
	if err := ctx.Err(); err != nil {
		var zero T
		return zero, err
	}
	ch := g.DoChan(key, func() (any, error) {
		fctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		return fn(fctx)
	})
	select {
	case <-ctx.Done():
		var zero T
		return zero, ctx.Err()
	case r := <-ch:
		if r.Err != nil {
			var zero T
			return zero, r.Err
		}
		v, _ := r.Val.(T)
		return v, nil
	}
}

func (c *Client) markPublicFresh(token string) {
	c.mu.Lock()
	if c.token.JWT == token {
		c.tokenFreshUntil = c.now().Add(publicFreshWindow)
	}
	c.mu.Unlock()
}

func (c *Client) isPublicFresh(token string) bool {
	c.mu.Lock()
	fresh := c.token.JWT == token && c.now().Before(c.tokenFreshUntil)
	c.mu.Unlock()
	return fresh
}

func (c *Client) do(ctx context.Context, address, bearer, user string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, ErrRequest
	}
	req.Header.Set("Origin", website)
	req.Header.Set("User-Agent", userAgent)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if user != "" {
		req.Header.Set("Media-User-Token", user)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, requestError(ctx, err, ErrNetwork)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, statusError(resp.StatusCode)
	}
	return resp, nil
}

func (c *Client) get(ctx context.Context, address, bearer, user string) ([]byte, error) {
	resp, err := c.do(ctx, address, bearer, user)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, requestError(ctx, err, ErrNetwork)
	}
	return b, nil
}

func (c *Client) decode(ctx context.Context, address, bearer, user string, dst any) error {
	resp, err := c.do(ctx, address, bearer, user)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if err = json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(dst); err != nil {
		return requestError(ctx, err, ErrInvalidResponse)
	}
	return nil
}

func (c *Client) apiDecode(ctx context.Context, address, user string, dst any) error {
	token, err := c.public(ctx)
	if err != nil {
		return err
	}
	err = c.decode(ctx, address, token, user, dst)
	if err == nil {
		c.markPublicFresh(token)
		return nil
	}
	if !errors.Is(err, statusError(http.StatusUnauthorized)) {
		return err
	}
	if user != "" && c.isPublicFresh(token) {
		return err
	}
	refreshed, refreshErr := c.refreshPublic(ctx, token)
	if refreshErr != nil {
		return refreshErr
	}
	if refreshed == token {
		return err
	}
	if err = c.decode(ctx, address, refreshed, user, dst); err == nil {
		c.markPublicFresh(refreshed)
		return nil
	}
	return err
}

func (c *Client) findJWT(ctx context.Context, address string) (string, error) {
	resp, err := c.do(ctx, address, "", "")
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	const chunk = 64 << 10
	const overlap = 4 << 10
	r := io.LimitReader(resp.Body, 32<<20)
	buf := make([]byte, overlap+chunk)
	carry := 0
	for {
		n, readErr := r.Read(buf[carry:])
		eof := errors.Is(readErr, io.EOF)
		if n > 0 {
			window := buf[:carry+n]
			if loc := jwt.FindIndex(window); loc != nil && (eof || loc[1] < len(window)) {
				return string(window[loc[0]:loc[1]]), nil
			}
			keep := min(len(window), overlap)
			copy(buf[:keep], window[len(window)-keep:])
			carry = keep
		}
		if eof {
			return "", nil
		}
		if readErr != nil {
			return "", requestError(ctx, readErr, ErrNetwork)
		}
	}
}

func (c *Client) public(ctx context.Context) (string, error) {
	c.mu.Lock()
	if c.token.JWT != "" && c.now().Before(c.token.Expires) {
		tok := c.token.JWT
		c.mu.Unlock()
		return tok, nil
	}
	c.mu.Unlock()
	return c.loadPublic(ctx, "")
}

func (c *Client) refreshPublic(ctx context.Context, stale string) (string, error) {
	return c.loadPublic(ctx, stale)
}

// Keep script status codes out of API retries and lyrics fallback.
func scriptFailure(err, previous error) error {
	if status, ok := errors.AsType[statusError](err); ok {
		cause := status.category()
		if errors.Is(cause, ErrAuth) || errors.Is(cause, ErrRequest) {
			return previous
		}
		return cause
	}
	if errors.Is(err, ErrNetwork) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return previous
}

func (c *Client) loadPublic(ctx context.Context, stale string) (string, error) {
	return flightDo(ctx, &c.flight, "public", func(fctx context.Context) (string, error) {
		c.mu.Lock()
		tok := c.token
		c.mu.Unlock()
		if stale == "" && tok.JWT == "" && c.cachePath != "" {
			var disk tokenCache
			if config.LoadJSON(c.cachePath, &disk) == nil {
				tok = disk
				c.mu.Lock()
				c.token = disk
				c.mu.Unlock()
			}
		}
		if tok.JWT != "" && tok.JWT != stale && c.now().Before(tok.Expires) {
			return tok.JWT, nil
		}
		html, err := c.get(fctx, c.web+"/us/browse", "", "")
		if err != nil {
			if errors.Is(err, statusError(http.StatusNotFound)) {
				return "", fmt.Errorf("%w: %w", ErrAuth, err)
			}
			return "", err
		}
		base, err := url.Parse(c.web + "/us/browse")
		if err != nil {
			return "", ErrAuth
		}
		failure := ErrAuth
		for _, m := range script.FindAllSubmatch(html, -1) {
			u, err := base.Parse(string(m[1]))
			if err != nil || u.Host != base.Host || u.Scheme != base.Scheme {
				continue
			}
			found, err := c.findJWT(fctx, u.String())
			if err != nil {
				if cause := fctx.Err(); cause != nil {
					return "", cause
				}
				failure = scriptFailure(err, failure)
				continue
			}
			if found != "" {
				now := c.now()
				next := tokenCache{JWT: found, Expires: now.Add(24 * time.Hour)}
				c.mu.Lock()
				c.token = next
				c.tokenFreshUntil = now.Add(publicFreshWindow)
				c.mu.Unlock()
				if c.cachePath != "" {
					_ = config.SaveJSON(c.cachePath, next)
				}
				return next.JWT, nil
			}
		}
		return "", failure
	})
}

func (c *Client) clearStorefront(user string) {
	user = strings.TrimSpace(user)
	c.mu.Lock()
	if c.userToken == user {
		c.userRegion = ""
	}
	c.mu.Unlock()
}

func (c *Client) storefrontInfo(ctx context.Context, user string, refresh bool) (string, error) {
	user = strings.TrimSpace(user)
	if user == "" {
		return "", nil
	}
	if !refresh {
		c.mu.Lock()
		if c.userToken == user && c.userRegion != "" {
			sf := c.userRegion
			c.mu.Unlock()
			return sf, nil
		}
		c.mu.Unlock()
	}
	return flightDo(ctx, &c.flight, "sf:"+user, func(fctx context.Context) (string, error) {
		var res struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if err := c.apiDecode(fctx, c.api+"/v1/me/storefront", user, &res); err != nil {
			if errors.Is(err, statusError(http.StatusUnauthorized)) || errors.Is(err, statusError(http.StatusForbidden)) {
				c.clearStorefront(user)
				return "", nil
			}
			return "", err
		}
		if len(res.Data) == 0 || !region.MatchString(res.Data[0].ID) {
			c.clearStorefront(user)
			return "", nil
		}
		sf := res.Data[0].ID
		c.mu.Lock()
		c.userToken = user
		c.userRegion = sf
		c.mu.Unlock()
		return sf, nil
	})
}

func (c *Client) Validate(ctx context.Context, user string) (string, error) {
	user = strings.TrimSpace(user)
	if user == "" {
		return "", nil
	}
	return c.storefrontInfo(ctx, user, true)
}

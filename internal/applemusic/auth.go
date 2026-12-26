package applemusic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
	"gopkg.in/yaml.v3"

	"am-tagger/internal/config"
)

const (
	website   = "https://music.apple.com"
	api       = "https://amp-api.music.apple.com"
	searchAPI = "https://itunes.apple.com"
	userAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 Version/18.0 Safari/605.1.15"
)

var (
	jwt        = regexp.MustCompile(`\beyJ[\w-]+\.[\w-]+\.[\w-]+`)
	script     = regexp.MustCompile(`(?i)<script[^>]+src=["']([^"']+\.js(?:\?[^"']*)?)["']`)
	region     = regexp.MustCompile(`^[a-z]{2}$`)
	ErrAuth    = errors.New("public authentication failed")
	ErrRegion  = errors.New("invalid Apple Music region")
	ErrRequest = errors.New("Apple Music request failed") //nolint:staticcheck // ST1005: Apple Music is a proper noun
)

type statusError int

func (s statusError) Error() string { return fmt.Sprintf("%s (HTTP %d)", ErrRequest, int(s)) }
func (s statusError) Unwrap() error { return ErrRequest }

type Client struct {
	http                        *http.Client
	web, api, search, cachePath string
	now                 func() time.Time
	retryBase           time.Duration
	flight              singleflight.Group
	mu                  sync.Mutex
	token               tokenCache
	userToken           string
	userRegion          string
	userLang            string
	locales             map[string]storefrontLocale
	lastMeta            *metaEntry
	lastLyrics          *lyricsEntry
	generation          uint64
}

type storefrontLocale struct {
	tag       string
	isDefault bool
}

type tokenCache struct {
	JWT     string
	Expires time.Time
}

func NewClient(cacheDir string) *Client {
	c := &Client{web: website, api: api, search: searchAPI, now: time.Now, retryBase: 200 * time.Millisecond}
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
	if cacheDir != "" {
		c.cachePath = filepath.Join(cacheDir, "public.yaml")
	}
	return c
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
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrRequest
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
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrRequest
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
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrRequest
	}
	return nil
}

func (c *Client) apiDecode(ctx context.Context, address, user string, dst any) error {
	token, err := c.public(ctx)
	if err != nil {
		return err
	}
	err = c.decode(ctx, address, token, user, dst)
	if !errors.Is(err, statusError(http.StatusUnauthorized)) {
		return err
	}
	refreshed, refreshErr := c.refreshPublic(ctx, token)
	if refreshErr != nil {
		return refreshErr
	}
	if refreshed == token {
		return err
	}
	return c.decode(ctx, address, refreshed, user, dst)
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
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			return "", ErrRequest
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

func (c *Client) loadPublic(ctx context.Context, stale string) (string, error) {
	ch := c.flight.DoChan("public", func() (any, error) {
		c.mu.Lock()
		tok := c.token
		c.mu.Unlock()
		if stale == "" && tok.JWT == "" && c.cachePath != "" {
			var disk tokenCache
			if data, err := os.ReadFile(c.cachePath); err == nil && yaml.Unmarshal(data, &disk) == nil {
				tok = disk
				c.mu.Lock()
				c.token = disk
				c.mu.Unlock()
			}
		}
		if tok.JWT != "" && tok.JWT != stale && c.now().Before(tok.Expires) {
			return tok.JWT, nil
		}
		fctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		html, err := c.get(fctx, c.web+"/us/browse", "", "")
		if err != nil {
			return "", err
		}
		base, err := url.Parse(c.web + "/us/browse")
		if err != nil {
			return "", ErrAuth
		}
		for _, m := range script.FindAllSubmatch(html, -1) {
			u, err := base.Parse(string(m[1]))
			if err != nil || u.Host != base.Host || u.Scheme != base.Scheme {
				continue
			}
			found, err := c.findJWT(fctx, u.String())
			if err != nil {
				if fctx.Err() != nil {
					return "", fctx.Err()
				}
				continue
			}
			if found != "" {
				next := tokenCache{found, c.now().Add(24 * time.Hour)}
				c.mu.Lock()
				c.token = next
				c.mu.Unlock()
				if c.cachePath != "" {
					_ = config.Save(c.cachePath, next)
				}
				return next.JWT, nil
			}
		}
		return "", ErrAuth
	})
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case r := <-ch:
		if r.Err != nil {
			return "", r.Err
		}
		tok, ok := r.Val.(string)
		if !ok {
			return "", ErrAuth
		}
		return tok, nil
	}
}

func (c *Client) clearStorefront(user string) {
	user = strings.TrimSpace(user)
	c.mu.Lock()
	if c.userToken == user {
		c.userRegion = ""
		c.userLang = ""
	}
	c.mu.Unlock()
}

type accountStorefront struct {
	region      string
	defaultLang string
}

func (c *Client) storefrontInfo(ctx context.Context, user string, refresh bool) (string, string) {
	user = strings.TrimSpace(user)
	if user == "" {
		return "", ""
	}
	if !refresh {
		c.mu.Lock()
		if c.userToken == user && c.userRegion != "" {
			sf, lang := c.userRegion, c.userLang
			c.mu.Unlock()
			return sf, lang
		}
		c.mu.Unlock()
	}
	ch := c.flight.DoChan("sf:"+user, func() (any, error) {
		fctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var res struct {
			Data []struct {
				ID         string `json:"id"`
				Attributes struct {
					DefaultLanguageTag string `json:"defaultLanguageTag"`
				} `json:"attributes"`
			} `json:"data"`
		}
		if err := c.apiDecode(fctx, c.api+"/v1/me/storefront", user, &res); err != nil || len(res.Data) == 0 || !region.MatchString(res.Data[0].ID) {
			c.clearStorefront(user)
			return accountStorefront{}, nil
		}
		info := accountStorefront{
			region:      res.Data[0].ID,
			defaultLang: strings.TrimSpace(res.Data[0].Attributes.DefaultLanguageTag),
		}
		c.mu.Lock()
		c.userToken = user
		c.userRegion = info.region
		c.userLang = info.defaultLang
		c.mu.Unlock()
		return info, nil
	})
	select {
	case <-ctx.Done():
		return "", ""
	case r := <-ch:
		info, _ := r.Val.(accountStorefront)
		return info.region, info.defaultLang
	}
}

func (c *Client) Validate(ctx context.Context, user string) (string, error) {
	user = strings.TrimSpace(user)
	if user == "" {
		return "", nil
	}
	if _, err := c.public(ctx); err != nil {
		return "", err
	}
	sf, _ := c.storefrontInfo(ctx, user, true)
	return sf, ctx.Err()
}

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

const website = "https://music.apple.com"
const api = "https://amp-api.music.apple.com"

var jwt = regexp.MustCompile(`\beyJ[\w-]+\.[\w-]+\.[\w-]+`)
var script = regexp.MustCompile(`(?i)<script[^>]+src=["']([^"']+\.js(?:\?[^"']*)?)["']`)
var region = regexp.MustCompile(`^[a-z]{2}$`)
var ErrAuth = errors.New("public authentication failed")
var ErrRequest = errors.New("Apple Music request failed")

type statusError int

func (s statusError) Error() string { return fmt.Sprintf("%s (HTTP %d)", ErrRequest, int(s)) }
func (s statusError) Unwrap() error { return ErrRequest }

type Client struct {
	http                *http.Client
	web, api, cachePath string
	now                 func() time.Time
	flight              singleflight.Group
	mu                  sync.Mutex
	token               tokenCache
	userToken           string
	userRegion          string
	locales             map[string]storefrontLocale
	last                *entry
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
	c := &Client{web: website, api: api, now: time.Now}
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

func (c *Client) get(ctx context.Context, address, bearer, user string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, ErrRequest
	}
	req.Header.Set("Origin", website)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 Version/18.0 Safari/605.1.15")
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
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, statusError(resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrRequest
	}
	return b, nil
}

func (c *Client) apiGet(ctx context.Context, address, user string) ([]byte, error) {
	token, err := c.public(ctx)
	if err != nil {
		return nil, err
	}
	b, err := c.get(ctx, address, token, user)
	if !errors.Is(err, statusError(http.StatusUnauthorized)) {
		return b, err
	}
	token, refreshErr := c.refreshPublic(ctx, token)
	if refreshErr != nil {
		return nil, refreshErr
	}
	return c.get(ctx, address, token, user)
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
			js, err := c.get(fctx, u.String(), "", "")
			if err != nil {
				if fctx.Err() != nil {
					return "", fctx.Err()
				}
				continue
			}
			if found := jwt.Find(js); len(found) > 0 {
				next := tokenCache{string(found), c.now().Add(24 * time.Hour)}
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
		return r.Val.(string), nil
	}
}

func (c *Client) clearStorefront(user string) {
	user = strings.TrimSpace(user)
	c.mu.Lock()
	if c.userToken == user {
		c.userRegion = ""
	}
	c.mu.Unlock()
}

func (c *Client) storefront(ctx context.Context, user string, refresh bool) string {
	user = strings.TrimSpace(user)
	if user == "" {
		return ""
	}
	if !refresh {
		c.mu.Lock()
		if c.userToken == user && c.userRegion != "" {
			sf := c.userRegion
			c.mu.Unlock()
			return sf
		}
		c.mu.Unlock()
	}
	b, err := c.apiGet(ctx, c.api+"/v1/me/storefront", user)
	var res struct{ Data []struct{ ID string } }
	if err != nil || json.Unmarshal(b, &res) != nil || len(res.Data) == 0 || !region.MatchString(res.Data[0].ID) {
		c.clearStorefront(user)
		return ""
	}
	sf := res.Data[0].ID
	c.mu.Lock()
	c.userToken = user
	c.userRegion = sf
	c.mu.Unlock()
	return sf
}

func (c *Client) Validate(ctx context.Context, user string) (string, error) {
	if user == "" {
		return "", nil
	}
	if _, err := c.public(ctx); err != nil {
		return "", err
	}
	sf := c.storefront(ctx, user, true)
	return sf, ctx.Err()
}

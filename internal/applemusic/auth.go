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

type Client struct {
	http                *http.Client
	web, api, cachePath string
	now                 func() time.Time
	flight              singleflight.Group
	token               tokenCache
	mu                  sync.Mutex
	last                *entry
	generation          uint64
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
		return nil, fmt.Errorf("%w (HTTP %d)", ErrRequest, resp.StatusCode)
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

func (c *Client) public(ctx context.Context) (string, error) {
	ch := c.flight.DoChan("public", func() (any, error) {
		if c.token.JWT == "" && c.cachePath != "" {
			var disk tokenCache
			if data, err := os.ReadFile(c.cachePath); err == nil && yaml.Unmarshal(data, &disk) == nil {
				c.token = disk
			}
		}
		if c.token.JWT != "" && c.now().Before(c.token.Expires) {
			if _, err := c.get(ctx, c.api+"/v1/storefronts/us", c.token.JWT, ""); err == nil {
				return c.token.JWT, nil
			}
		}
		html, err := c.get(ctx, c.web+"/us/browse", "", "")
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
			js, err := c.get(ctx, u.String(), "", "")
			if err != nil {
				if ctx.Err() != nil {
					return "", ctx.Err()
				}
				continue
			}
			if token := jwt.FindString(string(js)); token != "" {
				c.token = tokenCache{token, c.now().Add(24 * time.Hour)}
				if c.cachePath != "" {
					if err := config.Save(c.cachePath, c.token); err != nil {
						return "", err
					}
				}
				return token, nil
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

func (c *Client) storefront(ctx context.Context, bearer, user string) string {
	if strings.TrimSpace(user) == "" {
		return ""
	}
	b, err := c.get(ctx, c.api+"/v1/me/storefront", bearer, user)
	var res struct{ Data []struct{ ID string } }
	if err != nil || json.Unmarshal(b, &res) != nil || len(res.Data) == 0 || !region.MatchString(res.Data[0].ID) {
		return ""
	}
	return res.Data[0].ID
}

func (c *Client) Validate(ctx context.Context, user string) (string, error) {
	if user == "" {
		return "", nil
	}
	bearer, err := c.public(ctx)
	if err != nil {
		return "", err
	}
	sf := c.storefront(ctx, bearer, user)
	return sf, ctx.Err()
}

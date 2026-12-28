package art

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"
)

const maxImageBytes = 10 << 20

type HTTPClient struct {
	Client    *http.Client
	UserAgent string

	mu sync.Mutex
	// Hosts that asked to be left alone, and until when.
	rests map[string]time.Time
	// Hosts we last warned about, and until when to stay quiet.
	warned map[string]time.Time
}

const warnEvery = 10 * time.Minute

// errUnauthorized is a 401: the credential itself was rejected (e.g. an
// expired token), unlike a 403 where it is valid but not allowed.
var errUnauthorized = fmt.Errorf("unauthorized: %w", ErrUnavailable)

func NewHTTPClient() *HTTPClient {
	return &HTTPClient{
		Client:    &http.Client{Timeout: 3 * time.Second},
		UserAgent: "liebe/0.1",
	}
}

// do sends req and returns the response only on 200. 404 maps to ErrNotFound,
// 401/403 to ErrUnavailable; other statuses become errors. After a 429 the host
// gets no requests for as long as it asked, and they fail with ErrResting:
// asking on would only make it wait longer.
func (c *HTTPClient) do(req *http.Request) (*http.Response, error) {
	if c.resting(req.URL.Host) {
		return nil, fmt.Errorf("%s: %w", req.URL.Host, ErrResting)
	}
	req.Header.Set("User-Agent", c.UserAgent)
	resp, err := c.Client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusOK {
		return resp, nil
	}
	reason, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound:
		return nil, ErrNotFound
	case http.StatusUnauthorized, http.StatusForbidden:
		c.warn(req.URL.Host, fmt.Sprintf("%s rejected us with status %d: %s", req.URL.Host, resp.StatusCode, reason))
		if resp.StatusCode == http.StatusUnauthorized {
			return nil, errUnauthorized
		}
		return nil, ErrUnavailable
	case http.StatusTooManyRequests:
		c.rest(req.URL.Host, retryAfter(resp.Header.Get("Retry-After")))
		return nil, fmt.Errorf("%s: %w", req.URL.Host, ErrResting)
	default:
		return nil, fmt.Errorf("%s %s: status %d", req.Method, req.URL.Host, resp.StatusCode)
	}
}

// warn logs msg at most once per warnEvery for host, so a broken credential
// is visible without flooding the log on every request.
func (c *HTTPClient) warn(host, msg string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Now().Before(c.warned[host]) {
		return
	}
	if c.warned == nil {
		c.warned = map[string]time.Time{}
	}
	c.warned[host] = time.Now().Add(warnEvery)
	log.Print(msg)
}

func (c *HTTPClient) resting(host string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return time.Now().Before(c.rests[host])
}

// restUntil is when host may be asked again; zero or past when it may be now.
func (c *HTTPClient) restUntil(host string) time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rests[host]
}

func (c *HTTPClient) rest(host string, d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if !now.Before(c.rests[host]) {
		log.Printf("%s limits requests, leaving it alone for %s", host, d)
	}
	if c.rests == nil {
		c.rests = map[string]time.Time{}
	}
	if until := now.Add(d); until.After(c.rests[host]) {
		c.rests[host] = until
	}
}

// retryAfter reads the header's seconds or date, or gives half a minute.
func retryAfter(v string) time.Duration {
	if s, err := strconv.Atoi(v); err == nil && s > 0 {
		return time.Duration(s) * time.Second
	}
	if at, err := http.ParseTime(v); err == nil && time.Until(at) > 0 {
		return time.Until(at)
	}
	return 30 * time.Second
}

// getJSON GETs url and decodes the body into out. bearer is optional.
func (c *HTTPClient) getJSON(ctx context.Context, url, bearer string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := c.do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(resp.Body).Decode(out)
}

// fetchImage downloads an image and tags it with the source name.
func (c *HTTPClient) fetchImage(ctx context.Context, source, url string) (*Art, error) {
	if url == "" {
		return nil, ErrNotFound
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes))
	if err != nil {
		return nil, err
	}
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = http.DetectContentType(body)
	}
	return &Art{Body: body, ContentType: ct, Source: source}, nil
}

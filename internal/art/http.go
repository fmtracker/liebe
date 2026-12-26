package art

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const maxImageBytes = 10 << 20

type HTTPClient struct {
	Client    *http.Client
	UserAgent string
}

func NewHTTPClient() *HTTPClient {
	return &HTTPClient{
		Client:    &http.Client{Timeout: 3 * time.Second},
		UserAgent: "liebe/0.1",
	}
}

// do sends req and returns the response only on 200. 404 maps to ErrNotFound,
// 401/403 to ErrUnavailable; other statuses become errors.
func (c *HTTPClient) do(req *http.Request) (*http.Response, error) {
	req.Header.Set("User-Agent", c.UserAgent)
	resp, err := c.Client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusOK {
		return resp, nil
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound:
		return nil, ErrNotFound
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, ErrUnavailable
	default:
		return nil, fmt.Errorf("%s %s: status %d", req.Method, req.URL.Host, resp.StatusCode)
	}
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

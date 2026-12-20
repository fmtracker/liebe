package art

import (
	"context"
	"errors"
	"net/http"
	"time"
)

type Kind string

const (
	KindAlbum  Kind = "album"
	KindArtist Kind = "artist"
)

type Size string

const (
	SizeSmall  Size = "small"
	SizeMedium Size = "medium"
	SizeLarge  Size = "large"
)

func ParseSize(s string) (Size, bool) {
	switch Size(s) {
	case "", SizeLarge:
		return SizeLarge, true
	case SizeSmall, SizeMedium:
		return Size(s), true
	default:
		return "", false
	}
}

type Query struct {
	Kind   Kind
	Artist string
	Album  string
	Size   Size
}

type Art struct {
	Body        []byte
	ContentType string
	Source      string
}

var ErrNotFound = errors.New("art not found")
var ErrUnavailable = errors.New("source unavailable")

type Source interface {
	Name() string
	Fetch(ctx context.Context, q Query) (*Art, error)
}

type Pipeline struct {
	Sources []Source
}

func (p Pipeline) Fetch(ctx context.Context, q Query) (*Art, error) {
	var lastErr error
	for _, s := range p.Sources {
		a, err := s.Fetch(ctx, q)
		if err == nil {
			return a, nil
		}
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrUnavailable) {
			lastErr = err
			continue
		}
		lastErr = err
	}
	if errors.Is(lastErr, ErrNotFound) || lastErr == nil {
		return nil, ErrNotFound
	}
	if errors.Is(lastErr, ErrUnavailable) {
		return nil, ErrUnavailable
	}
	return nil, lastErr
}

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

func (c *HTTPClient) Get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	return c.Client.Do(req)
}

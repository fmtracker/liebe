package art

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
)

type AppleMusic struct {
	HTTP    *HTTPClient
	BaseURL string
	Token   string
}

func NewAppleMusic(httpc *HTTPClient) *AppleMusic {
	return &AppleMusic{
		HTTP:    httpc,
		BaseURL: "https://api.music.apple.com",
		Token:   strings.TrimSpace(os.Getenv("APPLE_MUSIC_TOKEN")),
	}
}

func (s *AppleMusic) Name() string { return "applemusic" }

func (s *AppleMusic) Fetch(ctx context.Context, q Query) (*Art, error) {
	if s.Token == "" {
		return nil, ErrUnavailable
	}
	switch q.Kind {
	case KindAlbum:
		return s.fetchAlbum(ctx, q)
	case KindArtist:
		return s.fetchArtist(ctx, q)
	default:
		return nil, ErrNotFound
	}
}

type amSearchResponse struct {
	Results struct {
		Albums struct {
			Data []amAlbum `json:"data"`
		} `json:"albums"`
		Artists struct {
			Data []amArtist `json:"data"`
		} `json:"artists"`
	} `json:"results"`
}

type amAlbum struct {
	Attributes struct {
		Name       string    `json:"name"`
		ArtistName string    `json:"artistName"`
		Artwork    amArtwork `json:"artwork"`
	} `json:"attributes"`
}

type amArtist struct {
	Attributes struct {
		Name    string    `json:"name"`
		Artwork amArtwork `json:"artwork"`
	} `json:"attributes"`
}

type amArtwork struct {
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

func (s *AppleMusic) fetchAlbum(ctx context.Context, q Query) (*Art, error) {
	term := strings.TrimSpace(q.Artist + " " + q.Album)
	u := fmt.Sprintf("%s/v1/catalog/us/search?types=albums&limit=5&term=%s", s.BaseURL, url.QueryEscape(term))
	var out amSearchResponse
	if err := s.getJSON(ctx, u, &out); err != nil {
		return nil, err
	}
	data := out.Results.Albums.Data
	if len(data) == 0 {
		return nil, ErrNotFound
	}
	artist := strings.ToLower(strings.TrimSpace(q.Artist))
	album := strings.ToLower(strings.TrimSpace(q.Album))
	for _, a := range data {
		if strings.ToLower(a.Attributes.ArtistName) == artist && strings.ToLower(a.Attributes.Name) == album {
			return s.fetchArtwork(ctx, a.Attributes.Artwork, q.Size)
		}
	}
	for _, a := range data {
		if strings.EqualFold(a.Attributes.ArtistName, q.Artist) {
			return s.fetchArtwork(ctx, a.Attributes.Artwork, q.Size)
		}
	}
	return s.fetchArtwork(ctx, data[0].Attributes.Artwork, q.Size)
}

func (s *AppleMusic) fetchArtist(ctx context.Context, q Query) (*Art, error) {
	u := fmt.Sprintf("%s/v1/catalog/us/search?types=artists&limit=5&term=%s", s.BaseURL, url.QueryEscape(strings.TrimSpace(q.Artist)))
	var out amSearchResponse
	if err := s.getJSON(ctx, u, &out); err != nil {
		return nil, err
	}
	data := out.Results.Artists.Data
	if len(data) == 0 {
		return nil, ErrNotFound
	}
	name := strings.ToLower(strings.TrimSpace(q.Artist))
	for _, a := range data {
		if strings.ToLower(a.Attributes.Name) == name {
			return s.fetchArtwork(ctx, a.Attributes.Artwork, q.Size)
		}
	}
	return s.fetchArtwork(ctx, data[0].Attributes.Artwork, q.Size)
}

func (s *AppleMusic) getJSON(ctx context.Context, u string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", s.HTTP.UserAgent)
	req.Header.Set("Authorization", "Bearer "+s.Token)
	resp, err := s.HTTP.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		io.Copy(io.Discard, resp.Body)
		return ErrNotFound
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		io.Copy(io.Discard, resp.Body)
		return ErrUnavailable
	}
	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, resp.Body)
		return fmt.Errorf("applemusic: status %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (s *AppleMusic) fetchArtwork(ctx context.Context, aw amArtwork, size Size) (*Art, error) {
	if strings.TrimSpace(aw.URL) == "" {
		return nil, ErrNotFound
	}
	dim := 1200
	switch size {
	case SizeSmall:
		dim = 200
	case SizeMedium:
		dim = 600
	}
	u := strings.ReplaceAll(aw.URL, "{w}", fmt.Sprintf("%d", dim))
	u = strings.ReplaceAll(u, "{h}", fmt.Sprintf("%d", dim))
	resp, err := s.HTTP.Get(ctx, u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		io.Copy(io.Discard, resp.Body)
		return nil, ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, resp.Body)
		return nil, fmt.Errorf("applemusic artwork: status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return nil, err
	}
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = http.DetectContentType(body)
	}
	return &Art{Body: body, ContentType: ct, Source: s.Name()}, nil
}

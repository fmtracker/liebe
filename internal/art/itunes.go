package art

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type ITunes struct {
	HTTP    *HTTPClient
	BaseURL string
}

func NewITunes(httpc *HTTPClient) *ITunes {
	return &ITunes{HTTP: httpc, BaseURL: "https://itunes.apple.com"}
}

func (s *ITunes) Name() string { return "itunes" }

func (s *ITunes) Fetch(ctx context.Context, q Query) (*Art, error) {
	switch q.Kind {
	case KindAlbum:
		return s.fetchAlbum(ctx, q)
	case KindArtist:
		return s.fetchArtist(ctx, q)
	default:
		return nil, ErrNotFound
	}
}

type itunesResponse struct {
	ResultCount int           `json:"resultCount"`
	Results     []itunesEntry `json:"results"`
}

type itunesEntry struct {
	ArtworkURL100 string `json:"artworkUrl100"`
	ArtworkURL60  string `json:"artworkUrl60"`
	ArtistName    string `json:"artistName"`
	Collection    string `json:"collectionName"`
}

func (s *ITunes) fetchAlbum(ctx context.Context, q Query) (*Art, error) {
	term := strings.TrimSpace(q.Artist + " " + q.Album)
	u := fmt.Sprintf("%s/search?media=music&entity=album&limit=5&term=%s", s.BaseURL, url.QueryEscape(term))
	entries, err := s.search(ctx, u)
	if err != nil {
		return nil, err
	}
	artist := strings.ToLower(strings.TrimSpace(q.Artist))
	album := strings.ToLower(strings.TrimSpace(q.Album))
	for _, e := range entries {
		if strings.ToLower(e.ArtistName) == artist && strings.ToLower(e.Collection) == album {
			return s.fetchArtwork(ctx, e.artwork(), q.Size)
		}
	}
	for _, e := range entries {
		if strings.EqualFold(e.ArtistName, q.Artist) {
			return s.fetchArtwork(ctx, e.artwork(), q.Size)
		}
	}
	if len(entries) > 0 {
		return s.fetchArtwork(ctx, entries[0].artwork(), q.Size)
	}
	return nil, ErrNotFound
}

func (s *ITunes) fetchArtist(ctx context.Context, q Query) (*Art, error) {
	return nil, ErrNotFound
}

func (e itunesEntry) artwork() string {
	if e.ArtworkURL100 != "" {
		return e.ArtworkURL100
	}
	return e.ArtworkURL60
}

func (s *ITunes) search(ctx context.Context, u string) ([]itunesEntry, error) {
	resp, err := s.HTTP.Get(ctx, u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, resp.Body)
		return nil, fmt.Errorf("itunes: status %d", resp.StatusCode)
	}
	var out itunesResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out.Results, nil
}

func (s *ITunes) fetchArtwork(ctx context.Context, artworkURL string, size Size) (*Art, error) {
	if artworkURL == "" {
		return nil, ErrNotFound
	}
	artworkURL = artworkURLForSize(artworkURL, size)
	resp, err := s.HTTP.Get(ctx, artworkURL)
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
		return nil, fmt.Errorf("itunes artwork: status %d", resp.StatusCode)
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

func artworkURLForSize(raw string, size Size) string {
	target := 1200
	switch size {
	case SizeSmall:
		target = 200
	case SizeMedium:
		target = 600
	case SizeLarge:
		target = 1200
	}
	repl := "/" + strconv.Itoa(target) + "x" + strconv.Itoa(target) + "bb."
	for _, dim := range []string{"100x100", "60x60", "600x600", "1200x1200"} {
		if strings.Contains(raw, "/"+dim+"bb.") {
			return strings.Replace(raw, "/"+dim+"bb.", repl, 1)
		}
	}
	return raw
}

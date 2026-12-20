package art

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

type Deezer struct {
	HTTP    *HTTPClient
	BaseURL string
}

func NewDeezer(httpc *HTTPClient) *Deezer {
	return &Deezer{HTTP: httpc, BaseURL: "https://api.deezer.com"}
}

func (s *Deezer) Name() string { return "deezer" }

func (s *Deezer) Fetch(ctx context.Context, q Query) (*Art, error) {
	switch q.Kind {
	case KindAlbum:
		return s.fetchAlbum(ctx, q)
	case KindArtist:
		return s.fetchArtist(ctx, q)
	default:
		return nil, ErrNotFound
	}
}

type deezerAlbumSearch struct {
	Data []deezerAlbum `json:"data"`
}

type deezerAlbum struct {
	Title       string       `json:"title"`
	Cover       string       `json:"cover"`
	CoverSmall  string       `json:"cover_small"`
	CoverMedium string       `json:"cover_medium"`
	CoverBig    string       `json:"cover_big"`
	CoverXL     string       `json:"cover_xl"`
	Artist      deezerArtist `json:"artist"`
}

type deezerArtistSearch struct {
	Data []deezerArtist `json:"data"`
}

type deezerArtist struct {
	Name          string `json:"name"`
	Picture       string `json:"picture"`
	PictureSmall  string `json:"picture_small"`
	PictureMedium string `json:"picture_medium"`
	PictureBig    string `json:"picture_big"`
	PictureXL     string `json:"picture_xl"`
}

func (s *Deezer) fetchAlbum(ctx context.Context, q Query) (*Art, error) {
	term := strings.TrimSpace(q.Artist + " " + q.Album)
	u := fmt.Sprintf("%s/search/album?limit=5&q=%s", s.BaseURL, url.QueryEscape(term))
	resp, err := s.HTTP.Get(ctx, u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, resp.Body)
		return nil, fmt.Errorf("deezer: status %d", resp.StatusCode)
	}
	var out deezerAlbumSearch
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	if len(out.Data) == 0 {
		return nil, ErrNotFound
	}
	artist := strings.ToLower(strings.TrimSpace(q.Artist))
	album := strings.ToLower(strings.TrimSpace(q.Album))
	for _, a := range out.Data {
		if strings.ToLower(a.Artist.Name) == artist && strings.ToLower(a.Title) == album {
			return s.fetchImage(ctx, pickAlbumImage(a, q.Size))
		}
	}
	for _, a := range out.Data {
		if strings.EqualFold(a.Artist.Name, q.Artist) {
			return s.fetchImage(ctx, pickAlbumImage(a, q.Size))
		}
	}
	return s.fetchImage(ctx, pickAlbumImage(out.Data[0], q.Size))
}

func (s *Deezer) fetchArtist(ctx context.Context, q Query) (*Art, error) {
	u := fmt.Sprintf("%s/search/artist?limit=5&q=%s", s.BaseURL, url.QueryEscape(strings.TrimSpace(q.Artist)))
	resp, err := s.HTTP.Get(ctx, u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, resp.Body)
		return nil, fmt.Errorf("deezer: status %d", resp.StatusCode)
	}
	var out deezerArtistSearch
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	if len(out.Data) == 0 {
		return nil, ErrNotFound
	}
	name := strings.ToLower(strings.TrimSpace(q.Artist))
	for _, a := range out.Data {
		if strings.ToLower(a.Name) == name {
			return s.fetchImage(ctx, pickArtistImage(a, q.Size))
		}
	}
	return s.fetchImage(ctx, pickArtistImage(out.Data[0], q.Size))
}

func (s *Deezer) fetchImage(ctx context.Context, imageURL string) (*Art, error) {
	if imageURL == "" {
		return nil, ErrNotFound
	}
	resp, err := s.HTTP.Get(ctx, imageURL)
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
		return nil, fmt.Errorf("deezer image: status %d", resp.StatusCode)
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

func pickAlbumImage(a deezerAlbum, size Size) string {
	switch size {
	case SizeSmall:
		return firstNonEmpty(a.CoverSmall, a.Cover, a.CoverMedium, a.CoverBig, a.CoverXL)
	case SizeMedium:
		return firstNonEmpty(a.CoverMedium, a.CoverBig, a.Cover, a.CoverXL, a.CoverSmall)
	default:
		return firstNonEmpty(a.CoverXL, a.CoverBig, a.CoverMedium, a.Cover, a.CoverSmall)
	}
}

func pickArtistImage(a deezerArtist, size Size) string {
	switch size {
	case SizeSmall:
		return firstNonEmpty(a.PictureSmall, a.Picture, a.PictureMedium, a.PictureBig, a.PictureXL)
	case SizeMedium:
		return firstNonEmpty(a.PictureMedium, a.PictureBig, a.Picture, a.PictureXL, a.PictureSmall)
	default:
		return firstNonEmpty(a.PictureXL, a.PictureBig, a.PictureMedium, a.Picture, a.PictureSmall)
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

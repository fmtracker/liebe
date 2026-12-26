package art

import (
	"context"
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

type deezerAlbum struct {
	Title       string       `json:"title"`
	Cover       string       `json:"cover"`
	CoverSmall  string       `json:"cover_small"`
	CoverMedium string       `json:"cover_medium"`
	CoverBig    string       `json:"cover_big"`
	CoverXL     string       `json:"cover_xl"`
	Artist      deezerArtist `json:"artist"`
}

type deezerArtist struct {
	Name          string `json:"name"`
	Picture       string `json:"picture"`
	PictureSmall  string `json:"picture_small"`
	PictureMedium string `json:"picture_medium"`
	PictureBig    string `json:"picture_big"`
	PictureXL     string `json:"picture_xl"`
}

func (s *Deezer) Fetch(ctx context.Context, q Query) (*Art, error) {
	switch q.Kind {
	case KindAlbum:
		var out struct {
			Data []deezerAlbum `json:"data"`
		}
		if err := s.search(ctx, "album", q.Artist+" "+q.Album, &out); err != nil {
			return nil, err
		}
		if len(out.Data) == 0 {
			return nil, ErrNotFound
		}
		a := pick(out.Data,
			func(a deezerAlbum) bool { return same(a.Artist.Name, q.Artist) && same(a.Title, q.Album) },
			func(a deezerAlbum) bool { return same(a.Artist.Name, q.Artist) },
		)
		return s.HTTP.fetchImage(ctx, s.Name(), deezerImageURL(q.Size, a.Cover, a.CoverSmall, a.CoverMedium, a.CoverBig, a.CoverXL))
	case KindArtist:
		var out struct {
			Data []deezerArtist `json:"data"`
		}
		if err := s.search(ctx, "artist", q.Artist, &out); err != nil {
			return nil, err
		}
		if len(out.Data) == 0 {
			return nil, ErrNotFound
		}
		a := pick(out.Data, func(a deezerArtist) bool { return same(a.Name, q.Artist) })
		return s.HTTP.fetchImage(ctx, s.Name(), deezerImageURL(q.Size, a.Picture, a.PictureSmall, a.PictureMedium, a.PictureBig, a.PictureXL))
	default:
		return nil, ErrNotFound
	}
}

func (s *Deezer) search(ctx context.Context, typ, term string, out any) error {
	u := s.BaseURL + "/search/" + typ + "?limit=5&q=" + url.QueryEscape(strings.TrimSpace(term))
	return s.HTTP.getJSON(ctx, u, "", out)
}

// deezerImageURL prefers the requested size and falls back to the nearest one.
func deezerImageURL(size Size, base, small, medium, big, xl string) string {
	switch size {
	case SizeSmall:
		return firstNonEmpty(small, base, medium, big, xl)
	case SizeMedium:
		return firstNonEmpty(medium, big, base, xl, small)
	default:
		return firstNonEmpty(xl, big, medium, base, small)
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

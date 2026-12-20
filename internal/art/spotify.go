package art

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

type Spotify struct {
	HTTP         *HTTPClient
	APIBaseURL   string
	TokenURL     string
	ClientID     string
	ClientSecret string

	mu      sync.Mutex
	token   string
	expires time.Time
}

func NewSpotify(httpc *HTTPClient) *Spotify {
	return &Spotify{
		HTTP:         httpc,
		APIBaseURL:   "https://api.spotify.com",
		TokenURL:     "https://accounts.spotify.com/api/token",
		ClientID:     strings.TrimSpace(os.Getenv("SPOTIFY_CLIENT_ID")),
		ClientSecret: strings.TrimSpace(os.Getenv("SPOTIFY_CLIENT_SECRET")),
	}
}

func (s *Spotify) Name() string { return "spotify" }

func (s *Spotify) Fetch(ctx context.Context, q Query) (*Art, error) {
	if s.ClientID == "" || s.ClientSecret == "" {
		return nil, ErrUnavailable
	}
	token, err := s.accessToken(ctx)
	if err != nil {
		return nil, err
	}
	switch q.Kind {
	case KindAlbum:
		return s.fetchAlbum(ctx, q, token)
	case KindArtist:
		return s.fetchArtist(ctx, q, token)
	default:
		return nil, ErrNotFound
	}
}

type spotifyTokenResponse struct {
	AccessToken string `json:"access_token"`
	ExpiresIn   int    `json:"expires_in"`
}

func (s *Spotify) accessToken(ctx context.Context) (string, error) {
	s.mu.Lock()
	if s.token != "" && time.Now().Before(s.expires) {
		t := s.token
		s.mu.Unlock()
		return t, nil
	}
	s.mu.Unlock()

	form := url.Values{}
	form.Set("grant_type", "client_credentials")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", s.HTTP.UserAgent)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	cred := base64.StdEncoding.EncodeToString([]byte(s.ClientID + ":" + s.ClientSecret))
	req.Header.Set("Authorization", "Basic "+cred)
	resp, err := s.HTTP.Client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		io.Copy(io.Discard, resp.Body)
		return "", ErrUnavailable
	}
	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, resp.Body)
		return "", fmt.Errorf("spotify token: status %d", resp.StatusCode)
	}
	var out spotifyTokenResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	if out.AccessToken == "" {
		return "", ErrUnavailable
	}
	s.mu.Lock()
	s.token = out.AccessToken
	ttl := out.ExpiresIn - 30
	if ttl < 30 {
		ttl = 30
	}
	s.expires = time.Now().Add(time.Duration(ttl) * time.Second)
	s.mu.Unlock()
	return out.AccessToken, nil
}

type spotifyAlbumSearch struct {
	Albums struct {
		Items []spotifyAlbum `json:"items"`
	} `json:"albums"`
}

type spotifyAlbum struct {
	Name    string         `json:"name"`
	Images  []spotifyImage `json:"images"`
	Artists []struct {
		Name string `json:"name"`
	} `json:"artists"`
}

type spotifyArtistSearch struct {
	Artists struct {
		Items []spotifyArtist `json:"items"`
	} `json:"artists"`
}

type spotifyArtist struct {
	Name   string         `json:"name"`
	Images []spotifyImage `json:"images"`
}

type spotifyImage struct {
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

func (s *Spotify) fetchAlbum(ctx context.Context, q Query, token string) (*Art, error) {
	term := fmt.Sprintf("album:%s artist:%s", q.Album, q.Artist)
	u := fmt.Sprintf("%s/v1/search?type=album&limit=5&q=%s", s.APIBaseURL, url.QueryEscape(term))
	var out spotifyAlbumSearch
	if err := s.getJSON(ctx, u, token, &out); err != nil {
		return nil, err
	}
	items := out.Albums.Items
	if len(items) == 0 {
		return nil, ErrNotFound
	}
	artist := strings.ToLower(strings.TrimSpace(q.Artist))
	album := strings.ToLower(strings.TrimSpace(q.Album))
	for _, a := range items {
		if strings.ToLower(a.Name) == album && hasArtist(a.Artists, artist) {
			return s.fetchImage(ctx, pickSpotifyImage(a.Images, q.Size))
		}
	}
	for _, a := range items {
		if hasArtist(a.Artists, artist) {
			return s.fetchImage(ctx, pickSpotifyImage(a.Images, q.Size))
		}
	}
	return s.fetchImage(ctx, pickSpotifyImage(items[0].Images, q.Size))
}

func hasArtist(artists []struct {
	Name string `json:"name"`
}, want string) bool {
	for _, a := range artists {
		if strings.ToLower(a.Name) == want {
			return true
		}
	}
	return false
}

func (s *Spotify) fetchArtist(ctx context.Context, q Query, token string) (*Art, error) {
	u := fmt.Sprintf("%s/v1/search?type=artist&limit=5&q=%s", s.APIBaseURL, url.QueryEscape(strings.TrimSpace(q.Artist)))
	var out spotifyArtistSearch
	if err := s.getJSON(ctx, u, token, &out); err != nil {
		return nil, err
	}
	items := out.Artists.Items
	if len(items) == 0 {
		return nil, ErrNotFound
	}
	name := strings.ToLower(strings.TrimSpace(q.Artist))
	for _, a := range items {
		if strings.ToLower(a.Name) == name {
			return s.fetchImage(ctx, pickSpotifyImage(a.Images, q.Size))
		}
	}
	return s.fetchImage(ctx, pickSpotifyImage(items[0].Images, q.Size))
}

func (s *Spotify) getJSON(ctx context.Context, u, token string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", s.HTTP.UserAgent)
	req.Header.Set("Authorization", "Bearer "+token)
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
		return fmt.Errorf("spotify: status %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (s *Spotify) fetchImage(ctx context.Context, imageURL string) (*Art, error) {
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
		return nil, fmt.Errorf("spotify image: status %d", resp.StatusCode)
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

func pickSpotifyImage(images []spotifyImage, size Size) string {
	if len(images) == 0 {
		return ""
	}
	switch size {
	case SizeSmall:
		return images[len(images)-1].URL
	case SizeMedium:
		return images[len(images)/2].URL
	default:
		return images[0].URL
	}
}

package art

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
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
	// After a failed token fetch, retryAt holds off the next one and
	// tokenErr is returned meanwhile, so bad credentials can't flood
	// the token endpoint.
	retryAt  time.Time
	tokenErr error

	// Budget for searches. Going over Spotify's unpublished limit can bring a ban
	// of about a day. One search a second did within half an hour, and one every 10 seconds
	// after about 600 in four hours.
	budget *budget
	day    window
	count  searchCount
	// One search has the images of every size.
	found images

	stateFile string
	saving    sync.Mutex
}

const (
	spotifyTokenRetry = 30 * time.Second
	spotifyPerSec     = 0.1
	spotifyBurst      = 10
	// A guess, to adjust by what the log says.
	spotifyPerDay = 200
)

func NewSpotify(httpc *HTTPClient, clientID, clientSecret string) *Spotify {
	return &Spotify{
		HTTP:         httpc,
		APIBaseURL:   "https://api.spotify.com",
		TokenURL:     "https://accounts.spotify.com/api/token",
		ClientID:     strings.TrimSpace(clientID),
		ClientSecret: strings.TrimSpace(clientSecret),
		budget:       newBudget(spotifyPerSec, spotifyBurst),
		day:          window{max: spotifyPerDay, period: 24 * time.Hour},
	}
}

func (s *Spotify) apiHost() string {
	base, err := url.Parse(s.APIBaseURL)
	if err != nil {
		return ""
	}
	return base.Host
}

func (s *Spotify) Name() string { return "spotify" }

type spotifyImage struct {
	URL string `json:"url"`
}

type spotifyItem struct {
	Name    string         `json:"name"`
	Images  []spotifyImage `json:"images"`
	Artists []struct {
		Name string `json:"name"`
	} `json:"artists"`
}

type spotifySearch struct {
	Albums struct {
		Items []spotifyItem `json:"items"`
	} `json:"albums"`
	Artists struct {
		Items []spotifyItem `json:"items"`
	} `json:"artists"`
}

func (s *Spotify) Fetch(ctx context.Context, q Query) (*Art, error) {
	if s.ClientID == "" || s.ClientSecret == "" {
		return nil, ErrUnavailable
	}
	key := strings.ToLower(string(q.Kind) + "\x00" + q.Artist + "\x00" + q.Album)
	found, ok := s.found.get(key)
	if !ok {
		var err error
		found, err = s.search(ctx, q, key)
		if err != nil {
			return nil, err
		}
	}
	a, err := s.HTTP.fetchImage(ctx, s.Name(), spotifyImageURL(found, q.Size))
	if len(found) > 0 && errors.Is(err, ErrNotFound) {
		s.found.drop(key) // the image is gone, so the next request searches again
	}
	return a, err
}

// search returns the images of the best match, which may have none, and remembers them as key.
func (s *Spotify) search(ctx context.Context, q Query, key string) ([]spotifyImage, error) {
	if s.HTTP.resting(s.apiHost()) {
		return nil, fmt.Errorf("spotify: %w", ErrResting)
	}
	var typ, term string
	switch q.Kind {
	case KindAlbum:
		typ, term = "album", "album:"+q.Album+" artist:"+q.Artist
	case KindArtist:
		typ, term = "artist", q.Artist
	default:
		return nil, ErrNotFound
	}
	// Before the budget, so that rejected credentials do not use up the day.
	token, err := s.accessToken(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	allowed := s.budget.take() && s.day.take(now)
	s.count.add(now, allowed)
	if !allowed {
		return nil, fmt.Errorf("spotify: over local request budget: %w", ErrResting)
	}
	defer s.save()
	u := s.APIBaseURL + "/v1/search?limit=5&type=" + typ + "&q=" + url.QueryEscape(strings.TrimSpace(term))
	var out spotifySearch
	if err := s.HTTP.getJSON(ctx, u, token, &out); err != nil {
		if errors.Is(err, errUnauthorized) {
			s.resetToken(token, err) // expired or revoked; refresh after a pause
		}
		return nil, err
	}

	var best spotifyItem
	if items := out.Albums.Items; q.Kind == KindAlbum && len(items) > 0 {
		best = pick(items,
			func(a spotifyItem) bool { return same(a.Name, q.Album) && a.hasArtist(q.Artist) },
			func(a spotifyItem) bool { return a.hasArtist(q.Artist) },
		)
	} else if items := out.Artists.Items; q.Kind == KindArtist && len(items) > 0 {
		best = pick(items, func(a spotifyItem) bool { return same(a.Name, q.Artist) })
	}
	s.found.set(key, best.Images)
	return best.Images, nil
}

func (it spotifyItem) hasArtist(name string) bool {
	for _, a := range it.Artists {
		if same(a.Name, name) {
			return true
		}
	}
	return false
}

// spotifyImageURL picks from images, which Spotify orders largest first.
func spotifyImageURL(images []spotifyImage, size Size) string {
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

// resetToken drops tok unless another request already replaced it, and holds
// off the next fetch so a token that is rejected on sight can't loop.
func (s *Spotify) resetToken(tok string, err error) {
	s.mu.Lock()
	if s.token == tok {
		s.token = ""
		s.retryAt, s.tokenErr = time.Now().Add(spotifyTokenRetry), err
	}
	s.mu.Unlock()
}

// accessToken returns a cached client-credentials token, refreshing it when
// expired. The lock is held during refresh so concurrent callers share one.
func (s *Spotify) accessToken(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if s.token != "" && now.Before(s.expires) {
		return s.token, nil
	}
	if now.Before(s.retryAt) {
		return "", s.tokenErr
	}
	tok, err := s.fetchToken(ctx)
	if err != nil {
		// Don't hold off on our own cancellation; that says nothing about Spotify.
		if ctx.Err() == nil {
			s.retryAt, s.tokenErr = now.Add(spotifyTokenRetry), err
		}
		return "", err
	}
	return tok, nil
}

// fetchToken requests a new token; the caller holds s.mu.
func (s *Spotify) fetchToken(ctx context.Context) (string, error) {
	form := url.Values{"grant_type": {"client_credentials"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(s.ClientID, s.ClientSecret)
	resp, err := s.HTTP.do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	if out.AccessToken == "" {
		return "", ErrUnavailable
	}
	ttl := max(out.ExpiresIn-30, 30)
	s.token = out.AccessToken
	s.expires = time.Now().Add(time.Duration(ttl) * time.Second)
	return s.token, nil
}

package art

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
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
	// Guess is art of something with another name, for when no source knows better.
	Guess bool
}

var (
	ErrNotFound    = errors.New("art not found")
	ErrUnavailable = errors.New("source unavailable")
	// ErrResting is a source that may have the art, but limits requests for now.
	ErrResting = errors.New("source limits requests")
)

type Source interface {
	Name() string
	Fetch(ctx context.Context, q Query) (*Art, error)
}

type Credentials struct {
	AppleMusicToken     string
	SpotifyClientID     string
	SpotifyClientSecret string
}

// Sources returns every source in priority order: Apple Music > Deezer > Spotify.
// Spotify bans for a day when asked too much, so it only gets what the others lack.
// Sources without credentials report ErrUnavailable and are skipped by a Pipeline.
// What Spotify answered is kept in stateFile, or only in memory when that is "".
func Sources(httpc *HTTPClient, c Credentials, stateFile string) []Source {
	spotify := NewSpotify(httpc, c.SpotifyClientID, c.SpotifyClientSecret)
	if stateFile != "" {
		spotify.load(stateFile)
	}
	return []Source{
		NewAppleMusic(httpc, c.AppleMusicToken),
		NewDeezer(httpc),
		spotify,
	}
}

// Pipeline tries sources in order and returns the first hit, or else the first guess.
type Pipeline []Source

// Fetch returns the first art found. If none is found, it reports an upstream
// error if any source failed, else ErrNotFound if any source missed, else
// ErrUnavailable.
//
// When ctx has a deadline, each source gets a fair share of the remaining
// time, so a slow high-priority source can't starve the fallbacks.
func (p Pipeline) Fetch(ctx context.Context, q Query) (*Art, error) {
	var upstream error
	var guess *Art
	notFound := false
	for i, s := range p {
		a, err := fetchWithShare(ctx, s, q, len(p)-i)
		switch {
		case err == nil && !a.Guess:
			return a, nil
		case err == nil:
			if guess == nil {
				guess = a
			}
		case errors.Is(err, ErrNotFound):
			notFound = true
		case errors.Is(err, ErrUnavailable):
		default:
			if upstream == nil || errors.Is(upstream, ErrResting) {
				upstream = err
			}
		}
	}
	switch {
	case guess != nil:
		return guess, nil
	case upstream != nil:
		return nil, upstream
	case notFound || len(p) == 0:
		return nil, ErrNotFound
	default:
		return nil, ErrUnavailable
	}
}

func fetchWithShare(ctx context.Context, s Source, q Query, left int) (*Art, error) {
	if deadline, ok := ctx.Deadline(); ok && left > 1 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Until(deadline)/time.Duration(left))
		defer cancel()
	}
	return s.Fetch(ctx, q)
}

// pick returns the first item matching the earliest predicate, else items[0].
func pick[T any](items []T, preds ...func(T) bool) T {
	for _, ok := range preds {
		for _, it := range items {
			if ok(it) {
				return it
			}
		}
	}
	return items[0]
}

func same(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

// alike is same but for punctuation and a " - Single" or " - EP" at the end. What stands in
// brackets counts, as another version often has another cover.
func alike(a, b string) bool {
	a, b = plain(a), plain(b)
	return a != "" && a == b
}

func plain(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimSuffix(strings.TrimSuffix(s, " - single"), " - ep")
	return strings.Map(func(r rune) rune {
		if unicode.In(r, unicode.L, unicode.M, unicode.N) {
			return r
		}
		return -1
	}, s)
}

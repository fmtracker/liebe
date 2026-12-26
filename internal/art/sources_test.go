package art

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// fakeUpstream serves canned JSON per path and "/img/<name>" images.
func fakeUpstream(t *testing.T, routes map[string]func(base string) string) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.URL.Path) > 5 && r.URL.Path[:5] == "/img/" {
			w.Header().Set("Content-Type", "image/jpeg")
			fmt.Fprint(w, r.URL.Path[5:])
			return
		}
		body, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, body(srv.URL))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func fetch(t *testing.T, s Source, q Query) string {
	t.Helper()
	a, err := s.Fetch(context.Background(), q)
	if err != nil {
		t.Fatalf("%s: %v", s.Name(), err)
	}
	if a.Source != s.Name() || a.ContentType != "image/jpeg" {
		t.Fatalf("%s: source=%q ct=%q", s.Name(), a.Source, a.ContentType)
	}
	return string(a.Body)
}

var (
	albumQ  = Query{Kind: KindAlbum, Artist: "Radiohead", Album: "Kid A", Size: SizeLarge}
	artistQ = Query{Kind: KindArtist, Artist: "Radiohead", Size: SizeSmall}
)

func TestDeezer(t *testing.T) {
	srv := fakeUpstream(t, map[string]func(string) string{
		"/search/album": func(b string) string {
			return `{"data":[
				{"title":"Other","artist":{"name":"Someone"},"cover_xl":"` + b + `/img/wrong"},
				{"title":"kid a","artist":{"name":"radiohead"},"cover_xl":"` + b + `/img/kida-xl","cover_big":"` + b + `/img/kida-big"}]}`
		},
		"/search/artist": func(b string) string {
			return `{"data":[{"name":"Radiohead","picture_small":"` + b + `/img/rh-small"}]}`
		},
	})
	s := NewDeezer(NewHTTPClient())
	s.BaseURL = srv.URL
	if got := fetch(t, s, albumQ); got != "kida-xl" {
		t.Fatalf("album image %q", got)
	}
	if got := fetch(t, s, artistQ); got != "rh-small" {
		t.Fatalf("artist image %q", got)
	}
}

func TestAppleMusic(t *testing.T) {
	srv := fakeUpstream(t, map[string]func(string) string{
		"/v1/catalog/us/search": func(b string) string {
			return `{"results":{"albums":{"data":[
				{"attributes":{"name":"Kid A","artistName":"Radiohead","artwork":{"url":"` + b + `/img/{w}x{h}"}}}]}}}`
		},
	})
	if _, err := NewAppleMusic(NewHTTPClient(), "").Fetch(context.Background(), albumQ); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("no token: %v", err)
	}
	s := NewAppleMusic(NewHTTPClient(), "tok")
	s.BaseURL = srv.URL
	if got := fetch(t, s, albumQ); got != "1200x1200" {
		t.Fatalf("album image %q", got)
	}
	if _, err := s.Fetch(context.Background(), artistQ); !errors.Is(err, ErrNotFound) {
		t.Fatalf("empty artists: %v", err)
	}
}

func TestSpotify(t *testing.T) {
	tokenCalls := 0
	srv := fakeUpstream(t, map[string]func(string) string{
		"/api/token": func(string) string {
			tokenCalls++
			return `{"access_token":"tok","expires_in":3600}`
		},
		"/v1/search": func(b string) string {
			return `{"albums":{"items":[{"name":"Kid A","artists":[{"name":"Radiohead"}],
				"images":[{"url":"` + b + `/img/640"},{"url":"` + b + `/img/300"},{"url":"` + b + `/img/64"}]}]}}`
		},
	})
	if _, err := NewSpotify(NewHTTPClient(), "", "").Fetch(context.Background(), albumQ); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("no creds: %v", err)
	}
	s := NewSpotify(NewHTTPClient(), "id", "secret")
	s.APIBaseURL, s.TokenURL = srv.URL, srv.URL+"/api/token"
	if got := fetch(t, s, albumQ); got != "640" {
		t.Fatalf("large image %q", got)
	}
	small := albumQ
	small.Size = SizeSmall
	if got := fetch(t, s, small); got != "64" {
		t.Fatalf("small image %q", got)
	}
	if tokenCalls != 1 {
		t.Fatalf("token fetched %d times, want 1", tokenCalls)
	}
}

func TestUpstreamStatusMapping(t *testing.T) {
	cases := map[int]error{http.StatusNotFound: ErrNotFound, http.StatusForbidden: ErrUnavailable}
	for code, want := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }))
		s := NewDeezer(NewHTTPClient())
		s.BaseURL = srv.URL
		_, err := s.Fetch(context.Background(), albumQ)
		srv.Close()
		if !errors.Is(err, want) {
			t.Fatalf("status %d: got %v, want %v", code, err, want)
		}
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) }))
	defer srv.Close()
	s := NewDeezer(NewHTTPClient())
	s.BaseURL = srv.URL
	_, err := s.Fetch(context.Background(), albumQ)
	if err == nil || errors.Is(err, ErrNotFound) || errors.Is(err, ErrUnavailable) {
		t.Fatalf("500: got %v, want upstream error", err)
	}
}

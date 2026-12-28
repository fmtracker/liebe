package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/liebe/liebe/internal/art"
)

type stubSource struct {
	name  string
	err   error
	calls *int
}

func (s stubSource) Name() string { return s.name }
func (s stubSource) Fetch(context.Context, art.Query) (*art.Art, error) {
	if s.calls != nil {
		*s.calls++
	}
	if s.err != nil {
		return nil, s.err
	}
	return &art.Art{Body: []byte("img-" + s.name), ContentType: "image/jpeg", Source: s.name}, nil
}

func newHandler(cfg Config, sources ...art.Source) http.Handler {
	cfg.Sources = sources
	cfg.Spec = []byte("openapi: 3.1.0\n")
	return New(cfg)
}

func get(h http.Handler, method, target, origin string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestArtStatus(t *testing.T) {
	cases := []struct {
		name   string
		src    art.Source
		target string
		want   int
	}{
		{"album ok", stubSource{name: "stub"}, "/art/album?artist=Radiohead&album=Kid+A&size=large", http.StatusOK},
		{"artist ok", stubSource{name: "stub"}, "/art/artist?artist=Radiohead", http.StatusOK},
		{"missing album", stubSource{name: "stub"}, "/art/album?artist=Radiohead", http.StatusBadRequest},
		{"bad size", stubSource{name: "stub"}, "/art/artist?artist=X&size=huge", http.StatusBadRequest},
		{"unknown provider", stubSource{name: "stub"}, "/art/album?artist=X&album=Y&provider=nope", http.StatusBadRequest},
		{"not found", stubSource{name: "stub", err: art.ErrNotFound}, "/art/album?artist=X&album=Y", http.StatusNotFound},
		{"unavailable", stubSource{name: "stub", err: art.ErrUnavailable}, "/art/album?artist=X&album=Y", http.StatusBadGateway},
		{"upstream error", stubSource{name: "stub", err: errors.New("boom")}, "/art/album?artist=X&album=Y", http.StatusBadGateway},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if w := get(newHandler(Config{}, c.src), http.MethodGet, c.target, ""); w.Code != c.want {
				t.Fatalf("status %d, want %d", w.Code, c.want)
			}
		})
	}
}

func TestPriorityAndProviders(t *testing.T) {
	h := newHandler(Config{},
		stubSource{name: "applemusic", err: art.ErrUnavailable},
		stubSource{name: "spotify"},
		stubSource{name: "deezer"},
	)
	for _, target := range []string{
		"/art/album?artist=X&album=Y",
		"/art/album?artist=X&album=Y&provider=all",
		"/art/artist?artist=X",
	} {
		w := get(h, http.MethodGet, target, "")
		if w.Code != http.StatusOK || w.Header().Get("X-Art-Source") != "spotify" {
			t.Fatalf("%s: status=%d source=%q, want spotify", target, w.Code, w.Header().Get("X-Art-Source"))
		}
	}
	for _, target := range []string{
		"/art/album?artist=X&album=Y&provider=deezer",
		"/art/album/deezer?artist=X&album=Y",
		"/art/artist/DEEZER?artist=X",
	} {
		w := get(h, http.MethodGet, target, "")
		if w.Code != http.StatusOK || w.Header().Get("X-Art-Source") != "deezer" {
			t.Fatalf("%s: status=%d source=%q, want deezer", target, w.Code, w.Header().Get("X-Art-Source"))
		}
	}
	w := get(h, http.MethodGet, "/art/providers", "")
	if want := `{"providers":["applemusic","spotify","deezer"]}`; strings.TrimSpace(w.Body.String()) != want {
		t.Fatalf("providers %q, want %q", w.Body.String(), want)
	}
}

func TestCacheSeparatesProviders(t *testing.T) {
	h := newHandler(Config{Cache: art.NewCache(0)}, stubSource{name: "spotify"}, stubSource{name: "deezer"})
	if src := get(h, http.MethodGet, "/art/album?artist=X&album=Y", "").Header().Get("X-Art-Source"); src != "spotify" {
		t.Fatalf("default source %q", src)
	}
	if src := get(h, http.MethodGet, "/art/album/deezer?artist=X&album=Y", "").Header().Get("X-Art-Source"); src != "deezer" {
		t.Fatalf("explicit provider served from wrong cache entry: %q", src)
	}
}

func TestMissesAndLimitsAreRemembered(t *testing.T) {
	for _, tc := range []struct {
		err         error
		code, calls int
	}{
		{art.ErrNotFound, http.StatusNotFound, 1},
		{art.ErrResting, http.StatusServiceUnavailable, 1},
		{errors.New("boom"), http.StatusBadGateway, 2},
	} {
		calls := 0
		h := newHandler(Config{Cache: art.NewCache(0)}, stubSource{name: "stub", err: tc.err, calls: &calls})
		for range 2 {
			if w := get(h, http.MethodGet, "/art/album?artist=X&album=Y", ""); w.Code != tc.code {
				t.Fatalf("%v: status %d, want %d", tc.err, w.Code, tc.code)
			}
		}
		if calls != tc.calls {
			t.Fatalf("%v: asked %d times, want %d", tc.err, calls, tc.calls)
		}
	}
}

func TestOpenAPIAndHealth(t *testing.T) {
	h := newHandler(Config{}, stubSource{name: "stub"})
	for _, tc := range []struct{ path, ct, body string }{
		{"/openapi.yaml", "application/yaml", "openapi:"},
		{"/healthz", "text/plain; charset=utf-8", "ok"},
	} {
		w := get(h, http.MethodGet, tc.path, "")
		if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Type"), tc.ct) || !strings.Contains(w.Body.String(), tc.body) {
			t.Fatalf("%s: status=%d ct=%q body=%q", tc.path, w.Code, w.Header().Get("Content-Type"), w.Body.String())
		}
	}
}

func TestCORS(t *testing.T) {
	h := newHandler(Config{CORSAllowOrigins: []string{"https://example.com"}}, stubSource{name: "stub"})

	w := get(h, http.MethodOptions, "/art/album?artist=X&album=Y", "https://example.com")
	if w.Code != http.StatusNoContent || w.Header().Get("Access-Control-Allow-Origin") != "https://example.com" {
		t.Fatalf("preflight status=%d acao=%q", w.Code, w.Header().Get("Access-Control-Allow-Origin"))
	}
	w = get(h, http.MethodGet, "/art/album?artist=X&album=Y", "https://example.com")
	if w.Header().Get("Access-Control-Allow-Origin") != "https://example.com" || w.Header().Get("Vary") != "Origin" {
		t.Fatalf("acao=%q vary=%q", w.Header().Get("Access-Control-Allow-Origin"), w.Header().Get("Vary"))
	}
	if w = get(h, http.MethodGet, "/healthz", "https://evil.com"); w.Header().Get("Access-Control-Allow-Origin") != "" || w.Header().Get("Vary") != "Origin" {
		t.Fatalf("disallowed origin got acao=%q vary=%q", w.Header().Get("Access-Control-Allow-Origin"), w.Header().Get("Vary"))
	}

	h = newHandler(Config{CORSAllowOrigins: []string{"*"}}, stubSource{name: "stub"})
	if w = get(h, http.MethodGet, "/healthz", "https://any.com"); w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("wildcard acao=%q", w.Header().Get("Access-Control-Allow-Origin"))
	}
}

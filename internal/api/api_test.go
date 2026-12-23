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
	name string
	art  *art.Art
	err  error
}

func (s stubSource) Name() string { return s.name }
func (s stubSource) Fetch(context.Context, art.Query) (*art.Art, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.art, nil
}

func testHandler(src art.Source) http.Handler {
	return New(Config{
		AlbumPipeline:  art.Pipeline{Sources: []art.Source{src}},
		ArtistPipeline: art.Pipeline{Sources: []art.Source{src}},
		Spec:           []byte("openapi: 3.1.0\n"),
	})
}

func TestGetAlbumOK(t *testing.T) {
	h := testHandler(stubSource{name: "stub", art: &art.Art{Body: []byte("img"), ContentType: "image/jpeg", Source: "stub"}})
	req := httptest.NewRequest(http.MethodGet, "/art/album?artist=Radiohead&album=Kid+A&size=large", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	if w.Header().Get("X-Art-Source") != "stub" {
		t.Fatalf("source header %q", w.Header().Get("X-Art-Source"))
	}
	if w.Body.String() != "img" {
		t.Fatalf("body %q", w.Body.String())
	}
}

func TestGetAlbumMissingParam(t *testing.T) {
	h := testHandler(stubSource{name: "stub"})
	req := httptest.NewRequest(http.MethodGet, "/art/album?artist=Radiohead", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status %d", w.Code)
	}
}

func TestGetAlbumNotFound(t *testing.T) {
	h := testHandler(stubSource{name: "stub", err: art.ErrNotFound})
	req := httptest.NewRequest(http.MethodGet, "/art/album?artist=X&album=Y", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("status %d", w.Code)
	}
}

func TestGetAlbumUpstreamError(t *testing.T) {
	h := testHandler(stubSource{name: "stub", err: errors.New("boom")})
	req := httptest.NewRequest(http.MethodGet, "/art/album?artist=X&album=Y", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusBadGateway {
		t.Fatalf("status %d", w.Code)
	}
}

func TestGetArtistOK(t *testing.T) {
	h := testHandler(stubSource{name: "stub", art: &art.Art{Body: []byte("img"), ContentType: "image/png", Source: "stub"}})
	req := httptest.NewRequest(http.MethodGet, "/art/artist?artist=Radiohead", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
}

func TestOpenAPIAndHealth(t *testing.T) {
	h := testHandler(stubSource{name: "stub"})
	for _, tc := range []struct {
		path string
		ct   string
		body string
	}{
		{"/openapi.yaml", "application/yaml", "openapi:"},
		{"/healthz", "text/plain; charset=utf-8", "ok"},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("%s status %d", tc.path, w.Code)
		}
		if !strings.Contains(w.Header().Get("Content-Type"), tc.ct) {
			t.Fatalf("%s content-type %q", tc.path, w.Header().Get("Content-Type"))
		}
		if !strings.Contains(w.Body.String(), tc.body) {
			t.Fatalf("%s body %q", tc.path, w.Body.String())
		}
	}
}

func TestProviderParam(t *testing.T) {
	deezer := stubSource{name: "deezer", err: art.ErrNotFound}
	spotify := stubSource{name: "spotify", art: &art.Art{Body: []byte("img"), ContentType: "image/jpeg", Source: "spotify"}}
	h := New(Config{
		AlbumPipeline:  art.Pipeline{Sources: []art.Source{deezer, spotify}},
		ArtistPipeline: art.Pipeline{Sources: []art.Source{deezer, spotify}},
		Sources:        map[string]art.Source{"deezer": deezer, "spotify": spotify},
		Spec:           []byte("openapi: 3.1.0\n"),
	})

	req := httptest.NewRequest(http.MethodGet, "/art/album?artist=Radiohead&album=Kid+A&provider=spotify", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK || w.Header().Get("X-Art-Source") != "spotify" {
		t.Fatalf("status=%d source=%q", w.Code, w.Header().Get("X-Art-Source"))
	}

	req = httptest.NewRequest(http.MethodGet, "/art/album/spotify?artist=Radiohead&album=Kid+A", nil)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK || w.Header().Get("X-Art-Source") != "spotify" {
		t.Fatalf("status=%d source=%q", w.Code, w.Header().Get("X-Art-Source"))
	}

	req = httptest.NewRequest(http.MethodGet, "/art/providers", nil)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "spotify") {
		t.Fatalf("providers status=%d body=%q", w.Code, w.Body.String())
	}
}

func TestUnknownProvider(t *testing.T) {
	h := testHandler(stubSource{name: "stub", art: &art.Art{Body: []byte("img"), ContentType: "image/jpeg", Source: "stub"}})
	req := httptest.NewRequest(http.MethodGet, "/art/album?artist=X&album=Y&provider=nope", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status %d", w.Code)
	}
}

func TestCORS(t *testing.T) {
	deezer := stubSource{name: "deezer", err: art.ErrNotFound}
	spotify := stubSource{name: "spotify", art: &art.Art{Body: []byte("img"), ContentType: "image/jpeg", Source: "spotify"}}
	h := New(Config{
		AlbumPipeline:    art.Pipeline{Sources: []art.Source{deezer, spotify}},
		ArtistPipeline:   art.Pipeline{Sources: []art.Source{deezer, spotify}},
		Sources:          map[string]art.Source{"deezer": deezer, "spotify": spotify},
		Spec:             []byte("openapi: 3.1.0\n"),
		CORSAllowOrigins: []string{"https://example.com"},
	})

	req := httptest.NewRequest(http.MethodOptions, "/art/album?artist=Radiohead&album=Kid+A", nil)
	req.Header.Set("Origin", "https://example.com")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusNoContent {
		t.Fatalf("status %d", w.Code)
	}
	if w.Header().Get("Access-Control-Allow-Origin") != "https://example.com" {
		t.Fatalf("cors header %q", w.Header().Get("Access-Control-Allow-Origin"))
	}

	req = httptest.NewRequest(http.MethodGet, "/art/album?artist=Radiohead&album=Kid+A", nil)
	req.Header.Set("Origin", "https://example.com")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Header().Get("Access-Control-Allow-Origin") != "https://example.com" {
		t.Fatalf("cors header %q", w.Header().Get("Access-Control-Allow-Origin"))
	}
}

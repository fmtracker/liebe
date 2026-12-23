package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/liebe/liebe/internal/art"
)

type Config struct {
	AlbumPipeline    art.Pipeline
	ArtistPipeline   art.Pipeline
	Sources          map[string]art.Source
	Spec             []byte
	Timeout          time.Duration
	Cache            *art.Cache
	CORSAllowOrigins []string
}

type Handler struct {
	cfg     Config
	album   art.Pipeline
	artist  art.Pipeline
	sources map[string]art.Source
	cache   *art.Cache
}

func New(cfg Config) http.Handler {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 4 * time.Second
	}
	h := &Handler{
		cfg:     cfg,
		album:   cfg.AlbumPipeline,
		artist:  cfg.ArtistPipeline,
		sources: cfg.Sources,
		cache:   cfg.Cache,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /art/album", h.getAlbum)
	mux.HandleFunc("GET /art/artist", h.getArtist)
	mux.HandleFunc("GET /art/album/{provider}", h.getAlbumProvider)
	mux.HandleFunc("GET /art/artist/{provider}", h.getArtistProvider)
	mux.HandleFunc("GET /art/providers", h.getProviders)
	mux.HandleFunc("GET /openapi.yaml", h.getSpec)
	mux.HandleFunc("GET /healthz", h.getHealth)
	return h.withCORS(mux)
}

func (h *Handler) getAlbum(w http.ResponseWriter, r *http.Request) {
	q, ok := parseAlbumQuery(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid request: artist, album required; size must be small, medium, or large")
		return
	}
	provider := r.URL.Query().Get("provider")
	p, err := h.pipelineFor(provider, h.album)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.serveArt(w, r, p, q, provider)
}

func (h *Handler) getArtist(w http.ResponseWriter, r *http.Request) {
	q, ok := parseArtistQuery(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid request: artist required; size must be small, medium, or large")
		return
	}
	provider := r.URL.Query().Get("provider")
	p, err := h.pipelineFor(provider, h.artist)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.serveArt(w, r, p, q, provider)
}

func (h *Handler) getAlbumProvider(w http.ResponseWriter, r *http.Request) {
	q, ok := parseAlbumQuery(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid request: artist, album required; size must be small, medium, or large")
		return
	}
	provider := r.PathValue("provider")
	p, err := h.pipelineFor(provider, art.Pipeline{})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.serveArt(w, r, p, q, provider)
}

func (h *Handler) getArtistProvider(w http.ResponseWriter, r *http.Request) {
	q, ok := parseArtistQuery(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid request: artist required; size must be small, medium, or large")
		return
	}
	provider := r.PathValue("provider")
	p, err := h.pipelineFor(provider, art.Pipeline{})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.serveArt(w, r, p, q, provider)
}

func (h *Handler) getProviders(w http.ResponseWriter, _ *http.Request) {
	names := make([]string, 0, len(h.sources))
	for name := range h.sources {
		names = append(names, name)
	}
	slices.Sort(names)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{"providers": names})
}

func (h *Handler) pipelineFor(provider string, fallback art.Pipeline) (art.Pipeline, error) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider == "" || provider == "all" {
		if len(fallback.Sources) > 0 {
			return fallback, nil
		}
		return art.Pipeline{Sources: h.allSources()}, nil
	}
	s, ok := h.sources[provider]
	if !ok {
		return art.Pipeline{}, errors.New("unknown provider")
	}
	return art.Pipeline{Sources: []art.Source{s}}, nil
}

func (h *Handler) allSources() []art.Source {
	names := make([]string, 0, len(h.sources))
	for name := range h.sources {
		names = append(names, name)
	}
	slices.Sort(names)
	out := make([]art.Source, 0, len(names))
	for _, name := range names {
		out = append(out, h.sources[name])
	}
	return out
}

func parseAlbumQuery(r *http.Request) (art.Query, bool) {
	artist := strings.TrimSpace(r.URL.Query().Get("artist"))
	album := strings.TrimSpace(r.URL.Query().Get("album"))
	size, ok := art.ParseSize(r.URL.Query().Get("size"))
	if artist == "" || album == "" || !ok {
		return art.Query{}, false
	}
	return art.Query{Kind: art.KindAlbum, Artist: artist, Album: album, Size: size}, true
}

func parseArtistQuery(r *http.Request) (art.Query, bool) {
	artist := strings.TrimSpace(r.URL.Query().Get("artist"))
	size, ok := art.ParseSize(r.URL.Query().Get("size"))
	if artist == "" || !ok {
		return art.Query{}, false
	}
	return art.Query{Kind: art.KindArtist, Artist: artist, Size: size}, true
}

func (h *Handler) serveArt(w http.ResponseWriter, r *http.Request, p art.Pipeline, q art.Query, provider string) {
	key := art.CacheKey(provider, q)
	if h.cache != nil {
		if a, ok := h.cache.Get(key); ok {
			writeArt(w, a)
			return
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), h.cfg.Timeout)
	defer cancel()
	a, err := p.Fetch(ctx, q)
	if err != nil {
		switch {
		case errors.Is(err, art.ErrNotFound):
			writeError(w, http.StatusNotFound, "art not found")
		case errors.Is(err, art.ErrUnavailable):
			writeError(w, http.StatusBadGateway, "provider unavailable")
		default:
			writeError(w, http.StatusBadGateway, "upstream sources failed")
		}
		return
	}
	if h.cache != nil {
		h.cache.Set(key, a)
	}
	writeArt(w, a)
}

func writeArt(w http.ResponseWriter, a *art.Art) {
	w.Header().Set("Content-Type", a.ContentType)
	w.Header().Set("X-Art-Source", a.Source)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(a.Body)
}

func (h *Handler) getSpec(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/yaml")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(h.cfg.Spec)
}

func (h *Handler) getHealth(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

func (h *Handler) withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := h.corsOrigin(r)
		if origin != "" {
			h.setCORS(w, origin)
		}
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *Handler) corsOrigin(r *http.Request) string {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" || len(h.cfg.CORSAllowOrigins) == 0 {
		return ""
	}
	for _, o := range h.cfg.CORSAllowOrigins {
		if o == "*" || strings.EqualFold(o, origin) {
			if o == "*" {
				return "*"
			}
			return origin
		}
	}
	return ""
}

func (h *Handler) setCORS(w http.ResponseWriter, origin string) {
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Add("Vary", "Origin")
}

func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func sortStrings(v []string) {
	for i := range len(v) {
		for j := i + 1; j < len(v); j++ {
			if v[j] < v[i] {
				v[i], v[j] = v[j], v[i]
			}
		}
	}
}

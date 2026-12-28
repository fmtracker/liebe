package api

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/liebe/liebe/internal/art"
)

type Config struct {
	// Sources in priority order. The default pipeline tries them in this order.
	Sources          []art.Source
	Spec             []byte
	Timeout          time.Duration
	Cache            *art.Cache
	CORSAllowOrigins []string
}

type handler struct {
	cfg    Config
	byName map[string]art.Source
}

func New(cfg Config) http.Handler {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 4 * time.Second
	}
	h := &handler{cfg: cfg, byName: make(map[string]art.Source, len(cfg.Sources))}
	for _, s := range cfg.Sources {
		h.byName[s.Name()] = s
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /art/album", h.serveArt(art.KindAlbum))
	mux.HandleFunc("GET /art/album/{provider}", h.serveArt(art.KindAlbum))
	mux.HandleFunc("GET /art/artist", h.serveArt(art.KindArtist))
	mux.HandleFunc("GET /art/artist/{provider}", h.serveArt(art.KindArtist))
	mux.HandleFunc("GET /art/providers", h.getProviders)
	mux.HandleFunc("GET /openapi.yaml", h.getSpec)
	mux.HandleFunc("GET /healthz", getHealth)
	return h.withCORS(mux)
}

func (h *handler) serveArt(kind art.Kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q, err := parseQuery(r, kind)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		provider := r.PathValue("provider")
		if provider == "" {
			provider = r.URL.Query().Get("provider")
		}
		provider = strings.ToLower(strings.TrimSpace(provider))
		if provider == "all" {
			provider = ""
		}
		p, ok := h.pipeline(provider)
		if !ok {
			writeError(w, http.StatusBadRequest, "unknown provider")
			return
		}

		key := cacheKey(provider, q)
		a, err := h.fetch(r.Context(), p, q, key)
		switch {
		case err == nil:
			writeArt(w, a)
		case errors.Is(err, art.ErrNotFound):
			writeError(w, http.StatusNotFound, "art not found")
		case errors.Is(err, art.ErrUnavailable):
			writeError(w, http.StatusBadGateway, "provider unavailable")
		case errors.Is(err, art.ErrResting):
			// Logged once, when the rest began.
			writeError(w, http.StatusServiceUnavailable, "a source that may have it limits requests, try again later")
		default:
			log.Printf("fetch %s %q/%q via %q: %v", q.Kind, q.Artist, q.Album, provider, err)
			writeError(w, http.StatusBadGateway, "upstream sources failed")
		}
	}
}

// fetch asks the cache, then the sources.
func (h *handler) fetch(ctx context.Context, p art.Pipeline, q art.Query, key string) (*art.Art, error) {
	if h.cfg.Cache != nil {
		if a, err := h.cfg.Cache.Get(key); !errors.Is(err, art.ErrNotCached) {
			return a, err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, h.cfg.Timeout)
	defer cancel()
	a, err := p.Fetch(ctx, q)
	if h.cfg.Cache != nil {
		if err == nil {
			h.cfg.Cache.Set(key, a)
		} else {
			h.cfg.Cache.SetError(key, err)
		}
	}
	return a, err
}

// pipeline returns all sources in priority order for "", or the named source.
func (h *handler) pipeline(provider string) (art.Pipeline, bool) {
	if provider == "" {
		return art.Pipeline(h.cfg.Sources), true
	}
	s, ok := h.byName[provider]
	if !ok {
		return nil, false
	}
	return art.Pipeline{s}, true
}

func parseQuery(r *http.Request, kind art.Kind) (art.Query, error) {
	v := r.URL.Query()
	size, ok := art.ParseSize(v.Get("size"))
	q := art.Query{Kind: kind, Artist: strings.TrimSpace(v.Get("artist")), Size: size}
	if kind == art.KindAlbum {
		q.Album = strings.TrimSpace(v.Get("album"))
		if q.Artist == "" || q.Album == "" || !ok {
			return q, errors.New("invalid request: artist, album required; size must be small, medium, or large")
		}
	} else if q.Artist == "" || !ok {
		return q, errors.New("invalid request: artist required; size must be small, medium, or large")
	}
	return q, nil
}

func cacheKey(provider string, q art.Query) string {
	return strings.Join([]string{
		provider,
		string(q.Kind),
		strings.ToLower(q.Artist),
		strings.ToLower(q.Album),
		string(q.Size),
	}, "\x00")
}

func writeArt(w http.ResponseWriter, a *art.Art) {
	w.Header().Set("Content-Type", a.ContentType)
	w.Header().Set("X-Art-Source", a.Source)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(a.Body)
}

func (h *handler) getProviders(w http.ResponseWriter, _ *http.Request) {
	names := make([]string, 0, len(h.cfg.Sources))
	for _, s := range h.cfg.Sources {
		names = append(names, s.Name())
	}
	writeJSON(w, http.StatusOK, map[string][]string{"providers": names})
}

func (h *handler) getSpec(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/yaml")
	_, _ = w.Write(h.cfg.Spec)
}

func getHealth(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok"))
}

func (h *handler) withCORS(next http.Handler) http.Handler {
	allowed := h.cfg.CORSAllowOrigins
	wildcard := slices.Contains(allowed, "*")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		switch {
		case len(allowed) == 0:
		case wildcard:
			if origin != "" {
				w.Header().Set("Access-Control-Allow-Origin", "*")
			}
		default:
			// Responses differ by Origin, so shared caches must key on it.
			w.Header().Add("Vary", "Origin")
			if origin != "" && slices.ContainsFunc(allowed, func(o string) bool { return strings.EqualFold(o, origin) }) {
				w.Header().Set("Access-Control-Allow-Origin", origin)
			}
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

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

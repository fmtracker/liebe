package main

import (
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/liebe/liebe/internal/api"
	"github.com/liebe/liebe/internal/art"
	"github.com/liebe/liebe/openapi"
)

func main() {
	loadDotEnv(".env")

	addr := ":8080"
	if v := os.Getenv("LIEBE_ADDR"); v != "" {
		addr = v
	}

	httpc := art.NewHTTPClient()
	deezer := art.NewDeezer(httpc)
	applemusic := art.NewAppleMusic(httpc)
	spotify := art.NewSpotify(httpc)

	sources := map[string]art.Source{
		"deezer":     deezer,
		"applemusic": applemusic,
		"spotify":    spotify,
	}

	cache := art.NewCache(24 * time.Hour)
	h := api.New(api.Config{
		AlbumPipeline:    art.Pipeline{Sources: []art.Source{deezer, applemusic, spotify}},
		ArtistPipeline:   art.Pipeline{Sources: []art.Source{deezer, applemusic, spotify}},
		Sources:          sources,
		Spec:             openapi.Spec,
		Timeout:          5 * time.Second,
		Cache:            cache,
		CORSAllowOrigins: splitCSV(os.Getenv("LIEBE_CORS_ORIGINS")),
	})

	srv := &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
	}

	log.Printf("liebe listening on %s", addr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

func loadDotEnv(path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(strings.Trim(v, `"'`))
		if k == "" || os.Getenv(k) != "" {
			continue
		}
		_ = os.Setenv(k, v)
	}
}

func splitCSV(v string) []string {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

package main

import (
	"errors"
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

	addr := os.Getenv("LIEBE_ADDR")
	if addr == "" {
		addr = ":8080"
	}

	// Priority: Apple Music > Spotify > Deezer.
	sources := art.Sources(art.NewHTTPClient(), art.Credentials{
		AppleMusicToken:     os.Getenv("APPLE_MUSIC_TOKEN"),
		SpotifyClientID:     os.Getenv("SPOTIFY_CLIENT_ID"),
		SpotifyClientSecret: os.Getenv("SPOTIFY_CLIENT_SECRET"),
	})

	srv := &http.Server{
		Addr: addr,
		Handler: api.New(api.Config{
			Sources:          sources,
			Spec:             openapi.Spec,
			Timeout:          5 * time.Second,
			Cache:            art.NewCache(24 * time.Hour),
			CORSAllowOrigins: splitCSV(os.Getenv("LIEBE_CORS_ORIGINS")),
		}),
		ReadHeaderTimeout: 5 * time.Second,
	}

	log.Printf("liebe listening on %s", addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

// loadDotEnv sets variables from a KEY=value file without overriding the environment.
func loadDotEnv(path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimPrefix(strings.TrimSpace(line), "export ")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		if !ok || k == "" || os.Getenv(k) != "" {
			continue
		}
		_ = os.Setenv(k, strings.Trim(strings.TrimSpace(v), `"'`))
	}
}

func splitCSV(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

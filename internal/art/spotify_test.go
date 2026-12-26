package art

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// spotifyWith serves tokens with tokenStatus and searches with searchStatus,
// counting calls to each.
func spotifyWith(t *testing.T, tokenStatus, searchStatus int) (s *Spotify, tokenCalls, searchCalls *int) {
	t.Helper()
	tokenCalls, searchCalls = new(int), new(int)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/token" {
			*tokenCalls++
			w.WriteHeader(tokenStatus)
			fmt.Fprint(w, `{"access_token":"tok","expires_in":3600}`)
			return
		}
		*searchCalls++
		w.WriteHeader(searchStatus)
		fmt.Fprint(w, `{"error":{"status":403,"message":"Active premium subscription required for the owner of the app."}}`)
	}))
	t.Cleanup(srv.Close)
	s = NewSpotify(NewHTTPClient(), "id", "secret")
	s.APIBaseURL, s.TokenURL = srv.URL, srv.URL+"/api/token"
	return s, tokenCalls, searchCalls
}

func TestSpotifyRetriesTokenAfterPause(t *testing.T) {
	s, tokens, _ := spotifyWith(t, http.StatusBadRequest, http.StatusOK)
	_, _ = s.Fetch(context.Background(), albumQ)
	s.retryAt = time.Now().Add(-time.Second) // pause over
	_, _ = s.Fetch(context.Background(), albumQ)
	if *tokens != 2 {
		t.Fatalf("token calls=%d, want 2 (retry after pause)", *tokens)
	}
}

func TestSpotifyTokenReuse(t *testing.T) {
	cases := []struct {
		name                  string
		tokenStatus, search   int
		wantToken, wantSearch int
	}{
		// 403 means the token is fine but not allowed: keep it.
		{"search 403 keeps token", http.StatusOK, http.StatusForbidden, 1, 10},
		// 401 means the token itself was rejected: drop it, but pause before
		// fetching another so a persistent 401 can't flood either endpoint.
		{"search 401 drops token, then pauses", http.StatusOK, http.StatusUnauthorized, 1, 1},
		// Failing token endpoint is asked once, then held off.
		{"token 400 is throttled", http.StatusBadRequest, http.StatusOK, 1, 0},
		{"token 403 is throttled", http.StatusForbidden, http.StatusOK, 1, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, tokens, searches := spotifyWith(t, c.tokenStatus, c.search)
			for range 10 {
				if _, err := s.Fetch(context.Background(), albumQ); err == nil {
					t.Fatalf("expected error")
				}
			}
			if *tokens != c.wantToken || *searches != c.wantSearch {
				t.Fatalf("token calls=%d search calls=%d, want %d/%d", *tokens, *searches, c.wantToken, c.wantSearch)
			}
		})
	}
}

package art

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

type stubSource struct {
	name  string
	art   *Art
	err   error
	calls *int
}

func (s stubSource) Name() string { return s.name }
func (s stubSource) Fetch(context.Context, Query) (*Art, error) {
	if s.calls != nil {
		*s.calls++
	}
	if s.err != nil {
		return nil, s.err
	}
	return s.art, nil
}

var q = Query{Kind: KindAlbum, Artist: "x", Album: "y", Size: SizeLarge}

func TestSourcesPriority(t *testing.T) {
	var names []string
	for _, s := range Sources(NewHTTPClient(), Credentials{}) {
		names = append(names, s.Name())
	}
	want := []string{"applemusic", "spotify", "deezer"}
	if !slices.Equal(names, want) {
		t.Fatalf("order %v, want %v", names, want)
	}
}

func TestPipelineFirstHitStops(t *testing.T) {
	var calls int
	p := Pipeline{
		stubSource{name: "a", err: ErrUnavailable},
		stubSource{name: "b", art: &Art{Source: "b"}},
		stubSource{name: "c", art: &Art{Source: "c"}, calls: &calls},
	}
	got, err := p.Fetch(context.Background(), q)
	if err != nil || got.Source != "b" {
		t.Fatalf("got %v, %v", got, err)
	}
	if calls != 0 {
		t.Fatalf("later source called %d times", calls)
	}
}

type hangSource struct{}

func (hangSource) Name() string { return "hang" }
func (hangSource) Fetch(ctx context.Context, _ Query) (*Art, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestPipelineSlowSourceDoesNotStarveFallback(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	p := Pipeline{hangSource{}, stubSource{name: "deezer", art: &Art{Source: "deezer"}}}
	got, err := p.Fetch(ctx, q)
	if err != nil || got.Source != "deezer" {
		t.Fatalf("got %v, %v; want deezer fallback", got, err)
	}
}

func TestPipelineErrors(t *testing.T) {
	boom := errors.New("boom")
	cases := []struct {
		name string
		errs []error
		want error
	}{
		{"empty", nil, ErrNotFound},
		{"all not found", []error{ErrNotFound, ErrNotFound}, ErrNotFound},
		{"all unavailable", []error{ErrUnavailable, ErrUnavailable}, ErrUnavailable},
		{"unavailable then not found", []error{ErrUnavailable, ErrNotFound}, ErrNotFound},
		{"upstream wins over not found", []error{ErrNotFound, boom}, boom},
		{"upstream before not found", []error{boom, ErrNotFound}, boom},
		{"wrapped not found", []error{fmt.Errorf("x: %w", ErrNotFound)}, ErrNotFound},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var p Pipeline
			for i, err := range c.errs {
				p = append(p, stubSource{name: fmt.Sprint(i), err: err})
			}
			_, err := p.Fetch(context.Background(), q)
			if !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
		})
	}
}

func TestParseSize(t *testing.T) {
	cases := []struct {
		in   string
		want Size
		ok   bool
	}{
		{"", SizeLarge, true},
		{"small", SizeSmall, true},
		{"medium", SizeMedium, true},
		{"large", SizeLarge, true},
		{"huge", "", false},
	}
	for _, c := range cases {
		got, ok := ParseSize(c.in)
		if got != c.want || ok != c.ok {
			t.Fatalf("ParseSize(%q) = (%q,%v), want (%q,%v)", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestCache(t *testing.T) {
	c := NewCache(time.Minute)
	if _, ok := c.Get("k"); ok {
		t.Fatalf("expected miss")
	}
	c.Set("k", &Art{Body: []byte("x")})
	if got, ok := c.Get("k"); !ok || string(got.Body) != "x" {
		t.Fatalf("expected hit")
	}
}

func TestCacheBounded(t *testing.T) {
	c := NewCache(time.Hour)
	for i := range cacheMaxEntries + 100 {
		c.Set(fmt.Sprint(i), &Art{})
	}
	if n := len(c.items); n > cacheMaxEntries {
		t.Fatalf("cache has %d entries, max %d", n, cacheMaxEntries)
	}
}

func TestCacheBoundsBytes(t *testing.T) {
	c := NewCache(time.Hour)
	for i := range 100 {
		c.Set(fmt.Sprint(i), &Art{Body: make([]byte, 1<<20)})
	}
	if len(c.items) != 64 {
		t.Fatalf("kept %d images of 1 MiB, want 64", len(c.items))
	}
	if _, ok := c.Get("99"); !ok {
		t.Fatal("the newest image is gone")
	}
	for range 100 {
		c.Set("99", &Art{Body: make([]byte, 1<<20)})
	}
	if len(c.items) != 64 {
		t.Fatalf("replacing one image left %d, want 64", len(c.items))
	}
}

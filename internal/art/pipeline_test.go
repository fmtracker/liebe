package art

import (
	"context"
	"errors"
	"testing"
	"time"
)

type stubSource struct {
	name string
	art  *Art
	err  error
}

func (s stubSource) Name() string { return s.name }
func (s stubSource) Fetch(context.Context, Query) (*Art, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.art, nil
}

func TestPipelineFirstHit(t *testing.T) {
	p := Pipeline{Sources: []Source{
		stubSource{name: "a", err: ErrNotFound},
		stubSource{name: "b", art: &Art{Body: []byte("ok"), ContentType: "image/jpeg", Source: "b"}},
		stubSource{name: "c", art: &Art{Body: []byte("nope"), ContentType: "image/jpeg", Source: "c"}},
	}}
	got, err := p.Fetch(context.Background(), Query{Kind: KindAlbum, Artist: "x", Album: "y", Size: SizeLarge})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if got.Source != "b" {
		t.Fatalf("got source %q", got.Source)
	}
}

func TestPipelineAllNotFound(t *testing.T) {
	p := Pipeline{Sources: []Source{
		stubSource{name: "a", err: ErrNotFound},
		stubSource{name: "b", err: ErrNotFound},
	}}
	_, err := p.Fetch(context.Background(), Query{Kind: KindArtist, Artist: "x", Size: SizeLarge})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestPipelineUpstreamError(t *testing.T) {
	boom := errors.New("boom")
	p := Pipeline{Sources: []Source{
		stubSource{name: "a", err: ErrNotFound},
		stubSource{name: "b", err: boom},
	}}
	_, err := p.Fetch(context.Background(), Query{Kind: KindAlbum, Artist: "x", Album: "y", Size: SizeLarge})
	if !errors.Is(err, boom) {
		t.Fatalf("want boom, got %v", err)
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
	q := Query{Kind: KindAlbum, Artist: "A", Album: "B", Size: SizeLarge}
	key := CacheKey("itunes", q)
	if _, ok := c.Get(key); ok {
		t.Fatalf("expected miss")
	}
	c.Set(key, &Art{Body: []byte("x"), ContentType: "image/jpeg", Source: "itunes"})
	got, ok := c.Get(key)
	if !ok || string(got.Body) != "x" {
		t.Fatalf("expected hit")
	}
}

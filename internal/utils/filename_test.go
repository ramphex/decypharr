package utils

import (
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestShortenFileNameKeepsNamesThatFit(t *testing.T) {
	for _, name := range []string{"", "Movie.2023.1080p.mkv", strings.Repeat("a", 251) + ".mkv"} {
		if got := ShortenFileName(name, 255); got != name {
			t.Fatalf("ShortenFileName(%q) = %q, want it unchanged", name, got)
		}
	}
}

func TestShortenFileNameFitsAndKeepsExtension(t *testing.T) {
	for _, tc := range []struct{ name, ext string }{
		{strings.Repeat("a", 252) + ".mkv", ".mkv"},
		{strings.Repeat("a", 300) + ".srt", ".srt"},
		{strings.Repeat("a", 300) + ".a long final part", "]"},
		{strings.Repeat("日", 100) + ".mkv", ".mkv"},
	} {
		got := ShortenFileName(tc.name, 255)
		if len(got) > 255 {
			t.Errorf("%q shortened to %d bytes, want at most 255", tc.name, len(got))
		}
		if !strings.HasSuffix(got, tc.ext) {
			t.Errorf("shortened name %q does not end in %q", got, tc.ext)
		}
		if !utf8.ValidString(got) {
			t.Errorf("shortened name %q is not valid UTF-8", got)
		}
		if again := ShortenFileName(tc.name, 255); again != got {
			t.Errorf("shortening is not stable: %q, then %q", got, again)
		}
	}
}

func TestShortenFileNameKeepsDistinctNamesDistinct(t *testing.T) {
	prefix := strings.Repeat("a", 300)
	if a, b := ShortenFileName(prefix+"1.mkv", 255), ShortenFileName(prefix+"2.mkv", 255); a == b {
		t.Fatalf("two names shortened to the same %q", a)
	}
}

func TestShortenPathBase(t *testing.T) {
	for _, path := range []string{"", "/links/Show.S01E01"} {
		if got := ShortenPathBase(path, 255); got != path {
			t.Errorf("ShortenPathBase(%q) = %q, want it unchanged", path, got)
		}
	}
	got := ShortenPathBase(filepath.Join("/links", strings.Repeat("a", 300)), 255)
	if filepath.Dir(got) != "/links" || len(filepath.Base(got)) > 255 {
		t.Errorf("ShortenPathBase returned %q", got)
	}
}

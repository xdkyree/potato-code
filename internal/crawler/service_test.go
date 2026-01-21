package crawler

import (
	"net/http"
	"testing"
)

func TestIsAssetURL(t *testing.T) {
	cases := []struct {
		url  string
		want bool
	}{
		{"http://abc.onion/styles/main.css", true},
		{"http://abc.onion/script.js", true},
		{"http://abc.onion/image.jpg", true},
		{"http://abc.onion/font.woff2", true},
		{"http://abc.onion/download.php?file=1", true},
		{"http://abc.onion/forum/thread/1", false},
		{"http://abc.onion/", false},
		{"http://abc.onion/page.html", false}, // .html pages are likely content
	}

	for _, c := range cases {
		got := isAssetURL(c.url)
		if got != c.want {
			t.Fatalf("isAssetURL(%q) = %v, want %v", c.url, got, c.want)
		}
	}
}

func TestExtractLinksSkipsAssets(t *testing.T) {
	s := NewService("", &http.Client{}, CrawlConfig{})

	base := "http://abcde.onion/base"
	html := `
        <a href="/styles/main.css">css</a>
        <a href="/forum/thread1">thread</a>
        <a href="http://abcde.onion/assets/image.jpg">img</a>
        <a href="/page">page</a>
    `

	links := s.extractLinks(html, base)

	// Ensure assets are not present and expected pages are
	found := make(map[string]bool)
	for _, l := range links {
		found[l] = true
	}

	if found["http://abcde.onion/styles/main.css"] || found["http://abcde.onion/assets/image.jpg"] {
		t.Fatalf("asset links were not filtered: %v", links)
	}

	if !found["http://abcde.onion/forum/thread1"] {
		t.Fatalf("expected thread link missing: %v", links)
	}

	if !found["http://abcde.onion/page"] {
		t.Fatalf("expected page link missing: %v", links)
	}
}

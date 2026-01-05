package parser

import (
	"strings"

	"github.com/PuerkitoBio/goquery"
)

type GenericExtractor struct{}

func (g *GenericExtractor) Name() string {
	return "Generic"
}

func (g *GenericExtractor) Score(doc *goquery.Document) int {
	return 1 // Always matches as fallback
}

func (g *GenericExtractor) Extract(doc *goquery.Document) (Thread, error) {
	thread := Thread{}
	
	// Try common title selectors
	titleSelectors := []string{"h1", "title", ".post-title", ".thread-title"}
	for _, sel := range titleSelectors {
		if title := strings.TrimSpace(doc.Find(sel).First().Text()); title != "" {
			thread.Title = title
			break
		}
	}
	
	// Extract body text as single post
	post := Post{
		Order: 1,
		Text:  strings.TrimSpace(doc.Find("body").Text()),
	}
	
	if bodyHTML, err := doc.Find("body").Html(); err == nil {
		post.RawHTML = bodyHTML
	}
	
	thread.Posts = []Post{post}
	
	return thread, nil
}

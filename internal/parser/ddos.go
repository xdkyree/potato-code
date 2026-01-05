package parser

import (
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
)

// Thread represents a forum thread with metadata and posts
type Thread struct {
	ID        string    `json:"id,omitempty"`
	Title     string    `json:"title,omitempty"`
	ForumPath []string  `json:"forum_path,omitempty"`
	Tags      []string  `json:"tags,omitempty"`
	Posts     []Post    `json:"posts"`
}

// Post represents a single forum post
type Post struct {
	ID         string    `json:"id,omitempty"`
	Order      int       `json:"order"`
	Author     string    `json:"author,omitempty"`
	RawDate    string    `json:"raw_date,omitempty"`
	ParsedDate time.Time `json:"parsed_date,omitempty"`
	Text       string    `json:"text"`
	RawHTML    string    `json:"raw_html,omitempty"`
}

// ForumExtractor interface for different forum types
type ForumExtractor interface {
	Name() string
	Score(doc *goquery.Document) int
	Extract(doc *goquery.Document) (Thread, error)
}

// AutoExtract detects forum type and extracts posts
func AutoExtract(html string, url string) (Thread, error) {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		return Thread{}, err
	}

	extractors := []ForumExtractor{
		&XenForoExtractor{},
		&GenericExtractor{},
	}

	var bestExtractor ForumExtractor
	bestScore := 0

	for _, e := range extractors {
		score := e.Score(doc)
		if score > bestScore {
			bestScore = score
			bestExtractor = e
		}
	}

	if bestExtractor == nil {
		bestExtractor = &GenericExtractor{}
	}

	thread, err := bestExtractor.Extract(doc)
	if err != nil {
		return Thread{}, err
	}

	return thread, nil
}



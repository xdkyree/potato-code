package parser

import (
	"strings"

	"github.com/PuerkitoBio/goquery"
)

type XenForoExtractor struct{}

func (x *XenForoExtractor) Name() string {
	return "XenForo"
}

func (x *XenForoExtractor) Score(doc *goquery.Document) int {
	score := 0
	
	// Check for XenForo-specific classes
	if doc.Find(".message-inner").Length() > 0 {
		score += 30
	}
	if doc.Find(".message-userDetails").Length() > 0 {
		score += 25
	}
	if doc.Find(".message-content").Length() > 0 {
		score += 20
	}
	if doc.Find(".p-body-pageContent").Length() > 0 {
		score += 15
	}
	
	// Check meta tag
	doc.Find("meta").Each(func(i int, s *goquery.Selection) {
		if name, _ := s.Attr("name"); name == "generator" {
			if content, _ := s.Attr("content"); strings.Contains(strings.ToLower(content), "xenforo") {
				score += 50
			}
		}
	})
	
	return score
}

func (x *XenForoExtractor) Extract(doc *goquery.Document) (Thread, error) {
	thread := Thread{}
	
	// Extract thread title
	thread.Title = strings.TrimSpace(doc.Find(".p-title-value").First().Text())
	
	// Extract breadcrumb path
	doc.Find(".p-breadcrumbs li").Each(func(i int, s *goquery.Selection) {
		crumb := strings.TrimSpace(s.Find("a").Text())
		if crumb != "" {
			thread.ForumPath = append(thread.ForumPath, crumb)
		}
	})
	
	// Extract posts
	postOrder := 1
	doc.Find(".message").Each(func(i int, s *goquery.Selection) {
		post := Post{
			Order: postOrder,
		}
		postOrder++
		
		// Post ID
		if id, exists := s.Attr("data-content"); exists {
			post.ID = id
		}
		
		// Author
		post.Author = strings.TrimSpace(s.Find(".username").First().Text())
		
		// Date
		post.RawDate = strings.TrimSpace(s.Find(".message-attribution-main time").First().Text())
		
		// Text content
		messageContent := s.Find(".message-content").First()
		post.Text = strings.TrimSpace(messageContent.Text())
		
		// Raw HTML
		if html, err := messageContent.Html(); err == nil {
			post.RawHTML = html
		}
		
		if post.Text != "" || post.Author != "" {
			thread.Posts = append(thread.Posts, post)
		}
	})
	
	return thread, nil
}

package parser

import "time"

// ParsedPost represents a flattened post structure ready for ClickHouse insertion.
type ParsedPost struct {
	PostID      string            `ch:"post_id"`
	ThreadTitle string            `ch:"thread_title"`
	URL         string            `ch:"url"`
	ForumPath   []string          `ch:"forum_path"`
	Author      string            `ch:"author"`
	PostDate    time.Time         `ch:"post_date"`
	ParsedAt    time.Time         `ch:"parsed_at"`
	TextContent string            `ch:"text_content"`
	Attributes  map[string]string `ch:"attributes"`
}

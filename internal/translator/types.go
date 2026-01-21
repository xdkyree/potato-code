package translator

import "time"

// ParsedData represents the structure of parsed JSON files
type ParsedData struct {
	ParsedAt time.Time `json:"parsed_at"`
	Threads  []Thread  `json:"threads"`
}

// Thread represents a forum thread with posts
type Thread struct {
	Title     string   `json:"title"`
	ForumPath []string `json:"forum_path"`
	Posts     []Post   `json:"posts"`
}

// Post represents a single forum post
type Post struct {
	ID         string    `json:"id"`
	Order      int       `json:"order"`
	Author     string    `json:"author"`
	RawDate    string    `json:"raw_date,omitempty"`
	ParsedDate time.Time `json:"parsed_date"`
	Text       string    `json:"text"`
	RawHTML    string    `json:"raw_html,omitempty"`
}

// TranslatedData represents translated content
type TranslatedData struct {
	TranslatedAt time.Time         `json:"translated_at"`
	SourceFile   string            `json:"source_file"`
	SourceLang   string            `json:"source_lang"`
	TargetLang   string            `json:"target_lang"`
	Threads      []TranslatedThread `json:"threads"`
}

// TranslatedThread represents a translated forum thread
type TranslatedThread struct {
	Title           string           `json:"title"`
	TitleTranslated string           `json:"title_translated"`
	ForumPath       []string         `json:"forum_path"`
	Posts           []TranslatedPost `json:"posts"`
}

// TranslatedPost represents a translated forum post
type TranslatedPost struct {
	ID              string    `json:"id"`
	Order           int       `json:"order"`
	Author          string    `json:"author"`
	ParsedDate      time.Time `json:"parsed_date"`
	Text            string    `json:"text"`
	TextTranslated  string    `json:"text_translated"`
}

// PostTranslationRow represents a ClickHouse row for post_translations_libre table
type PostTranslationRow struct {
	PostID                 string            `ch:"post_id"`
	DetectedLanguage       string            `ch:"detected_language"`
	TranslatedThreadTitle  string            `ch:"translated_thread_title"`
	URL                    string            `ch:"url"`
	ForumPath              []string          `ch:"forum_path"`
	Author                 string            `ch:"author"`
	PostDate               time.Time         `ch:"post_date"`
	TranslatedAt           time.Time         `ch:"translated_at"`
	TranslatedTextContent  string            `ch:"translated_text_content"`
	Attributes             map[string]string `ch:"attributes"`
}

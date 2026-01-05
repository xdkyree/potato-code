package crawler

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/kyree/darkweb-intel-pipeline/internal/extractor"
)

var (
	// Match .onion URLs - stop at common delimiters
	onionURLPattern = regexp.MustCompile(`https?://[a-z2-7]{16,56}\.onion(?:/[^\s"'<>)\]]*)?`)
	// Match just .onion domains
	onionDomainPattern = regexp.MustCompile(`[a-z2-7]{16,56}\.onion`)
	// Remove HTML tags
	htmlTagPattern = regexp.MustCompile(`<[^>]*>`)
	// Match href attributes
	hrefPattern = regexp.MustCompile(`href=["']([^"']+)["']`)
)

// Service handles target discovery
type Service struct {
	targetsFile string
	httpClient  *http.Client
	config      CrawlConfig
}

// NewService creates a new crawler service
func NewService(targetsFile string, httpClient *http.Client, cfg CrawlConfig) *Service {
	return &Service{
		targetsFile: targetsFile,
		httpClient:  httpClient,
		config:      cfg,
	}
}

// DiscoverFromExtracted finds new targets from extracted intelligence
func (s *Service) DiscoverFromExtracted(extractedPath string) (*CrawlResult, error) {
	// Read extracted file
	data, err := os.ReadFile(extractedPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read extracted file: %w", err)
	}

	// Parse JSON
	var extracted extractor.ExtractedData
	if err := json.Unmarshal(data, &extracted); err != nil {
		return nil, fmt.Errorf("failed to parse JSON: %w", err)
	}

	// Find all .onion URLs
	var discovered []Target
	seen := make(map[string]bool)

	for _, thread := range extracted.Threads {
		// Check service provider contacts
		if thread.ServiceProvider != nil {
			for _, contact := range thread.ServiceProvider.Contacts {
				if contact.Type == "onion" || contact.Type == "url" {
					targets := s.extractOnionURLs(contact.Value)
					for _, target := range targets {
						if !seen[target.URL] {
							seen[target.URL] = true
							target.Source = fmt.Sprintf("thread:%s", thread.ThreadTitle)
							discovered = append(discovered, target)
						}
					}
				}
			}
		}

		// Check supporting posts
		for _, post := range thread.SupportingPosts {
			for _, contact := range post.Contacts {
				if contact.Type == "onion" || contact.Type == "url" {
					targets := s.extractOnionURLs(contact.Value)
					for _, target := range targets {
						if !seen[target.URL] {
							seen[target.URL] = true
							target.Source = fmt.Sprintf("post:%s", post.PostID)
							discovered = append(discovered, target)
						}
					}
				}
			}
		}
	}

	return &CrawlResult{
		DiscoveredTargets: discovered,
		TotalFound:        len(discovered),
	}, nil
}

// DiscoverFromRaw finds .onion URLs directly from raw scraped content
func (s *Service) DiscoverFromRaw(rawPath string) (*CrawlResult, error) {
	data, err := os.ReadFile(rawPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read raw file: %w", err)
	}

	// Parse raw JSON structure
	var rawData struct {
		Results []struct {
			URL  string `json:"url"`
			Body string `json:"body"`
		} `json:"results"`
	}

	if err := json.Unmarshal(data, &rawData); err != nil {
		return nil, fmt.Errorf("failed to parse JSON: %w", err)
	}

	var discovered []Target
	seen := make(map[string]bool)

	// Extract from each result's body
	for _, result := range rawData.Results {
		targets := s.extractOnionURLs(result.Body)
		for _, target := range targets {
			if !seen[target.URL] {
				seen[target.URL] = true
				target.Source = result.URL
				discovered = append(discovered, target)
			}
		}
	}

	return &CrawlResult{
		DiscoveredTargets: discovered,
		TotalFound:        len(discovered),
	}, nil
}

// extractOnionURLs finds all .onion URLs in text
func (s *Service) extractOnionURLs(text string) []Target {
	var targets []Target
	seen := make(map[string]bool)
	
	// Clean HTML tags first
	cleanText := htmlTagPattern.ReplaceAllString(text, " ")
	
	// Find all full URLs
	matches := onionURLPattern.FindAllString(cleanText, -1)
	for _, match := range matches {
		// Clean and validate URL
		cleaned := cleanURL(match)
		if cleaned != "" && !seen[cleaned] {
			seen[cleaned] = true
			targets = append(targets, Target{
				URL:  cleaned,
				Type: guessType(cleaned),
			})
		}
	}

	// If no full URLs, try to find domains and construct URLs
	if len(matches) == 0 {
		domains := onionDomainPattern.FindAllString(cleanText, -1)
		for _, domain := range domains {
			url := "http://" + domain
			if !seen[url] {
				seen[url] = true
				targets = append(targets, Target{
					URL:  url,
					Type: "unknown",
				})
			}
		}
	}

	return targets
}

// cleanURL removes trailing punctuation and invalid characters
func cleanURL(url string) string {
	// Remove trailing punctuation that might be part of HTML/text
	url = strings.TrimRight(url, ".,;:!?'\"`)]}")
	
	// Validate it's a proper URL
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		return ""
	}
	
	// Must contain .onion
	if !strings.Contains(url, ".onion") {
		return ""
	}
	
	// Remove any HTML fragments
	if strings.Contains(url, "<") || strings.Contains(url, ">") {
		return ""
	}
	
	return url
}

// AddToTargets adds new targets to targets.txt, avoiding duplicates
func (s *Service) AddToTargets(targets []Target) (int, error) {
	// Read existing targets and clean them
	existing := make(map[string]bool)
	var validExisting []string
	
	if file, err := os.Open(s.targetsFile); err == nil {
		defer file.Close()
		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line != "" && !strings.HasPrefix(line, "#") {
				// Clean the URL
				cleaned := cleanURL(line)
				if cleaned != "" && !existing[cleaned] {
					existing[cleaned] = true
					validExisting = append(validExisting, cleaned)
				}
			}
		}
	}

	// Find new targets
	var newTargets []string
	for _, target := range targets {
		if !existing[target.URL] {
			newTargets = append(newTargets, target.URL)
			existing[target.URL] = true
			validExisting = append(validExisting, target.URL)
		}
	}

	// Rewrite entire file with cleaned URLs
	file, err := os.OpenFile(s.targetsFile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return 0, fmt.Errorf("failed to open targets file: %w", err)
	}
	defer file.Close()

	for _, url := range validExisting {
		if _, err := file.WriteString(url + "\n"); err != nil {
			return 0, fmt.Errorf("failed to write target: %w", err)
		}
	}

	if len(newTargets) > 0 {
		log.Printf("✓ Added %d new targets to %s", len(newTargets), s.targetsFile)
	}
	log.Printf("✓ Cleaned and deduplicated %d total targets", len(validExisting))

	return len(newTargets), nil
}

// CrawlFromSeeds actively crawls URLs to discover new pages
func (s *Service) CrawlFromSeeds(seeds []string) (*CrawlResult, error) {
	if s.httpClient == nil {
		return nil, fmt.Errorf("http client not configured")
	}

	var discovered []Target
	seen := make(map[string]bool)
	queue := make([]Target, 0)

	// Initialize queue with seeds
	for _, seed := range seeds {
		queue = append(queue, Target{URL: seed, Depth: 0, Source: "seed"})
		seen[seed] = true
	}

	pagesVisited := 0

	for len(queue) > 0 && pagesVisited < s.config.MaxPages {
		// Pop from queue
		current := queue[0]
		queue = queue[1:]

		// Skip if too deep
		if current.Depth > s.config.MaxDepth {
			continue
		}

		log.Printf("Crawling [depth=%d]: %s", current.Depth, current.URL)

		// Fetch page
		body, err := s.fetchPage(current.URL)
		if err != nil {
			log.Printf("  Warning: Failed to fetch %s: %v", current.URL, err)
			continue
		}
		pagesVisited++

		// Extract links from HTML
		links := s.extractLinks(body, current.URL)

		log.Printf("  Found %d links", len(links))

		// Process each link
		for _, link := range links {
			if seen[link] {
				continue
			}
			seen[link] = true

			// Check if same domain
			if s.config.SameDomainOnly {
				if !s.isSameDomain(current.URL, link) {
					continue
				}
			}

			target := Target{
				URL:    link,
				Source: current.URL,
				Type:   guessType(link),
				Depth:  current.Depth + 1,
			}

			discovered = append(discovered, target)

			// Add to queue for further crawling
			if target.Depth <= s.config.MaxDepth {
				queue = append(queue, target)
			}
		}
	}

	log.Printf("✓ Crawled %d pages", pagesVisited)

	return &CrawlResult{
		DiscoveredTargets: discovered,
		TotalFound:        len(discovered),
	}, nil
}

// fetchPage fetches a page via Tor
func (s *Service) fetchPage(url string) (string, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return "", err
	}

	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; rv:91.0) Gecko/20100101 Firefox/91.0")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	return string(body), nil
}

// extractLinks finds all valid links in HTML
func (s *Service) extractLinks(html, baseURL string) []string {
	var links []string
	seen := make(map[string]bool)

	// Parse base URL for resolving relative links
	base, err := url.Parse(baseURL)
	if err != nil {
		return links
	}

	// Find all href attributes
	matches := hrefPattern.FindAllStringSubmatch(html, -1)
	for _, match := range matches {
		if len(match) < 2 {
			continue
		}

		href := match[1]

		// Skip non-http links
		if strings.HasPrefix(href, "javascript:") || strings.HasPrefix(href, "mailto:") || strings.HasPrefix(href, "#") {
			continue
		}

		// Resolve relative URLs
		absURL := s.resolveURL(base, href)
		if absURL == "" {
			continue
		}

		// Clean and validate
		cleaned := cleanURL(absURL)
		if cleaned != "" && !seen[cleaned] {
			seen[cleaned] = true
			links = append(links, cleaned)
		}
	}

	return links
}

// resolveURL converts relative URLs to absolute
func (s *Service) resolveURL(base *url.URL, href string) string {
	parsed, err := url.Parse(href)
	if err != nil {
		return ""
	}

	// If already absolute, return it
	if parsed.IsAbs() {
		return href
	}

	// Resolve against base
	resolved := base.ResolveReference(parsed)
	return resolved.String()
}

// isSameDomain checks if two URLs are from the same domain
func (s *Service) isSameDomain(url1, url2 string) bool {
	p1, err1 := url.Parse(url1)
	p2, err2 := url.Parse(url2)

	if err1 != nil || err2 != nil {
		return false
	}

	return p1.Host == p2.Host
}

// guessType attempts to classify the target type based on URL
func guessType(url string) string {
	urlLower := strings.ToLower(url)
	
	if strings.Contains(urlLower, "/forum") || strings.Contains(urlLower, "/thread") {
		return "forum"
	}
	if strings.Contains(urlLower, "/market") || strings.Contains(urlLower, "/shop") {
		return "marketplace"
	}
	if strings.Contains(urlLower, "/service") {
		return "service"
	}
	
	return "unknown"
}

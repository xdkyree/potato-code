package crawler

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/kyree/darkweb-intel-pipeline/internal/solver"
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
			rawURL := "http://" + domain
			if !seen[rawURL] {
				seen[rawURL] = true
				targets = append(targets, Target{
					URL:  rawURL,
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

// CrawlSingleURL crawls a single URL and discovers links
func (s *Service) CrawlSingleURL(urlStr string, currentDepth int) (*CrawlResult, error) {
	if s.httpClient == nil {
		return nil, fmt.Errorf("http client not configured")
	}

	var discovered []Target
	seen := make(map[string]bool)

	// Fetch page (now returns body, status code, and error)
	body, statusCode, err := s.fetchPageWithStatus(urlStr)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch page: %w", err)
	}

	// Extract links from HTML
	links := s.extractLinks(body, urlStr)

	// Process each link
	for _, link := range links {
		if seen[link] {
			continue
		}
		seen[link] = true

		// Check if same domain (if configured)
		if s.config.SameDomainOnly {
			if !s.isSameDomain(urlStr, link) {
				continue
			}
		}

		target := Target{
			URL:    link,
			Source: urlStr,
			Type:   guessType(link),
			Depth:  currentDepth + 1,
		}

		discovered = append(discovered, target)
	}

	return &CrawlResult{
		DiscoveredTargets: discovered,
		TotalFound:        len(discovered),
		HTMLContent:       body,       // Include fetched HTML
		StatusCode:        statusCode, // Include status code
	}, nil
}

// fetchWithQueueBypass uses the headless browser solver to bypass access queues
func (s *Service) fetchWithQueueBypass(targetURL, userAgent string) (string, error) {
	proxyAddr := s.config.TorProxyAddr
	if proxyAddr == "" {
		proxyAddr = "socks5://tor:9050" // fallback to Docker service name
	}
	// Call solver to get valid cookies
	cookies, err := solver.GetCookiesViaBrowser(
		targetURL,
		proxyAddr,
		userAgent,
	)
	if err != nil {
		return "", fmt.Errorf("solver failed: %w", err)
	}

	log.Printf("✅ Solver extracted %d cookies for %s", len(cookies), targetURL)

	// Update cookie jar with solved cookies
	parsedURL, err := url.Parse(targetURL)
	if err != nil {
		return "", fmt.Errorf("failed to parse URL: %w", err)
	}

	if s.httpClient.Jar != nil {
		s.httpClient.Jar.SetCookies(parsedURL, cookies)
	} else {
		log.Printf("⚠️  Warning: HTTP client has no cookie jar, cookies not persisted")
	}

	// Retry the request with the new cookies
	req, err := http.NewRequest("GET", targetURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("retry request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read retry response: %w", err)
	}

	bodyStr := string(body)

	// Double-check we actually bypassed the queue
	if solver.IsAccessQueue(bodyStr) {
		return "", fmt.Errorf("still seeing queue after solver - may need manual intervention")
	}

	return bodyStr, nil
}

// fetchPageWithStatus fetches a page via Tor and returns body, status code, and error
func (s *Service) fetchPageWithStatus(url string) (string, int, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return "", 0, err
	}

	userAgent := "Mozilla/5.0 (Windows NT 10.0; rv:91.0) Gecko/20100101 Firefox/91.0"
	req.Header.Set("User-Agent", userAgent)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", resp.StatusCode, err
	}

	bodyStr := string(body)

	// Check for access queue and bypass if detected
	if solver.IsAccessQueue(bodyStr) {
		log.Printf("🛑 Access Queue detected for %s - launching headless solver", url)

		// Use solver to bypass the queue
		bypassedBody, err := s.fetchWithQueueBypass(url, userAgent)
		if err != nil {
			log.Printf("❌ Solver failed for %s: %v", url, err)
			return bodyStr, resp.StatusCode, nil // Return original body on solver failure
		}

		log.Printf("✅ Successfully bypassed queue for %s", url)
		return bypassedBody, 200, nil
	}

	// Return body even for non-200 status codes (let caller decide)
	return bodyStr, resp.StatusCode, nil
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

		// Strip URL fragment - fragments are client-side anchors, never stored in DB
		if idx := strings.IndexByte(absURL, '#'); idx != -1 {
			absURL = absURL[:idx]
		}

		// Clean and validate
		cleaned := cleanURL(absURL)
		if cleaned != "" && !seen[cleaned] {
			// Skip static asset files (css, js, images, fonts, etc.)
			if isAssetURL(cleaned) {
				continue
			}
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

// isAssetURL returns true if the URL points to a static asset we can skip.
// NOTE: Script extensions (.php, .asp, .aspx, .jsp) are intentionally NOT filtered -
// the majority of dark web forums (e.g. Russian hacker boards) run on PHP engines
// and serve all content via script URLs. Skipping them would blind the crawler.
func isAssetURL(u string) bool {
	// Common static extensions to ignore
	assetExts := []string{
		".css", ".js", ".jpg", ".jpeg", ".png", ".gif", ".svg",
		".ico", ".woff", ".woff2", ".ttf", ".eot", ".otf",
		".map", ".pdf", ".zip", ".rar", ".7z", ".tar", ".gz",
		".mp4", ".mp3", ".avi", ".mov",
	}

	parsed, err := url.Parse(u)
	if err != nil {
		return false
	}
	path := strings.ToLower(parsed.Path)

	for _, ext := range assetExts {
		if strings.HasSuffix(path, ext) {
			return true
		}
	}
	return false
}

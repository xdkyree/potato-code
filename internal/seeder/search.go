package seeder

import (
	"bufio"
	"context"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

// LoadEngines reads search engine URL templates from a file.
// Lines starting with '#' and blank lines are ignored.
func LoadEngines(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var engines []string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		engines = append(engines, line)
	}
	return engines, scanner.Err()
}

type Searcher struct {
	client  *http.Client
	engines []string
}

func NewSearcher(client *http.Client, engines []string) *Searcher {
	return &Searcher{client: client, engines: engines}
}

// URLCallback is called for each unique URL found during search
type URLCallback func(url string)

// Search performs a search across all engines for a given keyword
// Calls the callback function immediately for each unique URL found
func (s *Searcher) Search(keyword string, callback URLCallback) {
	foundURLs := make(map[string]bool)
	onionRegex := regexp.MustCompile(`https?://[a-z2-7]{16,56}\.onion`)

	for _, engine := range s.engines {
		// Replace {query} with URL-encoded keyword
		targetURL := strings.Replace(engine, "{query}", url.QueryEscape(keyword), -1)

		log.Printf("Searching: %s", targetURL)

		req, err := http.NewRequest("GET", targetURL, nil)
		if err != nil {
			log.Printf("Failed to create request for %s: %v", targetURL, err)
			continue
		}

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		req = req.WithContext(ctx)

		resp, err := s.client.Do(req)
		if err != nil {
			log.Printf("Failed to fetch %s: %v", targetURL, err)
			cancel()
			continue
		}

		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		cancel()

		if err != nil {
			log.Printf("Failed to read body from %s: %v", targetURL, err)
			continue
		}

		matches := onionRegex.FindAllString(string(body), -1)
		count := 0
		for _, match := range matches {
			if !foundURLs[match] {
				foundURLs[match] = true
				count++
				// Call callback immediately for each new URL
				if callback != nil {
					callback(match)
				}
			}
		}
		log.Printf("Found %d unique links on %s", count, targetURL)
	}
}

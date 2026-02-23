package solver

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

// silenceUnmarshalErrors is a chromedp error-log function that suppresses
// "could not unmarshal event" messages caused by Chrome CDP fields that are
// newer than the cdproto library (e.g. unknown IPAddressSpace / CookiePartitionKey
// values). These are harmless — chromedp skips the event and continues normally.
func silenceUnmarshalErrors(format string, args ...interface{}) {
	msg := fmt.Sprintf(format, args...)
	if strings.Contains(msg, "could not unmarshal event") {
		return
	}
	// log anything else at error level
	fmt.Printf("chromedp ERROR: "+format+"\n", args...)
}

// GetCookiesViaBrowser uses headless Chrome to bypass JavaScript-based access queues
// and returns valid cookies that can be used by the main crawler.
//
// Parameters:
//   - targetURL: The URL to navigate to (e.g., the onion site with the queue)
//   - proxyAddr: SOCKS5 proxy address (e.g., "socks5://127.0.0.1:9050")
//   - userAgent: User agent string to match the main crawler (e.g., Firefox 91)
//
// Returns:
//   - []*http.Cookie: List of cookies extracted from the browser session
//   - error: Any error encountered during the process
func GetCookiesViaBrowser(targetURL, proxyAddr, userAgent string) ([]*http.Cookie, error) {
	// Create context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	// Configure Chrome options
	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.Flag("headless", true),
		chromedp.Flag("no-sandbox", true),
		chromedp.Flag("disable-gpu", true),
		chromedp.Flag("disable-dev-shm-usage", true),
		chromedp.Flag("disable-setuid-sandbox", true),
		chromedp.ProxyServer(proxyAddr),
		chromedp.UserAgent(userAgent),
	)

	// Create allocator context
	allocCtx, allocCancel := chromedp.NewExecAllocator(ctx, opts...)
	defer allocCancel()

	// Create browser context
	browserCtx, browserCancel := chromedp.NewContext(allocCtx,
		chromedp.WithErrorf(silenceUnmarshalErrors),
	)
	defer browserCancel()

	// Navigate and wait for the page to settle
	var pageTitle string
	err := chromedp.Run(browserCtx,
		chromedp.Navigate(targetURL),
		chromedp.ActionFunc(func(ctx context.Context) error {
			return waitForQueueBypass(ctx, &pageTitle)
		}),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to navigate and wait: %w", err)
	}

	// Extract cookies
	cookies, err := extractCookies(browserCtx, targetURL)
	if err != nil {
		return nil, fmt.Errorf("failed to extract cookies: %w", err)
	}

	return cookies, nil
}

// waitForQueueBypass polls the page title until it no longer contains queue-related keywords
func waitForQueueBypass(ctx context.Context, pageTitle *string) error {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("timeout waiting for queue bypass")
		case <-ticker.C:
			// Get current page title
			var title string
			if err := chromedp.Title(&title).Do(ctx); err != nil {
				return fmt.Errorf("failed to get page title: %w", err)
			}

			*pageTitle = title
			titleLower := strings.ToLower(title)

			// Check if we've bypassed the queue
			if !strings.Contains(titleLower, "queue") &&
				!strings.Contains(titleLower, "ddos") &&
				!strings.Contains(titleLower, "wait") &&
				!strings.Contains(titleLower, "checking") {
				// Page has settled, return
				return nil
			}

			// Continue waiting
		}
	}
}

// extractCookies retrieves all cookies from the current browser session
func extractCookies(ctx context.Context, targetURL string) ([]*http.Cookie, error) {
	var chromeCookies []*network.Cookie
	
	err := chromedp.Run(ctx,
		chromedp.ActionFunc(func(ctx context.Context) error {
			var err error
			chromeCookies, err = network.GetCookies().Do(ctx)
			return err
		}),
	)
	if err != nil {
		return nil, err
	}

	// Convert to http.Cookie
	var httpCookies []*http.Cookie
	for _, cc := range chromeCookies {
		cookie := &http.Cookie{
			Name:     cc.Name,
			Value:    cc.Value,
			Path:     cc.Path,
			Domain:   cc.Domain,
			Secure:   cc.Secure,
			HttpOnly: cc.HTTPOnly,
		}

		// Handle expires - cdproto uses TimeSinceEpoch (float64 seconds since epoch)
		if cc.Expires > 0 {
			cookie.Expires = time.Unix(int64(cc.Expires), 0)
		}

		httpCookies = append(httpCookies, cookie)
	}

	return httpCookies, nil
}

// IsAccessQueue checks if the page body contains queue-related content
func IsAccessQueue(body string) bool {
	bodyLower := strings.ToLower(body)
	
	// Check for common queue-related keywords
	queueKeywords := []string{
		"queue",
		"ddos protection",
		"checking your browser",
		"please wait",
		"access queue",
		"cloudflare",
		"just a moment",
	}
	
	for _, keyword := range queueKeywords {
		if strings.Contains(bodyLower, keyword) {
			return true
		}
	}
	
	return false
}

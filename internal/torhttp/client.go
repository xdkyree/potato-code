package torhttp

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/http/cookiejar"
	"time"

	"golang.org/x/net/proxy"
	"golang.org/x/net/publicsuffix"
)

// ClientConfig holds configuration for creating a Tor HTTP client.
type ClientConfig struct {
	SocksHost string
	SocksPort int
	UserAgent string
	Timeout   time.Duration
}

// NewTorHTTPClient creates an HTTP client that routes traffic through Tor via SOCKS5.
// This is the core of Zone A's networking - all requests go through the Tor proxy.
func NewTorHTTPClient(cfg ClientConfig) (*http.Client, error) {
	// Create SOCKS5 dialer for Tor
	socksAddr := fmt.Sprintf("%s:%d", cfg.SocksHost, cfg.SocksPort)

	dialer, err := proxy.SOCKS5("tcp", socksAddr, nil, proxy.Direct)
	if err != nil {
		return nil, fmt.Errorf("failed to create SOCKS5 dialer: %w", err)
	}

	// Type assert to ContextDialer for use with http.Transport
	contextDialer, ok := dialer.(proxy.ContextDialer)
	if !ok {
		return nil, fmt.Errorf("SOCKS5 dialer does not support context")
	}

	// Create custom transport with Tor dialer
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return contextDialer.DialContext(ctx, network, addr)
		},
		// TLS Config: Skip certificate verification for .onion sites
		// Hidden services often use self-signed certificates
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true,
		},
		// Security: disable keep-alives for better anonymity
		DisableKeepAlives: true,
		// Reasonable timeouts to prevent hung connections
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   30 * time.Second,
		ExpectContinueTimeout: 10 * time.Second,
	}

	client := &http.Client{
		Transport: transport,
		Timeout:   cfg.Timeout,
		// Don't follow redirects automatically - let caller decide
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	// Add cookie jar for session management and queue bypass
	jar, err := cookiejar.New(&cookiejar.Options{
		PublicSuffixList: publicsuffix.List,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create cookie jar: %w", err)
	}
	client.Jar = jar

	return client, nil
}

// SetUserAgent is a helper to add a User-Agent header to requests.
// Called before each request in the scraper worker.
func SetUserAgent(req *http.Request, userAgent string) {
	req.Header.Set("User-Agent", userAgent)
}

package screenshot

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"

	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"

	"github.com/kyree/darkweb-intel-pipeline/internal/config"
)

// silenceUnmarshalErrors suppresses benign CDP event decode warnings caused by
// Chrome fields newer than the pinned cdproto version.
func silenceUnmarshalErrors(format string, args ...interface{}) {
	msg := fmt.Sprintf(format, args...)
	if strings.Contains(msg, "could not unmarshal event") {
		return
	}
	fmt.Printf("chromedp ERROR: "+format+"\n", args...)
}

// Service captures full-page screenshots with chromedp.
type Service struct {
	proxyAddr  string
	userAgent  string
	timeout    time.Duration
	renderWait time.Duration
	jpegQ      int64
}

func NewService(proxyAddr, userAgent string, timeout, renderWait time.Duration, jpegQuality int64) *Service {
	if userAgent == "" {
		userAgent = config.DefaultUserAgent
	}
	if timeout <= 0 {
		timeout = 90 * time.Second
	}
	if renderWait <= 0 {
		renderWait = 2 * time.Second
	}
	if jpegQuality <= 0 || jpegQuality > 100 {
		jpegQuality = 80
	}
	return &Service{
		proxyAddr:  proxyAddr,
		userAgent:  userAgent,
		timeout:    timeout,
		renderWait: renderWait,
		jpegQ:      jpegQuality,
	}
}

func (s *Service) CaptureFullPage(parent context.Context, targetURL string) (Result, error) {
	if err := validateURL(targetURL); err != nil {
		return Result{}, err
	}

	ctx, cancel := context.WithTimeout(parent, s.timeout)
	defer cancel()

	// Parse origin so we can mark it as secure, which is required for
	// crypto.subtle to be available on plain-HTTP .onion pages (Chromium does
	// not treat http://*.onion as secure by default, unlike Firefox).
	parsedURL, _ := url.Parse(targetURL)
	origin := parsedURL.Scheme + "://" + parsedURL.Host

	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.Flag("headless", true),
		chromedp.Flag("no-sandbox", true),
		chromedp.Flag("disable-gpu", true),
		chromedp.Flag("disable-dev-shm-usage", true),
		chromedp.Flag("disable-setuid-sandbox", true),
		chromedp.Flag("hide-scrollbars", true),
		chromedp.Flag("unsafely-treat-insecure-origin-as-secure", origin),
		chromedp.UserAgent(s.userAgent),
	)
	if s.proxyAddr != "" {
		opts = append(opts, chromedp.ProxyServer(s.proxyAddr))
	}

	allocCtx, allocCancel := chromedp.NewExecAllocator(ctx, opts...)
	defer allocCancel()

	browserCtx, browserCancel := chromedp.NewContext(allocCtx,
		chromedp.WithErrorf(silenceUnmarshalErrors),
	)
	defer browserCancel()

	var img []byte
	var width uint32
	var height uint32

	err := chromedp.Run(browserCtx,
		chromedp.Navigate(targetURL),
		chromedp.Sleep(s.renderWait),
		chromedp.ActionFunc(func(ctx context.Context) error {
			_, _, contentSize, _, _, _, err := page.GetLayoutMetrics().Do(ctx)
			if err != nil {
				return fmt.Errorf("layout metrics: %w", err)
			}

			captureW := uint32(math.Ceil(contentSize.Width))
			captureH := uint32(math.Ceil(contentSize.Height))
			if captureW < 1280 {
				captureW = 1280
			}
			if captureH < 720 {
				captureH = 720
			}
			if captureH > 30000 {
				captureH = 30000
			}

			clip := &page.Viewport{
				X:      0,
				Y:      0,
				Width:  float64(captureW),
				Height: float64(captureH),
				Scale:  1,
			}

			img, err = page.CaptureScreenshot().
				WithFormat(page.CaptureScreenshotFormatJpeg).
				WithQuality(s.jpegQ).
				WithCaptureBeyondViewport(true).
				WithClip(clip).
				Do(ctx)
			if err != nil {
				return fmt.Errorf("capture screenshot: %w", err)
			}

			width = captureW
			height = captureH
			return nil
		}),
	)
	if err != nil {
		return Result{}, err
	}

	return Result{
		Bytes:  img,
		Format: "jpeg",
		Width:  width,
		Height: height,
	}, nil
}

func IsPermanentError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "invalid url") || strings.Contains(msg, "unsupported url scheme")
}

func validateURL(targetURL string) error {
	u, err := url.Parse(targetURL)
	if err != nil {
		return fmt.Errorf("invalid url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("unsupported url scheme: %s", u.Scheme)
	}
	if u.Host == "" {
		return fmt.Errorf("invalid url: missing host")
	}
	return nil
}

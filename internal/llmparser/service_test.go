package llmparser

import (
	"strings"
	"testing"
)

func TestIsRelevant(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		expected bool
		reason   string
	}{
		{
			name: "DDoS service with pricing and contact",
			text: "We offer powerful DDoS attacks starting from $50/hour. Contact @ddos_master on Telegram for more information. Up to 100 Gbps available 24/7 with guaranteed uptime. Layer 4 and Layer 7 attacks supported. Professional service with customer dashboard.",
			expected: true,
			reason: "Has currency ($50) and contact (@telegram)",
		},
		{
			name: "Bitcoin address present",
			text: "Send payment to: 1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa for access to our premium services. We provide excellent quality and guaranteed delivery. All transactions are processed securely and anonymously. Contact us for bulk discounts and special offers.",
			expected: true,
			reason: "Has valid Bitcoin address",
		},
		{
			name: "Russian pricing with service metrics",
			text: "Мы предлагаем профессиональные DDoS атаки от 5000 рублей за час работы. Мощность до 500 Gbps с гарантией качества. Контакт для заказа: @ddos_rus в Telegram. Работаем круглосуточно, техподдержка 24/7. Принимаем криптовалюту.",
			expected: true,
			reason: "Has service metrics (Gbps) and contact",
		},
		{
			name: "Multiple contacts",
			text: "Contact us through multiple channels for your convenience: telegram @seller for quick response, email vendor@protonmail.com for detailed inquiries, or visit our .onion site for the full catalog. We respond within 24 hours and offer secure escrow services.",
			expected: true,
			reason: "Has multiple contact methods",
		},
		{
			name: "Too short content",
			text: "Hello world",
			expected: false,
			reason: "Content too short (< 200 chars)",
		},
		{
			name: "Long but no signals",
			text: strings.Repeat("This is just general discussion about technology and computers. Nothing related to illegal activities. Just talking about the weather and how everyone is doing today. ", 3),
			expected: false,
			reason: "No signals detected despite length",
		},
		{
			name: "Crypto pricing EUR",
			text: "Premium exploit kit available for €2000 with lifetime updates. Includes RCE, SQLi, and XSS tools with detailed documentation. Payment via Bitcoin or Monero accepted for maximum anonymity. Contact us for demos and custom development options. Trusted by professionals worldwide.",
			expected: true,
			reason: "Has EUR currency",
		},
		{
			name: "Service duration pattern",
			text: "Rental available with flexible pricing: 24 hours for basic package, 7 days for premium package with extended features. Server uptime guaranteed at 99.9% with redundant infrastructure. Professional support included with ticket response times under 2 hours. Multiple data center locations available.",
			expected: true,
			reason: "Has service duration patterns (hours/days)",
		},
		{
			name: "Monero address",
			text: "Send XMR to: 4AdUndXHHZ6cfufTMvppY6JwXNouMBzSkbLYfpAV5Usx3skxNgYeYTRj5UzqtReoS44qo9mtmXCqY45DJ852K5Jv2684Rge for completely anonymous transactions with instant processing. We never log IP addresses or transaction details. All communications are PGP encrypted.",
			expected: true,
			reason: "Has Monero address",
		},
		{
			name: "Multiple URLs",
			text: "Check our mirrors for 24/7 availability and redundancy: http://example.onion for main site, http://backup.onion for secondary access, and http://mirror3.onion for emergency access. All mirrors have the same product catalog with synchronized pricing information and customer support.",
			expected: true,
			reason: "Has multiple URLs",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Capture output
			got := isRelevant(tt.text)
			if got != tt.expected {
				t.Errorf("isRelevant() = %v, want %v\nReason: %s\nText: %s", got, tt.expected, tt.reason, tt.text)
			}
		})
	}
}

func TestExtractText(t *testing.T) {
	tests := []struct {
		name     string
		html     string
		contains []string
		notContains []string
	}{
		{
			name: "Basic HTML extraction",
			html: `<html><body><h1>Title</h1><p>Content here</p></body></html>`,
			contains: []string{"Title", "Content here"},
			notContains: []string{"<html>", "<body>", "<h1>", "<p>"},
		},
		{
			name: "Remove script tags",
			html: `<html><body><p>Text</p><script>alert('bad')</script><p>More</p></body></html>`,
			contains: []string{"Text", "More"},
			notContains: []string{"alert", "bad", "script"},
		},
		{
			name: "Remove style tags",
			html: `<html><head><style>body{color:red}</style></head><body>Content</body></html>`,
			contains: []string{"Content"},
			notContains: []string{"color", "red", "style"},
		},
		{
			name: "Preserve special characters",
			html: `<html><body>Price: $100/hour @telegram</body></html>`,
			contains: []string{"$100", "@telegram"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ExtractText(tt.html)
			
			for _, s := range tt.contains {
				if !strings.Contains(got, s) {
					t.Errorf("ExtractText() missing expected string %q\nGot: %s", s, got)
				}
			}
			
			for _, s := range tt.notContains {
				if strings.Contains(got, s) {
					t.Errorf("ExtractText() contains unexpected string %q\nGot: %s", s, got)
				}
			}
		})
	}
}

func TestExtractJSON(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "JSON in markdown code block",
			input:    "```json\n{\"key\": \"value\"}\n```",
			expected: "{\"key\": \"value\"}",
		},
		{
			name:     "Plain JSON object",
			input:    "Here is the result: {\"key\": \"value\"}",
			expected: "{\"key\": \"value\"}",
		},
		{
			name:     "JSON with surrounding text",
			input:    "Some text before {\"key\": \"value\"} some text after",
			expected: "{\"key\": \"value\"}",
		},
		{
			name:     "Nested JSON",
			input:    "{\"outer\": {\"inner\": \"value\"}}",
			expected: "{\"outer\": {\"inner\": \"value\"}}",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractJSON(tt.input)
			// Normalize whitespace for comparison
			gotNorm := strings.Join(strings.Fields(got), " ")
			expectedNorm := strings.Join(strings.Fields(tt.expected), " ")
			
			if gotNorm != expectedNorm {
				t.Errorf("extractJSON() = %q, want %q", got, tt.expected)
			}
		})
	}
}

func BenchmarkIsRelevant(b *testing.B) {
	text := "We offer powerful DDoS attacks starting from $50/hour with guaranteed uptime and professional support. Contact @ddos_master on Telegram for quick response. Bitcoin payments accepted: 1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa or Monero for maximum privacy. Up to 100 Gbps bandwidth available for 24 hours continuous attacks."
	
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		isRelevant(text)
	}
}

func BenchmarkExtractText(b *testing.B) {
	html := `<html><body><h1>Professional DDoS Service</h1><p>We offer high-quality attacks from $50/hour with the following features:</p><ul><li>100 Gbps power</li><li>24/7 support</li><li>Multiple attack vectors</li></ul><p>Contact @seller on Telegram</p></body></html>`
	
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ExtractText(html)
	}
}

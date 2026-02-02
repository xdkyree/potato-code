package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/llmparser"
)

// ComparePrompts tests the same content with different prompt versions
func main() {
	ollamaURL := os.Getenv("OLLAMA_URL")
	if ollamaURL == "" {
		ollamaURL = "http://localhost:11434"
	}

	model := os.Getenv("OLLAMA_MODEL")
	if model == "" {
		model = "qwen2.5:0.5b"
	}

	fmt.Printf("=== Prompt Comparison Test ===\n")
	fmt.Printf("Ollama: %s | Model: %s\n\n", ollamaURL, model)

	// Test case
	testHTML := `
		<html>
		<body>
			<div class="post">
				<h2>Professional DDoS Services - High Quality</h2>
				<p>Posted by: DDoS_King</p>
				<div class="content">
					<p>We offer professional DDoS attack services with the following features:</p>
					<ul>
						<li>Layer 4 and Layer 7 attacks</li>
						<li>Power up to 500 Gbps</li>
						<li>Duration: 1 hour to 30 days</li>
						<li>24/7 customer support</li>
					</ul>
					<h3>Pricing:</h3>
					<table>
						<tr><td>1 hour</td><td>$50</td></tr>
						<tr><td>24 hours</td><td>$300</td></tr>
						<tr><td>7 days</td><td>$1500</td></tr>
					</table>
					<p><strong>Payment:</strong> Bitcoin, Monero, USDT accepted</p>
					<p><strong>Contact:</strong> Telegram @ddos_king or email king@protonmail.com</p>
					<p>We guarantee uptime and provide real-time attack statistics dashboard.</p>
				</div>
			</div>
		</body>
		</html>
	`

	versions := []string{"v1_original", "v2_detailed", "v3_structured", "v4_concise"}

	results := make(map[string]*PromptResult)

	for _, version := range versions {
		fmt.Printf("\n" + "="*60 + "\n")
		fmt.Printf("Testing: %s\n", version)
		fmt.Printf("="*60 + "\n")

		service := llmparser.NewService(ollamaURL, model)
		if err := service.SetPromptVersion(version); err != nil {
			fmt.Printf("❌ Error setting prompt: %v\n", err)
			continue
		}

		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		start := time.Now()
		
		findings, err := service.ParseBatch(ctx, "http://test.onion/ddos", testHTML, "")
		duration := time.Since(start)
		cancel()

		var result *llmparser.LLMExtracted
		if err == nil && len(findings) > 0 {
			result = findings[0]
		}

		promptResult := &PromptResult{
			Version:  version,
			Duration: duration,
			Error:    err,
			Result:   result,
		}

		results[version] = promptResult

		if err != nil || len(findings) == 0 {
			if err != nil {
				fmt.Printf("\n❌ Failed: %v\n", err)
			} else {
				fmt.Printf("\n❌ Failed: No findings extracted\n")
			}
			fmt.Printf("⏱️  Duration: %v\n", duration)
		} else {
			fmt.Printf("\n✅ Success\n")
			fmt.Printf("⏱️  Duration: %v\n", duration)
			fmt.Printf("\n📊 Extracted Data:\n")
			printResult(result)
		}
	}

	// Summary comparison
	fmt.Printf("\n\n" + "="*60 + "\n")
	fmt.Printf("COMPARISON SUMMARY\n")
	fmt.Printf("="*60 + "\n\n")

	for _, version := range versions {
		r := results[version]
		fmt.Printf("%-15s | Duration: %-8v | ", version, r.Duration.Round(time.Millisecond))
		
		if r.Error != nil {
			fmt.Printf("❌ Error\n")
		} else {
			fmt.Printf("✅ Success\n")
			if r.Result != nil {
				fmt.Printf("                  Title: %s\n", truncate(r.Result.ThreadTitle, 40))
				fmt.Printf("                  Tags: %v\n", r.Result.Tags)
				fmt.Printf("                  Threat: %s\n", r.Result.ThreatLevel)
				fmt.Printf("                  Contacts: %d found\n", len(r.Result.Contacts))
			}
		}
		fmt.Println()
	}

	fmt.Println("\n💡 Recommendation:")
	fastest := findFastest(results)
	if fastest != "" {
		fmt.Printf("   Fastest successful: %s (%v)\n", fastest, results[fastest].Duration.Round(time.Millisecond))
	}
}

type PromptResult struct {
	Version  string
	Duration time.Duration
	Error    error
	Result   *llmparser.LLMExtracted
}

func printResult(r *llmparser.LLMExtracted) {
	data := map[string]interface{}{
		"thread_title": r.ThreadTitle,
		"author":       r.Author,
		"contacts":     r.Contacts,
		"pricing":      r.Pricing,
		"content":      r.Content,
		"threat_level": r.ThreatLevel,
		"tags":         r.Tags,
	}
	
	b, _ := json.MarshalIndent(data, "   ", "  ")
	fmt.Printf("   %s\n", string(b))
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

func findFastest(results map[string]*PromptResult) string {
	var fastest string
	var minDuration time.Duration

	for version, result := range results {
		if result.Error == nil && result.Result != nil {
			if fastest == "" || result.Duration < minDuration {
				fastest = version
				minDuration = result.Duration
			}
		}
	}

	return fastest
}

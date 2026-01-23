package main

import (
	"fmt"
	"strings"

	"github.com/kyree/darkweb-intel-pipeline/internal/llmparser"
)

func main() {
	fmt.Println("=== HTML-to-Markdown Conversion and Chunking Test ===\n")

	// Sample dark web forum HTML (simulated)
	sampleHTML := `
<!DOCTYPE html>
<html>
<head>
	<title>DDoS Services - Professional Attacks</title>
	<script>analytics.track();</script>
	<style>body { background: #000; }</style>
</head>
<body>
	<h1>DDoS Services - Professional Attacks</h1>
	<img src="logo.png" alt="Logo" />
	
	<div class="post">
		<h2>Original Post by @CyberWarrior</h2>
		<p>We offer professional DDoS services for hire. Our infrastructure includes:</p>
		<ul>
			<li>Layer 4 and Layer 7 attacks</li>
			<li>Up to 500 Gbps capacity</li>
			<li>Bypass Cloudflare, AWS Shield</li>
			<li>24/7 support via Telegram</li>
		</ul>
		
		<h3>Pricing</h3>
		<table>
			<tr><td>1 hour</td><td>$50 BTC</td></tr>
			<tr><td>1 day</td><td>$200 BTC</td></tr>
			<tr><td>1 week</td><td>$800 BTC</td></tr>
		</table>
		
		<p><strong>Contact:</strong> Telegram @ddos_master or email: service@onionmail.onion</p>
		<p>Payment in Bitcoin only: bc1qxy2kgdygjrsqtzq2n0yrf2493p83kkfjhx0wlh</p>
	</div>
	
	<hr>
	
	<div class="post">
		<h2>Reply by @TrustMe</h2>
		<p>I used this service last month. Very professional and effective. Took down my competitor's site for 3 days straight. Highly recommend! 5/5 stars.</p>
	</div>
	
	<hr>
	
	<div class="post">
		<h2>Reply by @Skeptical</h2>
		<p>Anyone verified this? Seems too good to be true. What's the proof?</p>
	</div>
	
	<div class="post">
		<h2>Reply by @CyberWarrior</h2>
		<p>@Skeptical - We can provide demo attack for verification. Contact us on Telegram and we'll arrange it. We've been in business since 2020.</p>
		<img src="proof.png" alt="Attack statistics showing 500Gbps" />
	</div>
	
	<script>loadMorePosts();</script>
</body>
</html>
`

	// Test 1: HTML to Markdown Conversion
	fmt.Println("Test 1: HTML to Markdown Conversion")
	fmt.Println("=" + strings.Repeat("=", 50))
	
	markdown, err := llmparser.ConvertHTMLToMarkdown(sampleHTML)
	if err != nil {
		fmt.Printf("Error converting HTML: %v\n", err)
		return
	}
	
	fmt.Printf("Original HTML length: %d chars\n", len(sampleHTML))
	fmt.Printf("Markdown length: %d chars\n", len(markdown))
	fmt.Printf("Reduction: %.1f%%\n\n", (1.0-float64(len(markdown))/float64(len(sampleHTML)))*100)
	
	fmt.Println("Converted Markdown:")
	fmt.Println(strings.Repeat("-", 60))
	fmt.Println(markdown)
	fmt.Println(strings.Repeat("-", 60))
	fmt.Println()

	// Test 2: Context-Aware Chunking
	fmt.Println("Test 2: Context-Aware Chunking")
	fmt.Println("=" + strings.Repeat("=", 50))
	
	// Create a longer text for chunking demonstration
	longMarkdown := markdown
	for i := 0; i < 3; i++ {
		longMarkdown += "\n\n---\n\n" + markdown
	}
	
	chunks := llmparser.ChunkMarkdown(longMarkdown, "DDoS Services - Professional Attacks", 1700)
	
	fmt.Printf("Total chunks created: %d\n", len(chunks))
	fmt.Println()
	
	for i, chunk := range chunks {
		fmt.Printf("Chunk %d:\n", i+1)
		fmt.Printf("  Index: %d\n", chunk.Index)
		fmt.Printf("  Total Chunks: %d\n", chunk.TotalChunks)
		fmt.Printf("  Context: %s\n", chunk.Context)
		fmt.Printf("  Length: %d chars\n", len(chunk.Text))
		fmt.Printf("  Preview: %s...\n", chunk.Text[:min(100, len(chunk.Text))])
		fmt.Println()
	}

	// Test 3: Context Injection
	fmt.Println("Test 3: Context Injection (Formatted for LLM)")
	fmt.Println("=" + strings.Repeat("=", 50))
	
	if len(chunks) > 0 {
		formatted := llmparser.FormatChunkWithContext(chunks[0])
		fmt.Println("First chunk with context header:")
		fmt.Println(strings.Repeat("-", 60))
		fmt.Println(formatted[:min(500, len(formatted))])
		if len(formatted) > 500 {
			fmt.Println("...")
		}
		fmt.Println(strings.Repeat("-", 60))
	}

	// Test 4: Small content (no chunking needed)
	fmt.Println("\nTest 4: Small Content (Single Chunk)")
	fmt.Println("=" + strings.Repeat("=", 50))
	
	smallContent := "# Quick Question\n\nDoes anyone know reliable DDoS services? Need for testing."
	smallChunks := llmparser.ChunkMarkdown(smallContent, "Quick Question", 1700)
	
	fmt.Printf("Small content length: %d chars\n", len(smallContent))
	fmt.Printf("Number of chunks: %d\n", len(smallChunks))
	fmt.Printf("Chunk content:\n%s\n", llmparser.FormatChunkWithContext(smallChunks[0]))

	fmt.Println("\n=== Test Complete ===")
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

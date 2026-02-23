package llmparser

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestGate2QuickClassify tests the quick-classification LLM call (Gate 2) against
// real content loaded from testdata/.
//
// Usage:
//   1. Paste threat content into     internal/llmparser/testdata/threat.md
//   2. Paste non-threat content into internal/llmparser/testdata/not_threat.md
//   3. Run:  go test ./internal/llmparser/ -run TestGate2QuickClassify -v
//
// Requires Ollama to be reachable. Set OLLAMA_URL to override (default: http://localhost:11434).
// Set OLLAMA_MODEL to override the model (default: llama3.2:3b).
func TestGate2QuickClassify(t *testing.T) {
	ollamaURL := os.Getenv("OLLAMA_URL")
	if ollamaURL == "" {
		ollamaURL = "http://localhost:11434"
	}
	model := os.Getenv("OLLAMA_MODEL")
	if model == "" {
		model = "llama3.2:3b"
	}

	svc := NewOllamaService(ollamaURL, model)

	// Verify Ollama is reachable before running tests, skip gracefully if not.
	pingCtx, pingCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer pingCancel()
	if err := svc.CheckHealth(pingCtx); err != nil {
		t.Skipf("Ollama not reachable at %s (%v) – skipping Gate 2 tests", ollamaURL, err)
	}

	t.Logf("Ollama URL:   %s", ollamaURL)
	t.Logf("Ollama model: %s", model)

	cases := []struct {
		name        string
		file        string
		wantThreat  bool
	}{
		{
			name:       "threat content should be classified as THREAT",
			file:       "testdata/threat.md",
			wantThreat: true,
		},
		{
			name:       "non-threat content should NOT be classified as THREAT",
			file:       "testdata/not_threat.md",
			wantThreat: false,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			raw, err := os.ReadFile(tc.file)
			if err != nil {
				t.Fatalf("failed to read %s: %v", tc.file, err)
			}

			content := string(raw)
			if len(content) < 20 {
				t.Skipf("%s looks like a placeholder – paste real content first", tc.file)
			}

			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()

			isThreat, err := svc.quickClassifyContent(ctx, content)
			if err != nil {
				t.Fatalf("quickClassifyContent error: %v", err)
			}

			t.Logf("isThreat = %v (want %v)", isThreat, tc.wantThreat)

			if isThreat != tc.wantThreat {
				t.Errorf("Gate 2 misclassified: got isThreat=%v, want %v", isThreat, tc.wantThreat)
			}
		})
	}
}

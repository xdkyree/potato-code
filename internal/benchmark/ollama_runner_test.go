package benchmark

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExecuteWrapsPromptWithStrictJSONContract(t *testing.T) {
	t.Parallel()

	var seenPrompt string
	var seenOptions map[string]interface{}

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/generate":
			var req struct {
				Model   string                 `json:"model"`
				Prompt  string                 `json:"prompt"`
				Options map[string]interface{} `json:"options"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("decode request: %v", err)
			}
			seenPrompt = req.Prompt
			seenOptions = req.Options
			_ = json.NewEncoder(w).Encode(map[string]string{
				"response": `{"relevant":true,"category":"DDoS","verified_title":"demo"}`,
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	r := NewOllamaRunner(ts.URL)
	out, err := r.Execute(context.Background(), RunInput{
		Model:               "gemma4:e2b",
		Prompt:              "sample body",
		Temperature:         0.1,
		TopP:                1.0,
		Seed:                42,
		TimeoutSeconds:      10,
		MaxMalformedRetries: 1,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if !strings.Contains(seenPrompt, "Return only a valid JSON object") {
		t.Fatalf("expected strict JSON instructions in prompt, got %q", seenPrompt)
	}
	if !strings.Contains(seenPrompt, "sample body") {
		t.Fatalf("expected original content embedded in prompt, got %q", seenPrompt)
	}
	if got, ok := seenOptions["num_predict"].(float64); !ok || got <= 0 {
		t.Fatalf("expected positive num_predict cap, got %#v", seenOptions["num_predict"])
	}
	if !out.Relevant || out.Category != "DDoS" {
		t.Fatalf("unexpected parsed output: %+v", out)
	}
}

func TestParseModelResponseAcceptsStringBoolean(t *testing.T) {
	t.Parallel()

	parsed, malformed := parseModelResponse(`{"relevant":"true","category":"Leak"}`)
	if malformed {
		t.Fatal("expected parse success for string boolean")
	}
	if !parsed.Relevant {
		t.Fatal("expected relevant=true")
	}
	if parsed.Category != "Leak" {
		t.Fatalf("expected category Leak, got %q", parsed.Category)
	}
}

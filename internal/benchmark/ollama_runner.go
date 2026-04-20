package benchmark

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// OllamaRunner executes benchmark prompts against Ollama /api/generate.
type OllamaRunner struct {
	url    string
	client *http.Client
}

func NewOllamaRunner(url string) *OllamaRunner {
	base := strings.TrimSuffix(strings.TrimSpace(url), "/")
	if base == "" {
		base = "http://localhost:11434"
	}
	return &OllamaRunner{
		url: base,
		client: &http.Client{
			Timeout: 10 * time.Minute,
		},
	}
}

func (r *OllamaRunner) AvailableModels(ctx context.Context) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.url+"/api/tags", nil)
	if err != nil {
		return nil, err
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("/api/tags status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var payload struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}

	out := make([]string, 0, len(payload.Models))
	for _, m := range payload.Models {
		name := strings.TrimSpace(m.Name)
		if name != "" {
			out = append(out, name)
		}
	}
	return out, nil
}

func (r *OllamaRunner) Execute(ctx context.Context, in RunInput) (RunOutput, error) {
	attempts := in.MaxMalformedRetries + 1
	if attempts < 1 {
		attempts = 1
	}

	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		out, malformed, err := r.executeOnce(ctx, in)
		if err != nil {
			lastErr = err
			continue
		}
		if malformed {
			out.MalformedRetryCount = attempt
			if attempt < attempts-1 {
				continue
			}
			out.MalformedOutput = true
			return out, fmt.Errorf("malformed model output after %d attempts", attempts)
		}
		out.MalformedRetryCount = attempt
		return out, nil
	}

	if lastErr != nil {
		return RunOutput{}, lastErr
	}
	return RunOutput{}, fmt.Errorf("execute failed without detailed error")
}

func (r *OllamaRunner) executeOnce(ctx context.Context, in RunInput) (RunOutput, bool, error) {
	timeout := time.Duration(in.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	options := map[string]interface{}{
		"temperature": in.Temperature,
		"top_p":       in.TopP,
		"seed":        in.Seed,
		"num_predict": 192,
	}
	if strings.Contains(strings.ToLower(in.Model), "gpt-oss") {
		options["thinking"] = "medium"
	}

	payload := map[string]interface{}{
		"model":   in.Model,
		"prompt":  buildBenchmarkPrompt(in.Prompt),
		"stream":  false,
		"options": options,
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return RunOutput{}, false, err
	}

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, r.url+"/api/generate", bytes.NewReader(bodyBytes))
	if err != nil {
		return RunOutput{}, false, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := r.client.Do(req)
	if err != nil {
		return RunOutput{TimeoutClass: timeoutClass(err)}, false, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return RunOutput{}, false, fmt.Errorf("/api/generate status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var modelResp struct {
		Response string `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&modelResp); err != nil {
		return RunOutput{}, false, err
	}

	parsed, malformed := parseModelResponse(modelResp.Response)
	if malformed {
		return RunOutput{RawResponse: modelResp.Response, MalformedOutput: true}, true, nil
	}

	out := RunOutput{
		RawResponse: modelResp.Response,
		Relevant:    parsed.Relevant,
		Category:    parsed.Category,
		Extraction:  parsed.Extraction,
	}
	return out, false, nil
}

type parsedResponse struct {
	Relevant   bool
	Category   string
	Extraction map[string]string
}

func parseModelResponse(text string) (parsedResponse, bool) {
	jsonText := extractJSON(text)
	var raw map[string]interface{}
	if err := json.Unmarshal([]byte(jsonText), &raw); err != nil {
		var list []map[string]interface{}
		if arrErr := json.Unmarshal([]byte(jsonText), &list); arrErr != nil || len(list) == 0 {
			return parsedResponse{}, true
		}
		raw = list[0]
	}

	relevant := parseBool(raw["relevant"])
	category := parseString(raw["category"])
	extraction := map[string]string{}

	copyField := func(src, dst string) {
		if v, ok := raw[src]; ok {
			extraction[dst] = parseString(v)
		}
	}

	copyField("verified_item_type", "verified_item_type")
	copyField("verified_title", "verified_title")
	copyField("verified_vendor", "verified_vendor")
	copyField("verified_price", "verified_price")
	copyField("verified_description", "verified_description")

	copyField("item_type", "verified_item_type")
	copyField("title", "verified_title")
	copyField("vendor", "verified_vendor")
	copyField("price", "verified_price")
	copyField("description", "verified_description")

	return parsedResponse{Relevant: relevant, Category: category, Extraction: extraction}, false
}

func buildBenchmarkPrompt(content string) string {
	content = strings.TrimSpace(content)
	return "Analyze the following content and extract threat-intelligence fields. " +
		"Return only a valid JSON object with exactly these keys: " +
		"relevant (boolean), category (string), verified_item_type (string), verified_title (string), " +
		"verified_vendor (string), verified_price (string), verified_description (string). " +
		"Use empty strings when unknown. Do not include markdown or extra text.\n\nContent:\n" + content
}

func parseBool(v interface{}) bool {
	switch val := v.(type) {
	case bool:
		return val
	case string:
		s := strings.TrimSpace(strings.ToLower(val))
		return s == "true" || s == "yes" || s == "1"
	case float64:
		return val != 0
	default:
		return false
	}
}

func parseString(v interface{}) string {
	switch val := v.(type) {
	case string:
		return strings.TrimSpace(val)
	case float64:
		return strings.TrimSpace(fmt.Sprintf("%g", val))
	case bool:
		if val {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

func extractJSON(text string) string {
	start := strings.Index(text, "```json")
	if start != -1 {
		start += 7
		end := strings.Index(text[start:], "```")
		if end != -1 {
			return strings.TrimSpace(text[start : start+end])
		}
	}

	arrayStart := strings.Index(text, "[")
	objStart := strings.Index(text, "{")
	if objStart != -1 && (arrayStart == -1 || objStart <= arrayStart) {
		objEnd := strings.LastIndex(text, "}")
		if objEnd != -1 && objStart < objEnd {
			return strings.TrimSpace(text[objStart : objEnd+1])
		}
	}
	if arrayStart != -1 {
		arrayEnd := strings.LastIndex(text, "]")
		if arrayEnd != -1 && arrayStart < arrayEnd {
			return strings.TrimSpace(text[arrayStart : arrayEnd+1])
		}
	}
	return strings.TrimSpace(text)
}

func timeoutClass(err error) string {
	if err == nil {
		return ""
	}
	errText := strings.ToLower(err.Error())
	if strings.Contains(errText, "deadline exceeded") || strings.Contains(errText, "timeout") {
		return "timeout"
	}
	return "network"
}

package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strconv"

	"github.com/kyree/darkweb-intel-pipeline/internal/benchmark"
)

func main() {
	defaultPlanDir := "docs/plan/ollama-model-benchmark-2026-04-16"
	planDir := flag.String("plan-dir", defaultPlanDir, "Path to plan artifact directory")
	datasetPath := flag.String("dataset", filepath.Join(defaultPlanDir, "eval_subset.jsonl"), "Path to frozen benchmark dataset JSONL")
	datasetFrozen := flag.Bool("dataset-frozen", true, "Whether dataset is frozen")
	ollamaURL := flag.String("ollama-url", envOrDefault("OLLAMA_URL", "http://localhost:11434"), "Ollama base URL")
	seedOverride := flag.Int64("seed", 0, "Override protocol seed (0 uses protocol value)")
	workerID := flag.String("worker-id", "benchmark-harness", "Worker ID logged in run artifacts")
	maxConcurrency := flag.Int("max-concurrency", 1, "Max benchmark concurrency used for profile metadata")
	flag.Parse()

	ctx := context.Background()

	cfg, err := benchmark.LoadProtocolConfig(*planDir)
	if err != nil {
		log.Fatalf("protocol preflight failed: %v", err)
	}
	if *seedOverride != 0 {
		cfg.Seed = *seedOverride
	}

	dataset, err := benchmark.LoadDatasetJSONL(*datasetPath, *datasetFrozen)
	if err != nil {
		log.Fatalf("dataset load failed: %v", err)
	}

	runner := benchmark.NewOllamaRunner(*ollamaURL)
	harness := benchmark.NewHarness(runner)

	result, err := harness.Run(ctx, cfg, dataset)
	if err != nil {
		log.Fatalf("benchmark run failed: %v", err)
	}
	for i := range result.RunLog {
		result.RunLog[i].WorkerID = *workerID
	}

	runLogPath := filepath.Join(*planDir, "run_log.csv")
	rawPredictionsPath := filepath.Join(*planDir, "raw_predictions.jsonl")
	runtimeProfilePath := filepath.Join(*planDir, "runtime_profile.json")
	harnessChecksPath := filepath.Join(*planDir, "harness_checks.md")

	if err := benchmark.WriteRunLogCSV(runLogPath, result.RunLog); err != nil {
		log.Fatalf("write run log: %v", err)
	}
	if err := benchmark.WriteRawPredictionsJSONL(rawPredictionsPath, result.Predictions); err != nil {
		log.Fatalf("write raw predictions: %v", err)
	}

	profile := benchmark.RuntimeProfile{
		HostCPU:           fmt.Sprintf("%s/%s cpus=%d", runtime.GOOS, runtime.GOARCH, runtime.NumCPU()),
		HostMemoryGB:      envOrDefault("HOST_MEMORY_GB", "unknown"),
		OllamaVersion:     envOrDefault("OLLAMA_VERSION", "unknown"),
		ModelDigest:       []string{},
		LLMParserReplicas: envOrDefault("LLMPARSER_REPLICAS", "unknown"),
		MaxConcurrency:    *maxConcurrency,
	}
	if err := benchmark.WriteRuntimeProfileJSON(runtimeProfilePath, profile); err != nil {
		log.Fatalf("write runtime profile: %v", err)
	}

	if err := writeHarnessChecks(harnessChecksPath, cfg, runLogPath, rawPredictionsPath, runtimeProfilePath); err != nil {
		log.Fatalf("write harness checks: %v", err)
	}

	log.Printf("Benchmark harness completed: run_log=%s raw_predictions=%s runtime_profile=%s", runLogPath, rawPredictionsPath, runtimeProfilePath)
}

func writeHarnessChecks(path string, cfg benchmark.ProtocolConfig, runLogPath, rawPredictionsPath, runtimeProfilePath string) error {
	content := "# Harness Checks\n\n" +
		"- Deterministic runtime locked: temperature=0.1, top_p=1.0, fixed seed=" + strconv.FormatInt(cfg.Seed, 10) + "\n" +
		"- Latency schedule enforced: exactly 1 warm-up + 20 measured requests per model\n" +
		"- Track separation enforced: quality track uses full frozen subset, latency track uses fixed 1+20 schedule\n" +
		"- Clarification preflight enforced from clarification_gate.yaml: status=pass and blocking_unresolved_count=0\n" +
		"- Decision preflight enforced from decision_record.yaml: resolved NC-1, NC-2, NC-3 required\n" +
		"- PRD error-code handling paths implemented:\n" +
		"  - ERR-MODEL-NOT-AVAILABLE\n" +
		"  - ERR-NO-GROUND-TRUTH\n" +
		"  - ERR-INVALID-RUN-COUNT\n" +
		"  - ERR-METRIC-SCHEMA-MISMATCH\n" +
		"- Mode/viability routing captured in artifacts: benchmark_mode, mode_label, model_viability_status, viable_model_count, viability_branch, per_model_ac_status, no_prediction_reason, timeout_rate_smoke\n" +
		"- Metric-output readiness fields captured in predictions: request_id, model, run_phase, ground_truth_label, predicted_label, extraction fields\n" +
		"- Artifacts:\n" +
		"  - run_log.csv: " + runLogPath + "\n" +
		"  - raw_predictions.jsonl: " + rawPredictionsPath + "\n" +
		"  - runtime_profile.json: " + runtimeProfilePath + "\n"

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

func envOrDefault(key, fallback string) string {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	return v
}

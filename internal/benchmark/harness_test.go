package benchmark

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeRunner struct {
	models   []string
	calls    []RunInput
	response RunOutput
	err      error
}

func (f *fakeRunner) AvailableModels(_ context.Context) ([]string, error) {
	return f.models, nil
}

func (f *fakeRunner) Execute(_ context.Context, in RunInput) (RunOutput, error) {
	f.calls = append(f.calls, in)
	if f.err != nil {
		return RunOutput{}, f.err
	}
	if f.response.Extraction == nil {
		f.response.Extraction = map[string]string{}
	}
	return f.response, nil
}

func TestValidateExtractionSchemaRejectsUnsupportedFields(t *testing.T) {
	err := ValidateExtractionSchema([]string{"verified_title", "verified_target"})
	var benchErr *BenchmarkError
	if !errors.As(err, &benchErr) {
		t.Fatalf("expected BenchmarkError, got %v", err)
	}
	if benchErr.Code != ErrMetricSchemaMismatch {
		t.Fatalf("expected %s, got %s", ErrMetricSchemaMismatch, benchErr.Code)
	}
}

func TestValidateRunCountsRequiresOneWarmupTwentyMeasured(t *testing.T) {
	cfg := ProtocolConfig{WarmupCountPerModel: 2, MeasuredCountPerModel: 20}
	err := ValidateRunCounts(cfg)
	var benchErr *BenchmarkError
	if !errors.As(err, &benchErr) {
		t.Fatalf("expected BenchmarkError, got %v", err)
	}
	if benchErr.Code != ErrInvalidRunCount {
		t.Fatalf("expected %s, got %s", ErrInvalidRunCount, benchErr.Code)
	}
}

func TestBuildLatencyScheduleSeparatesWarmupAndMeasured(t *testing.T) {
	models := []string{"gemma4:e2b", "gemma4:e4b", "gpt-oss:20b"}
	requests := make([]BenchmarkRequest, 21)
	for i := range requests {
		requests[i] = BenchmarkRequest{RequestID: fmt.Sprintf("r-%02d", i+1), Prompt: "Return JSON"}
	}

	schedule, err := BuildLatencySchedule(models, requests, 1, 20, 42)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(schedule) != 63 {
		t.Fatalf("expected 63 entries, got %d", len(schedule))
	}

	warmups := map[string]int{}
	measured := map[string]int{}
	for _, entry := range schedule {
		if entry.Track != TrackLatency {
			t.Fatalf("expected latency track, got %s", entry.Track)
		}
		switch entry.Phase {
		case PhaseWarmup:
			warmups[entry.Model]++
		case PhaseMeasured:
			measured[entry.Model]++
		default:
			t.Fatalf("unexpected phase: %s", entry.Phase)
		}
	}
	for _, model := range models {
		if warmups[model] != 1 {
			t.Fatalf("expected 1 warmup for %s, got %d", model, warmups[model])
		}
		if measured[model] != 20 {
			t.Fatalf("expected 20 measured for %s, got %d", model, measured[model])
		}
	}
}

func TestBuildLatencyScheduleIsDeterministicBySeed(t *testing.T) {
	models := []string{"gemma4:e2b", "gemma4:e4b", "gpt-oss:20b"}
	requests := make([]BenchmarkRequest, 21)
	for i := range requests {
		requests[i] = BenchmarkRequest{RequestID: fmt.Sprintf("r-%02d", i+1), Prompt: "Return JSON"}
	}

	a, err := BuildLatencySchedule(models, requests, 1, 20, 7)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	b, err := BuildLatencySchedule(models, requests, 1, 20, 7)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(a) != len(b) {
		t.Fatalf("expected same schedule length, got %d vs %d", len(a), len(b))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("expected deterministic schedule, mismatch at %d", i)
		}
	}
}

func TestPreflightFailsWithModelNotAvailableErrorCode(t *testing.T) {
	runner := &fakeRunner{models: []string{"gemma4:e2b", "gemma4:e4b"}}
	err := EnsureModelsAvailable(context.Background(), runner, []string{"gemma4:e2b", "gemma4:e4b", "gpt-oss:20b"})
	var benchErr *BenchmarkError
	if !errors.As(err, &benchErr) {
		t.Fatalf("expected BenchmarkError, got %v", err)
	}
	if benchErr.Code != ErrModelNotAvailable {
		t.Fatalf("expected %s, got %s", ErrModelNotAvailable, benchErr.Code)
	}
}

func TestRequireGroundTruthFrozenReturnsNoGroundTruthErrorCode(t *testing.T) {
	err := RequireGroundTruthFrozen(BenchmarkDataset{Frozen: false, Requests: []BenchmarkRequest{{RequestID: "r-1"}}})
	var benchErr *BenchmarkError
	if !errors.As(err, &benchErr) {
		t.Fatalf("expected BenchmarkError, got %v", err)
	}
	if benchErr.Code != ErrNoGroundTruth {
		t.Fatalf("expected %s, got %s", ErrNoGroundTruth, benchErr.Code)
	}
}

func TestRunHarnessCapturesPredictionFieldsForMetrics(t *testing.T) {
	dataset := BenchmarkDataset{
		Frozen: true,
		Requests: []BenchmarkRequest{
			{
				RequestID:        "req-1",
				Prompt:           "Return JSON",
				GroundTruthLabel: 1,
			},
		},
	}
	cfg := ProtocolConfig{
		Models:                []string{"gemma4:e2b", "gemma4:e4b", "gpt-oss:20b"},
		Temperature:           0.1,
		TopP:                  1.0,
		Seed:                  123,
		WarmupCountPerModel:   1,
		MeasuredCountPerModel: 20,
		SupportedFields: []string{
			"verified_item_type",
			"verified_title",
			"verified_vendor",
			"verified_price",
			"verified_description",
		},
	}
	runner := &fakeRunner{
		models: cfg.Models,
		response: RunOutput{
			Relevant:   true,
			Category:   "Threat",
			Extraction: map[string]string{"verified_title": "sample listing"},
		},
	}

	h := NewHarness(runner)
	result, err := h.Run(context.Background(), cfg, dataset)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.RunLog) == 0 {
		t.Fatal("expected run log entries")
	}
	if len(result.Predictions) == 0 {
		t.Fatal("expected prediction entries")
	}
	pred := result.Predictions[0]
	if pred.RequestID == "" || pred.Model == "" || pred.Track == "" {
		t.Fatalf("missing required identifiers in prediction: %+v", pred)
	}
	if pred.GroundTruthLabel != 1 {
		t.Fatalf("expected ground truth label to be captured")
	}
	if pred.PredictedLabel != 1 {
		t.Fatalf("expected predicted label=1 when relevant=true")
	}
	if pred.Extraction["verified_title"] == "" {
		t.Fatalf("expected extraction values to be captured")
	}

	if len(runner.calls) == 0 {
		t.Fatalf("expected runner to be called")
	}
	for _, call := range runner.calls {
		if call.Temperature != 0.1 {
			t.Fatalf("expected deterministic temperature 0.1, got %v", call.Temperature)
		}
		if call.TopP != 1.0 {
			t.Fatalf("expected deterministic top_p 1.0, got %v", call.TopP)
		}
		if call.Seed != 123 {
			t.Fatalf("expected fixed seed 123, got %d", call.Seed)
		}
	}
}

func TestLoadProtocolConfigFailsIfClarificationGateBlocks(t *testing.T) {
	tmp := t.TempDir()
	planDir := filepath.Join(tmp, "plan")
	if err := os.MkdirAll(planDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	writeProtocolFixture(t, planDir, fixtureModeContract{})
	mustWrite(t, filepath.Join(planDir, "clarification_gate.yaml"), "status: fail\nblocking_unresolved_count: 1\n")

	_, err := LoadProtocolConfig(planDir)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestLoadProtocolConfigFailsWhenModeGateOrEnvMissing(t *testing.T) {
	tests := []struct {
		name    string
		missing string
	}{
		{name: "missing benchmark_mode_gate", missing: "benchmark_mode_gate.yaml"},
		{name: "missing benchmark_mode_env", missing: "benchmark_mode.env"},
		{name: "missing model_viability_gate", missing: "model_viability_gate.yaml"},
		{name: "missing infra_readiness", missing: "infra_readiness.yaml"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmp := t.TempDir()
			planDir := filepath.Join(tmp, "plan")
			if err := os.MkdirAll(planDir, 0o755); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
			writeProtocolFixture(t, planDir, fixtureModeContract{})

			if err := os.Remove(filepath.Join(planDir, tt.missing)); err != nil {
				t.Fatalf("remove %s: %v", tt.missing, err)
			}

			_, err := LoadProtocolConfig(planDir)
			if err == nil {
				t.Fatalf("expected missing artifact error for %s", tt.missing)
			}
			if !strings.Contains(err.Error(), tt.missing) {
				t.Fatalf("expected error mentioning %s, got %v", tt.missing, err)
			}
		})
	}
}

func TestRunHarnessRoutesNonViableModelsToProbeOnly(t *testing.T) {
	dataset := BenchmarkDataset{
		Frozen: true,
		Requests: []BenchmarkRequest{
			{RequestID: "req-1", Prompt: "Return JSON", GroundTruthLabel: 1},
			{RequestID: "req-2", Prompt: "Return JSON", GroundTruthLabel: 0},
		},
	}

	cfg := ProtocolConfig{
		Models:                []string{"gemma4:e2b", "gemma4:e4b", "gpt-oss:20b"},
		Temperature:           0.1,
		TopP:                  1.0,
		Seed:                  123,
		WarmupCountPerModel:   1,
		MeasuredCountPerModel: 20,
		SupportedFields: []string{
			"verified_item_type",
			"verified_title",
			"verified_vendor",
			"verified_price",
			"verified_description",
		},
		BenchmarkMode:    ModePilotOnly,
		ViabilityBranch:  "no_comparative_recommendation_pilot_or_no_go_only",
		ViableModelCount: 1,
		ModelViability: map[string]ModelViability{
			"gemma4:e2b": {
				Model:               "gemma4:e2b",
				Status:              "non_viable",
				NonViableReasonCode: "SMOKE_TIMEOUT",
				TimeoutRateSmoke:    1.0,
				QualityRunnable:     false,
				LatencyRunnable:     false,
				PerModelACStatus:    "not_measurable_due_to_viability",
				AttemptEvidence: []ViabilityAttemptEvidence{
					{Attempt: 1, Status: "timeout", ReasonCode: "SMOKE_TIMEOUT", ElapsedMS: 90000},
					{Attempt: 2, Status: "timeout", ReasonCode: "SMOKE_TIMEOUT", ElapsedMS: 90002},
				},
			},
			"gemma4:e4b": {
				Model:               "gemma4:e4b",
				Status:              "non_viable",
				NonViableReasonCode: "SMOKE_TIMEOUT",
				TimeoutRateSmoke:    1.0,
				QualityRunnable:     false,
				LatencyRunnable:     false,
				PerModelACStatus:    "not_measurable_due_to_viability",
				AttemptEvidence: []ViabilityAttemptEvidence{
					{Attempt: 1, Status: "timeout", ReasonCode: "SMOKE_TIMEOUT", ElapsedMS: 90001},
				},
			},
			"gpt-oss:20b": {
				Model:            "gpt-oss:20b",
				Status:           "viable",
				TimeoutRateSmoke: 0.0,
				QualityRunnable:  true,
				LatencyRunnable:  true,
				PerModelACStatus: "blocked_by_mode_gate",
			},
		},
	}

	runner := &fakeRunner{
		models: []string{"gpt-oss:20b"},
		response: RunOutput{
			Relevant:   true,
			Category:   "Threat",
			Extraction: map[string]string{"verified_title": "sample listing"},
		},
	}

	h := NewHarness(runner)
	result, err := h.Run(context.Background(), cfg, dataset)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	expectedViableRows := len(dataset.Requests) + 1 + 20
	if len(runner.calls) != expectedViableRows {
		t.Fatalf("expected %d calls for viable model only, got %d", expectedViableRows, len(runner.calls))
	}
	for _, call := range runner.calls {
		if call.Model != "gpt-oss:20b" {
			t.Fatalf("expected only viable model executions, got %s", call.Model)
		}
	}

	seenModels := map[string]bool{}
	nonViableProbeRows := 0
	for _, row := range result.RunLog {
		seenModels[row.Model] = true
		if row.ModelViabilityStatus == "non_viable" {
			nonViableProbeRows++
			if row.Track != TrackViabilityProbe {
				t.Fatalf("expected non-viable rows on %s, got %s", TrackViabilityProbe, row.Track)
			}
			if row.PerModelACStatus != "not_measurable_due_to_viability" {
				t.Fatalf("expected non-viable AC status, got %s", row.PerModelACStatus)
			}
			if row.NoPredictionReason == "" {
				t.Fatal("expected no_prediction_reason for non-viable row")
			}
		}
	}
	if !seenModels["gemma4:e2b"] || !seenModels["gemma4:e4b"] || !seenModels["gpt-oss:20b"] {
		t.Fatalf("required model names must be preserved in outputs, saw=%v", seenModels)
	}
	if nonViableProbeRows != 3 {
		t.Fatalf("expected 3 non-viable probe rows from attempt evidence, got %d", nonViableProbeRows)
	}
}

func TestLoadProtocolConfigPilotOnlyRequiresRuntimeOverride(t *testing.T) {
	tmp := t.TempDir()
	planDir := filepath.Join(tmp, "plan")
	if err := os.MkdirAll(planDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeProtocolFixture(t, planDir, fixtureModeContract{Mode: "pilot_only"})
	t.Setenv("ALLOW_PILOT_OVERRIDE", "")

	_, err := LoadProtocolConfig(planDir)
	if err == nil {
		t.Fatal("expected pilot override error")
	}
	if !strings.Contains(err.Error(), "ALLOW_PILOT_OVERRIDE=true") {
		t.Fatalf("expected explicit override error, got %v", err)
	}
}

func TestLoadProtocolConfigFailsWhenModeGateProvenanceMismatches(t *testing.T) {
	tmp := t.TempDir()
	planDir := filepath.Join(tmp, "plan")
	if err := os.MkdirAll(planDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeProtocolFixture(t, planDir, fixtureModeContract{GateHash: "deadbeef"})

	_, err := LoadProtocolConfig(planDir)
	if err == nil {
		t.Fatal("expected provenance mismatch error")
	}
	if !strings.Contains(err.Error(), "source_eval_subset_hash") {
		t.Fatalf("expected hash provenance error, got %v", err)
	}
}

func TestLoadProtocolConfigDecisionGradePathDoesNotRequirePilotOverride(t *testing.T) {
	tmp := t.TempDir()
	planDir := filepath.Join(tmp, "plan")
	if err := os.MkdirAll(planDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeProtocolFixture(t, planDir, fixtureModeContract{Mode: "decision_grade"})
	t.Setenv("ALLOW_PILOT_OVERRIDE", "")

	if _, err := LoadProtocolConfig(planDir); err != nil {
		t.Fatalf("expected decision_grade to pass without pilot override, got %v", err)
	}
}

func TestLoadDatasetJSONLDerivesPromptFromFrozenSubsetRow(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "eval_subset.jsonl")
	line := "{\"request_id\":\"req-1\",\"binary_label\":1,\"verified_title\":\"Sample title\",\"verified_description\":\"Sample description\",\"url\":\"http://example.onion/x\",\"verified_item_type\":\"DDoS\",\"verified_vendor\":\"acme\",\"verified_price\":\"39 usd\"}\n"
	if err := os.WriteFile(path, []byte(line), 0o644); err != nil {
		t.Fatalf("write dataset: %v", err)
	}

	ds, err := LoadDatasetJSONL(path, true)
	if err != nil {
		t.Fatalf("expected deterministic transform for frozen subset row, got %v", err)
	}
	if len(ds.Requests) != 1 {
		t.Fatalf("expected one request, got %d", len(ds.Requests))
	}
	row := ds.Requests[0]
	if row.Prompt == "" {
		t.Fatal("expected derived prompt")
	}
	if !strings.Contains(row.Prompt, "Sample title") || !strings.Contains(row.Prompt, "URL: http://example.onion/x") {
		t.Fatalf("unexpected derived prompt: %q", row.Prompt)
	}
	if row.GroundTruthLabel != 1 {
		t.Fatalf("expected binary_label fallback to populate ground_truth_label=1, got %d", row.GroundTruthLabel)
	}
	if got := row.GroundTruthExtraction["verified_item_type"]; got != "DDoS" {
		t.Fatalf("expected extraction field from frozen row, got %q", got)
	}
}

func TestHarnessContinuesAfterPerRequestExecutionErrors(t *testing.T) {
	dataset := BenchmarkDataset{
		Frozen: true,
		Requests: []BenchmarkRequest{{
			RequestID:        "req-1",
			Prompt:           "Return JSON",
			GroundTruthLabel: 1,
		}},
	}
	cfg := ProtocolConfig{
		Models:                []string{"gemma4:e2b", "gemma4:e4b", "gpt-oss:20b"},
		Temperature:           0.1,
		TopP:                  1.0,
		Seed:                  123,
		WarmupCountPerModel:   1,
		MeasuredCountPerModel: 20,
		SupportedFields: []string{
			"verified_item_type",
			"verified_title",
			"verified_vendor",
			"verified_price",
			"verified_description",
		},
	}
	runner := &fakeRunner{
		models: cfg.Models,
		err:    fmt.Errorf("malformed model output after 2 attempts"),
	}

	h := NewHarness(runner)
	result, err := h.Run(context.Background(), cfg, dataset)
	if err != nil {
		t.Fatalf("expected run to continue for fail_request semantics, got %v", err)
	}

	expectedRows := 66 // 3 quality + (3 models * (1 warmup + 20 measured))
	if len(result.RunLog) != expectedRows {
		t.Fatalf("expected %d run_log rows, got %d", expectedRows, len(result.RunLog))
	}
	if len(result.Predictions) != expectedRows {
		t.Fatalf("expected %d predictions, got %d", expectedRows, len(result.Predictions))
	}
	for _, row := range result.RunLog {
		if row.Status != "error" {
			t.Fatalf("expected all rows to be marked error, got %q", row.Status)
		}
	}
}

type fixtureModeContract struct {
	Mode        string
	DefaultMode string
	GateHash    string
	GateTime    string
}

func writeProtocolFixture(t *testing.T, planDir string, contract fixtureModeContract) {
	t.Helper()

	mode := contract.Mode
	if mode == "" {
		mode = "decision_grade"
	}
	defaultMode := contract.DefaultMode
	if defaultMode == "" {
		defaultMode = "decision_grade"
	}
	gateHash := contract.GateHash
	if gateHash == "" {
		gateHash = "dc65d64c538c5de6661affa762e0c7cc1c789b57243caf9dddcf72e43384c06e"
	}
	gateTime := contract.GateTime
	if gateTime == "" {
		gateTime = "2026-04-20T09:40:48Z"
	}
	manifestHash := "dc65d64c538c5de6661affa762e0c7cc1c789b57243caf9dddcf72e43384c06e"
	evaluatedAt := "2026-04-20T09:40:48Z"
	pilotOnly := mode == "pilot_only"

	mustWrite(t, filepath.Join(planDir, "runtime_protocol.yaml"), "frozen_models:\n  - gemma4:e2b\n  - gemma4:e4b\n  - gpt-oss:20b\ntwo_track_contract:\n  latency_track:\n    warmup_count_per_model: 1\n    measured_count_per_model: 20\ndeterministic_runtime:\n  inference:\n    temperature: 0.1\n    top_p: 1.0\n  timeout_policy_seconds:\n    classifier: 60\n    chunk: 300\n  malformed_output_retry:\n    max_retries: 1\n")
	mustWrite(t, filepath.Join(planDir, "benchmark_manifest.json"), "{\"deterministic_runtime\":{\"seed\":123}}")
	mustWrite(t, filepath.Join(planDir, "clarification_gate.yaml"), "status: pass\nblocking_unresolved_count: 0\n")
	mustWrite(t, filepath.Join(planDir, "decision_record.yaml"), "blocking_clarifications:\n  NC-1:\n    resolved_value: ok\n  NC-2:\n    resolved_value: ok\n  NC-3:\n    resolved_value: ok\n")
	mustWrite(t, filepath.Join(planDir, "eval_subset_manifest.yaml"), "artifacts:\n  csv:\n    sha256: \""+manifestHash+"\"\n")
	mustWrite(t, filepath.Join(planDir, "eval_subset_checks.yaml"), "generated_at: \""+evaluatedAt+"\"\n")
	mustWrite(t, filepath.Join(planDir, "benchmark_mode_gate.yaml"), "mode: "+mode+"\ndefault_mode: "+defaultMode+"\nallow_pilot_override_required: true\npilot_only: "+fmt.Sprintf("%t", pilotOnly)+"\nsource_eval_subset_hash: \""+gateHash+"\"\nsource_evaluated_at: \""+gateTime+"\"\n")
	mustWrite(t, filepath.Join(planDir, "benchmark_mode.env"), "BENCHMARK_MODE_DEFAULT="+defaultMode+"\nBENCHMARK_MODE="+mode+"\nALLOW_PILOT_OVERRIDE=false\nALLOW_PILOT_OVERRIDE_REQUIRED=true\nSOURCE_EVAL_SUBSET_HASH=\""+gateHash+"\"\nSOURCE_EVALUATED_AT=\""+gateTime+"\"\n")
	mustWrite(t, filepath.Join(planDir, "model_viability_gate.yaml"), "required_models:\n  - gemma4:e2b\n  - gemma4:e4b\n  - gpt-oss:20b\nviable_model_count: 3\nviability_branch: comparative_rule_allowed\nreadiness_pass: true\nmode_gate_snapshot:\n  mode: "+mode+"\n  allow_pilot_override_required: true\nper_model:\n  - model: gemma4:e2b\n    status: viable\n    non_viable_reason_code: \"\"\n    smoke_timeout_seconds: 90\n    smoke_attempts: 2\n    smoke_timeout_count: 0\n    timeout_rate_smoke: 0.00\n    quality_runnable: true\n    latency_runnable: true\n    per_model_ac_status: blocked_by_mode_gate\n    routing_decision: proceed_full_schedule_subject_to_mode_gate\n  - model: gemma4:e4b\n    status: viable\n    non_viable_reason_code: \"\"\n    smoke_timeout_seconds: 90\n    smoke_attempts: 2\n    smoke_timeout_count: 0\n    timeout_rate_smoke: 0.00\n    quality_runnable: true\n    latency_runnable: true\n    per_model_ac_status: blocked_by_mode_gate\n    routing_decision: proceed_full_schedule_subject_to_mode_gate\n  - model: gpt-oss:20b\n    status: viable\n    non_viable_reason_code: \"\"\n    smoke_timeout_seconds: 90\n    smoke_attempts: 2\n    smoke_timeout_count: 0\n    timeout_rate_smoke: 0.00\n    quality_runnable: true\n    latency_runnable: true\n    per_model_ac_status: blocked_by_mode_gate\n    routing_decision: proceed_full_schedule_subject_to_mode_gate\n")
	mustWrite(t, filepath.Join(planDir, "infra_readiness.yaml"), "gate_status: pass\n")
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

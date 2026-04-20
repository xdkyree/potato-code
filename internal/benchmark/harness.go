package benchmark

import (
	"bufio"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	ErrModelNotAvailable    = "ERR-MODEL-NOT-AVAILABLE"
	ErrNoGroundTruth        = "ERR-NO-GROUND-TRUTH"
	ErrInvalidRunCount      = "ERR-INVALID-RUN-COUNT"
	ErrMetricSchemaMismatch = "ERR-METRIC-SCHEMA-MISMATCH"

	TrackQuality        = "quality"
	TrackLatency        = "latency"
	TrackViabilityProbe = "viability_probe"

	PhaseQuality  = "quality"
	PhaseWarmup   = "warmup"
	PhaseMeasured = "measured"
	PhaseProbe    = "probe"

	ModeDecisionGrade = "decision_grade"
	ModePilotOnly     = "pilot_only"

	defaultSeed int64 = 20260416
)

var (
	RequiredModels            = []string{"gemma4:e2b", "gemma4:e4b", "gpt-oss:20b"}
	SupportedExtractionFields = []string{
		"verified_item_type",
		"verified_title",
		"verified_vendor",
		"verified_price",
		"verified_description",
	}
)

// BenchmarkError is a typed error aligned with PRD error codes.
type BenchmarkError struct {
	Code    string
	Message string
	Cause   error
}

func (e *BenchmarkError) Error() string {
	if e == nil {
		return ""
	}
	if e.Cause == nil {
		return fmt.Sprintf("%s: %s", e.Code, e.Message)
	}
	return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Cause)
}

func (e *BenchmarkError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

func newBenchmarkError(code, message string, cause error) error {
	return &BenchmarkError{Code: code, Message: message, Cause: cause}
}

// ProtocolConfig contains the protocol-lock configuration needed by the harness.
type ProtocolConfig struct {
	Models                []string
	BenchmarkMode         string
	ViabilityBranch       string
	ViableModelCount      int
	ModelViability        map[string]ModelViability
	Temperature           float64
	TopP                  float64
	Seed                  int64
	WarmupCountPerModel   int
	MeasuredCountPerModel int
	ClassifierTimeoutSec  int
	ChunkTimeoutSec       int
	MaxMalformedRetries   int
	SupportedFields       []string
}

// BenchmarkRequest is one request in the benchmark dataset.
type BenchmarkRequest struct {
	RequestID             string            `json:"request_id"`
	Prompt                string            `json:"prompt"`
	GroundTruthLabel      int               `json:"ground_truth_label"`
	GroundTruthExtraction map[string]string `json:"ground_truth_extraction,omitempty"`
}

// BenchmarkDataset is the frozen labeled subset consumed by harness runs.
type BenchmarkDataset struct {
	Frozen   bool
	Requests []BenchmarkRequest
}

// ScheduledRun is one planned model request for quality or latency tracks.
type ScheduledRun struct {
	SequenceIndex    int
	Track            string
	Phase            string
	Model            string
	RequestID        string
	Prompt           string
	GroundTruthLabel int
}

// RunInput is the model invocation payload for one scheduled request.
type RunInput struct {
	Model               string
	RequestID           string
	Prompt              string
	Track               string
	Phase               string
	Temperature         float64
	TopP                float64
	Seed                int64
	TimeoutSeconds      int
	MaxMalformedRetries int
}

// RunOutput is the model result for one scheduled request.
type RunOutput struct {
	Relevant            bool
	Category            string
	Extraction          map[string]string
	MalformedOutput     bool
	MalformedRetryCount int
	TimeoutClass        string
	RawResponse         string
}

// RunLogEntry is one CSV row in run_log.csv.
type RunLogEntry struct {
	SequenceIndex        int
	Model                string
	Track                string
	RequestID            string
	Phase                string
	RunPhase             string
	LatencyMS            int64
	Status               string
	TimeoutClass         string
	MalformedRetryCount  int
	Seed                 int64
	WorkerID             string
	ErrorCode            string
	BenchmarkMode        string
	ModeLabel            string
	ModelViabilityStatus string
	ViabilityBranch      string
	ViableModelCount     int
	PerModelACStatus     string
	NonViableReason      string
	NoPredictionReason   string
	TimeoutRateSmoke     float64
}

// RawPrediction is one JSONL row in raw_predictions.jsonl.
type RawPrediction struct {
	Model                string            `json:"model"`
	Track                string            `json:"track"`
	Phase                string            `json:"phase"`
	RunPhase             string            `json:"run_phase"`
	RequestID            string            `json:"request_id"`
	GroundTruthLabel     int               `json:"ground_truth_label"`
	PredictedLabel       int               `json:"predicted_label"`
	Relevant             bool              `json:"relevant"`
	Category             string            `json:"category"`
	Extraction           map[string]string `json:"extraction"`
	MalformedOutput      bool              `json:"malformed_output"`
	RawResponse          string            `json:"raw_response,omitempty"`
	ErrorCode            string            `json:"error_code,omitempty"`
	BenchmarkMode        string            `json:"benchmark_mode"`
	ModeLabel            string            `json:"mode_label"`
	ModelViabilityStatus string            `json:"model_viability_status"`
	ViabilityBranch      string            `json:"viability_branch"`
	ViableModelCount     int               `json:"viable_model_count"`
	PerModelACStatus     string            `json:"per_model_ac_status"`
	NonViableReason      string            `json:"non_viable_reason,omitempty"`
	NoPredictionReason   string            `json:"no_prediction_reason,omitempty"`
	TimeoutRateSmoke     float64           `json:"timeout_rate_smoke"`
}

// ViabilityAttemptEvidence captures one smoke attempt from model_viability_gate.yaml.
type ViabilityAttemptEvidence struct {
	Attempt      int    `yaml:"attempt"`
	Status       string `yaml:"status"`
	ReasonCode   string `yaml:"reason_code"`
	HTTPCode     int    `yaml:"http_code"`
	CurlExitCode int    `yaml:"curl_exit_code"`
	ElapsedMS    int64  `yaml:"elapsed_ms"`
}

// ModelViability carries per-model viability routing metadata.
type ModelViability struct {
	Model               string                     `yaml:"model"`
	Status              string                     `yaml:"status"`
	NonViableReasonCode string                     `yaml:"non_viable_reason_code"`
	SmokeTimeoutSeconds int                        `yaml:"smoke_timeout_seconds"`
	SmokeAttempts       int                        `yaml:"smoke_attempts"`
	SmokeTimeoutCount   int                        `yaml:"smoke_timeout_count"`
	TimeoutRateSmoke    float64                    `yaml:"timeout_rate_smoke"`
	QualityRunnable     bool                       `yaml:"quality_runnable"`
	LatencyRunnable     bool                       `yaml:"latency_runnable"`
	PerModelACStatus    string                     `yaml:"per_model_ac_status"`
	RoutingDecision     string                     `yaml:"routing_decision"`
	AttemptEvidence     []ViabilityAttemptEvidence `yaml:"attempt_evidence"`
}

// RuntimeProfile captures reproducibility metadata for runtime_profile.json.
type RuntimeProfile struct {
	HostCPU           string   `json:"host_cpu"`
	HostMemoryGB      string   `json:"host_memory_gb"`
	OllamaVersion     string   `json:"ollama_version"`
	ModelDigest       []string `json:"model_digest"`
	LLMParserReplicas string   `json:"llmparser_replicas"`
	MaxConcurrency    int      `json:"max_concurrency"`
}

// RunResult is the aggregate harness result bundle.
type RunResult struct {
	RunLog      []RunLogEntry
	Predictions []RawPrediction
}

// ModelRunner abstracts model availability checks and request execution.
type ModelRunner interface {
	AvailableModels(ctx context.Context) ([]string, error)
	Execute(ctx context.Context, in RunInput) (RunOutput, error)
}

// Harness executes quality+latency benchmark tracks.
type Harness struct {
	runner ModelRunner
}

func NewHarness(runner ModelRunner) *Harness {
	return &Harness{runner: runner}
}

func (h *Harness) Run(ctx context.Context, cfg ProtocolConfig, dataset BenchmarkDataset) (RunResult, error) {
	if err := ValidateRunCounts(cfg); err != nil {
		return RunResult{}, err
	}
	if err := ValidateExtractionSchema(cfg.SupportedFields); err != nil {
		return RunResult{}, err
	}
	if err := RequireGroundTruthFrozen(dataset); err != nil {
		return RunResult{}, err
	}

	viableModels, nonViableModels := splitModelsByViability(cfg)
	if len(viableModels) > 0 {
		if err := EnsureModelsAvailable(ctx, h.runner, viableModels); err != nil {
			return RunResult{}, err
		}
	}

	quality := BuildQualitySchedule(viableModels, dataset.Requests)
	latency := make([]ScheduledRun, 0)
	if len(viableModels) > 0 {
		latencyRuns, err := BuildLatencySchedule(viableModels, dataset.Requests, cfg.WarmupCountPerModel, cfg.MeasuredCountPerModel, cfg.Seed)
		if err != nil {
			return RunResult{}, err
		}
		latency = latencyRuns
	}

	schedule := make([]ScheduledRun, 0, len(quality)+len(latency))
	schedule = append(schedule, quality...)
	schedule = append(schedule, latency...)

	result := RunResult{
		RunLog:      make([]RunLogEntry, 0, len(schedule)),
		Predictions: make([]RawPrediction, 0, len(schedule)),
	}

	benchmarkMode := normalizedBenchmarkMode(cfg.BenchmarkMode)
	modeLabel := benchmarkModeLabel(benchmarkMode)

	for i, item := range schedule {
		start := time.Now()
		meta := modelExecutionMetadata(cfg, item.Model)
		input := RunInput{
			Model:               item.Model,
			RequestID:           item.RequestID,
			Prompt:              item.Prompt,
			Track:               item.Track,
			Phase:               item.Phase,
			Temperature:         cfg.Temperature,
			TopP:                cfg.TopP,
			Seed:                cfg.Seed,
			TimeoutSeconds:      timeoutForPhase(cfg, item.Phase),
			MaxMalformedRetries: cfg.MaxMalformedRetries,
		}

		out, runErr := h.runner.Execute(ctx, input)
		latencyMS := time.Since(start).Milliseconds()

		status := "ok"
		errorCode := ""
		if runErr != nil {
			status = "error"
			var benchErr *BenchmarkError
			if errors.As(runErr, &benchErr) {
				errorCode = benchErr.Code
			}
		}

		predictedLabel := 0
		if out.Relevant {
			predictedLabel = 1
		}

		result.RunLog = append(result.RunLog, RunLogEntry{
			SequenceIndex:        i,
			Model:                item.Model,
			Track:                item.Track,
			RequestID:            item.RequestID,
			Phase:                item.Phase,
			RunPhase:             item.Phase,
			LatencyMS:            latencyMS,
			Status:               status,
			TimeoutClass:         out.TimeoutClass,
			MalformedRetryCount:  out.MalformedRetryCount,
			Seed:                 cfg.Seed,
			WorkerID:             "benchmark-harness",
			ErrorCode:            errorCode,
			BenchmarkMode:        benchmarkMode,
			ModeLabel:            modeLabel,
			ModelViabilityStatus: meta.Status,
			ViabilityBranch:      cfg.ViabilityBranch,
			ViableModelCount:     cfg.ViableModelCount,
			PerModelACStatus:     meta.PerModelACStatus,
			NonViableReason:      meta.NonViableReasonCode,
			NoPredictionReason:   "",
			TimeoutRateSmoke:     meta.TimeoutRateSmoke,
		})

		if out.Extraction == nil {
			out.Extraction = map[string]string{}
		}
		result.Predictions = append(result.Predictions, RawPrediction{
			Model:                item.Model,
			Track:                item.Track,
			Phase:                item.Phase,
			RunPhase:             item.Phase,
			RequestID:            item.RequestID,
			GroundTruthLabel:     item.GroundTruthLabel,
			PredictedLabel:       predictedLabel,
			Relevant:             out.Relevant,
			Category:             out.Category,
			Extraction:           out.Extraction,
			MalformedOutput:      out.MalformedOutput,
			RawResponse:          out.RawResponse,
			ErrorCode:            errorCode,
			BenchmarkMode:        benchmarkMode,
			ModeLabel:            modeLabel,
			ModelViabilityStatus: meta.Status,
			ViabilityBranch:      cfg.ViabilityBranch,
			ViableModelCount:     cfg.ViableModelCount,
			PerModelACStatus:     meta.PerModelACStatus,
			NonViableReason:      meta.NonViableReasonCode,
			NoPredictionReason:   "",
			TimeoutRateSmoke:     meta.TimeoutRateSmoke,
		})

		if runErr != nil {
			continue
		}
	}

	sequence := len(result.RunLog)
	for _, model := range nonViableModels {
		meta := modelExecutionMetadata(cfg, model)
		attempts := meta.AttemptEvidence
		if len(attempts) == 0 {
			attempts = []ViabilityAttemptEvidence{{
				Attempt:    1,
				Status:     "timeout",
				ReasonCode: meta.NonViableReasonCode,
				ElapsedMS:  int64(meta.SmokeTimeoutSeconds) * 1000,
			}}
		}

		for _, attempt := range attempts {
			status := "ok"
			timeoutClass := ""
			attemptStatus := strings.TrimSpace(strings.ToLower(attempt.Status))
			if attemptStatus == "timeout" {
				status = "error"
				timeoutClass = "timeout"
			} else if attemptStatus == "error" {
				status = "error"
			}

			nonViableReason := strings.TrimSpace(meta.NonViableReasonCode)
			if nonViableReason == "" {
				nonViableReason = strings.TrimSpace(attempt.ReasonCode)
			}
			noPredictionReason := "not_measurable_due_to_viability"
			if nonViableReason != "" {
				noPredictionReason = noPredictionReason + ":" + nonViableReason
			}

			requestID := fmt.Sprintf("%s-smoke-attempt-%d", model, attempt.Attempt)
			result.RunLog = append(result.RunLog, RunLogEntry{
				SequenceIndex:        sequence,
				Model:                model,
				Track:                TrackViabilityProbe,
				RequestID:            requestID,
				Phase:                PhaseProbe,
				RunPhase:             PhaseProbe,
				LatencyMS:            attempt.ElapsedMS,
				Status:               status,
				TimeoutClass:         timeoutClass,
				MalformedRetryCount:  0,
				Seed:                 cfg.Seed,
				WorkerID:             "benchmark-harness",
				ErrorCode:            nonViableReason,
				BenchmarkMode:        benchmarkMode,
				ModeLabel:            modeLabel,
				ModelViabilityStatus: meta.Status,
				ViabilityBranch:      cfg.ViabilityBranch,
				ViableModelCount:     cfg.ViableModelCount,
				PerModelACStatus:     meta.PerModelACStatus,
				NonViableReason:      nonViableReason,
				NoPredictionReason:   noPredictionReason,
				TimeoutRateSmoke:     meta.TimeoutRateSmoke,
			})

			result.Predictions = append(result.Predictions, RawPrediction{
				Model:                model,
				Track:                TrackViabilityProbe,
				Phase:                PhaseProbe,
				RunPhase:             PhaseProbe,
				RequestID:            requestID,
				GroundTruthLabel:     -1,
				PredictedLabel:       0,
				Relevant:             false,
				Category:             "",
				Extraction:           map[string]string{},
				MalformedOutput:      false,
				RawResponse:          "",
				ErrorCode:            nonViableReason,
				BenchmarkMode:        benchmarkMode,
				ModeLabel:            modeLabel,
				ModelViabilityStatus: meta.Status,
				ViabilityBranch:      cfg.ViabilityBranch,
				ViableModelCount:     cfg.ViableModelCount,
				PerModelACStatus:     meta.PerModelACStatus,
				NonViableReason:      nonViableReason,
				NoPredictionReason:   noPredictionReason,
				TimeoutRateSmoke:     meta.TimeoutRateSmoke,
			})

			sequence++
		}
	}

	return result, nil
}

func normalizedBenchmarkMode(mode string) string {
	trimmed := strings.TrimSpace(mode)
	if trimmed == ModePilotOnly {
		return ModePilotOnly
	}
	if trimmed == ModeDecisionGrade {
		return ModeDecisionGrade
	}
	return ModeDecisionGrade
}

func benchmarkModeLabel(mode string) string {
	if normalizedBenchmarkMode(mode) == ModePilotOnly {
		return "non-decision-grade"
	}
	return "decision-grade"
}

func splitModelsByViability(cfg ProtocolConfig) ([]string, []string) {
	if len(cfg.Models) == 0 {
		return nil, nil
	}
	if len(cfg.ModelViability) == 0 {
		viable := append([]string(nil), cfg.Models...)
		return viable, nil
	}

	viable := make([]string, 0, len(cfg.Models))
	nonViable := make([]string, 0, len(cfg.Models))
	for _, model := range cfg.Models {
		meta, ok := cfg.ModelViability[model]
		if !ok {
			nonViable = append(nonViable, model)
			continue
		}
		status := strings.TrimSpace(strings.ToLower(meta.Status))
		if status == "viable" && meta.QualityRunnable && meta.LatencyRunnable {
			viable = append(viable, model)
			continue
		}
		nonViable = append(nonViable, model)
	}
	return viable, nonViable
}

func modelExecutionMetadata(cfg ProtocolConfig, model string) ModelViability {
	if len(cfg.ModelViability) == 0 {
		return ModelViability{
			Model:               model,
			Status:              "viable",
			NonViableReasonCode: "",
			PerModelACStatus:    "satisfied",
			QualityRunnable:     true,
			LatencyRunnable:     true,
		}
	}
	meta, ok := cfg.ModelViability[model]
	if !ok {
		return ModelViability{
			Model:               model,
			Status:              "non_viable",
			NonViableReasonCode: "MISSING_VIABILITY_RECORD",
			PerModelACStatus:    "not_measurable_due_to_viability",
			QualityRunnable:     false,
			LatencyRunnable:     false,
		}
	}
	if strings.TrimSpace(meta.Status) == "" {
		meta.Status = "non_viable"
	}
	if strings.TrimSpace(meta.PerModelACStatus) == "" {
		if strings.TrimSpace(strings.ToLower(meta.Status)) == "viable" {
			meta.PerModelACStatus = "satisfied"
		} else {
			meta.PerModelACStatus = "not_measurable_due_to_viability"
		}
	}
	if !meta.QualityRunnable || !meta.LatencyRunnable {
		if strings.TrimSpace(meta.Status) == "" {
			meta.Status = "non_viable"
		}
	}
	return meta
}

func timeoutForPhase(cfg ProtocolConfig, phase string) int {
	if phase == PhaseWarmup || phase == PhaseMeasured {
		if cfg.ChunkTimeoutSec > 0 {
			return cfg.ChunkTimeoutSec
		}
		return 300
	}
	if cfg.ClassifierTimeoutSec > 0 {
		return cfg.ClassifierTimeoutSec
	}
	return 60
}

func ValidateRunCounts(cfg ProtocolConfig) error {
	if cfg.WarmupCountPerModel != 1 || cfg.MeasuredCountPerModel != 20 {
		return newBenchmarkError(
			ErrInvalidRunCount,
			fmt.Sprintf("expected warmup=1 and measured=20, got warmup=%d measured=%d", cfg.WarmupCountPerModel, cfg.MeasuredCountPerModel),
			nil,
		)
	}
	return nil
}

func ValidateExtractionSchema(fields []string) error {
	allowed := map[string]struct{}{}
	for _, f := range SupportedExtractionFields {
		allowed[f] = struct{}{}
	}
	for _, field := range fields {
		if _, ok := allowed[field]; !ok {
			return newBenchmarkError(
				ErrMetricSchemaMismatch,
				fmt.Sprintf("unsupported extraction field: %s", field),
				nil,
			)
		}
	}
	return nil
}

func RequireGroundTruthFrozen(dataset BenchmarkDataset) error {
	if !dataset.Frozen || len(dataset.Requests) == 0 {
		return newBenchmarkError(
			ErrNoGroundTruth,
			"benchmark dataset is not frozen or empty",
			nil,
		)
	}
	return nil
}

func EnsureModelsAvailable(ctx context.Context, runner ModelRunner, requiredModels []string) error {
	available, err := runner.AvailableModels(ctx)
	if err != nil {
		return newBenchmarkError(ErrModelNotAvailable, "failed to query available models", err)
	}

	availSet := map[string]struct{}{}
	for _, model := range available {
		availSet[strings.TrimSpace(model)] = struct{}{}
	}

	missing := make([]string, 0)
	for _, req := range requiredModels {
		req = strings.TrimSpace(req)
		if req == "" {
			continue
		}
		if _, ok := availSet[req]; ok {
			continue
		}
		if !strings.Contains(req, ":") {
			prefixed := false
			for have := range availSet {
				if strings.HasPrefix(have, req+":") {
					prefixed = true
					break
				}
			}
			if prefixed {
				continue
			}
		}
		missing = append(missing, req)
	}

	if len(missing) > 0 {
		sort.Strings(missing)
		return newBenchmarkError(
			ErrModelNotAvailable,
			fmt.Sprintf("required models missing from Ollama tags: %s", strings.Join(missing, ",")),
			nil,
		)
	}

	return nil
}

func BuildQualitySchedule(models []string, requests []BenchmarkRequest) []ScheduledRun {
	schedule := make([]ScheduledRun, 0, len(models)*len(requests))
	seq := 0
	for _, model := range models {
		for _, req := range requests {
			schedule = append(schedule, ScheduledRun{
				SequenceIndex:    seq,
				Track:            TrackQuality,
				Phase:            PhaseQuality,
				Model:            model,
				RequestID:        req.RequestID,
				Prompt:           req.Prompt,
				GroundTruthLabel: req.GroundTruthLabel,
			})
			seq++
		}
	}
	return schedule
}

func BuildLatencySchedule(models []string, requests []BenchmarkRequest, warmupCount, measuredCount int, seed int64) ([]ScheduledRun, error) {
	if warmupCount != 1 || measuredCount != 20 {
		return nil, newBenchmarkError(
			ErrInvalidRunCount,
			fmt.Sprintf("expected warmup=1 measured=20, got warmup=%d measured=%d", warmupCount, measuredCount),
			nil,
		)
	}
	if len(models) == 0 {
		return nil, newBenchmarkError(ErrInvalidRunCount, "no models configured", nil)
	}
	if len(requests) == 0 {
		return nil, newBenchmarkError(ErrNoGroundTruth, "latency schedule requires at least one request", nil)
	}

	r := rand.New(rand.NewSource(seed))
	pool := append([]BenchmarkRequest(nil), requests...)
	r.Shuffle(len(pool), func(i, j int) {
		pool[i], pool[j] = pool[j], pool[i]
	})

	perModel := warmupCount + measuredCount
	byModel := map[string][]ScheduledRun{}
	for _, model := range models {
		rows := make([]ScheduledRun, 0, perModel)
		for i := 0; i < warmupCount; i++ {
			req := pool[(i)%len(pool)]
			rows = append(rows, ScheduledRun{
				Track:            TrackLatency,
				Phase:            PhaseWarmup,
				Model:            model,
				RequestID:        req.RequestID,
				Prompt:           req.Prompt,
				GroundTruthLabel: req.GroundTruthLabel,
			})
		}
		for i := 0; i < measuredCount; i++ {
			req := pool[(warmupCount+i)%len(pool)]
			rows = append(rows, ScheduledRun{
				Track:            TrackLatency,
				Phase:            PhaseMeasured,
				Model:            model,
				RequestID:        req.RequestID,
				Prompt:           req.Prompt,
				GroundTruthLabel: req.GroundTruthLabel,
			})
		}
		byModel[model] = rows
	}

	schedule := make([]ScheduledRun, 0, len(models)*perModel)
	sequence := 0
	for round := 0; round < perModel; round++ {
		order := append([]string(nil), models...)
		roundRng := rand.New(rand.NewSource(seed + int64(round) + 1))
		roundRng.Shuffle(len(order), func(i, j int) {
			order[i], order[j] = order[j], order[i]
		})
		for _, model := range order {
			row := byModel[model][round]
			row.SequenceIndex = sequence
			schedule = append(schedule, row)
			sequence++
		}
	}

	return schedule, nil
}

func WriteRunLogCSV(path string, rows []RunLogEntry) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	w := csv.NewWriter(f)
	defer w.Flush()

	head := []string{
		"sequence_index",
		"model",
		"track",
		"request_id",
		"phase",
		"run_phase",
		"latency_ms",
		"status",
		"timeout_class",
		"malformed_retry_count",
		"seed",
		"worker_id",
		"error_code",
		"benchmark_mode",
		"mode_label",
		"model_viability_status",
		"viability_branch",
		"viable_model_count",
		"per_model_ac_status",
		"non_viable_reason",
		"no_prediction_reason",
		"timeout_rate_smoke",
	}
	if err := w.Write(head); err != nil {
		return err
	}

	for _, row := range rows {
		rec := []string{
			strconv.Itoa(row.SequenceIndex),
			row.Model,
			row.Track,
			row.RequestID,
			row.Phase,
			row.RunPhase,
			strconv.FormatInt(row.LatencyMS, 10),
			row.Status,
			row.TimeoutClass,
			strconv.Itoa(row.MalformedRetryCount),
			strconv.FormatInt(row.Seed, 10),
			row.WorkerID,
			row.ErrorCode,
			row.BenchmarkMode,
			row.ModeLabel,
			row.ModelViabilityStatus,
			row.ViabilityBranch,
			strconv.Itoa(row.ViableModelCount),
			row.PerModelACStatus,
			row.NonViableReason,
			row.NoPredictionReason,
			strconv.FormatFloat(row.TimeoutRateSmoke, 'f', 2, 64),
		}
		if err := w.Write(rec); err != nil {
			return err
		}
	}

	return w.Error()
}

func WriteRawPredictionsJSONL(path string, rows []RawPrediction) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	enc := json.NewEncoder(f)
	for _, row := range rows {
		if err := enc.Encode(row); err != nil {
			return err
		}
	}
	return nil
}

func WriteRuntimeProfileJSON(path string, profile RuntimeProfile) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(profile, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

func LoadDatasetJSONL(path string, frozen bool) (BenchmarkDataset, error) {
	type datasetJSONLRow struct {
		RequestID           string `json:"request_id"`
		Prompt              string `json:"prompt"`
		GroundTruthLabel    *int   `json:"ground_truth_label"`
		BinaryLabel         *int   `json:"binary_label"`
		URL                 string `json:"url"`
		VerifiedItemType    string `json:"verified_item_type"`
		VerifiedTitle       string `json:"verified_title"`
		VerifiedVendor      string `json:"verified_vendor"`
		VerifiedPrice       string `json:"verified_price"`
		VerifiedDescription string `json:"verified_description"`
	}

	f, err := os.Open(path)
	if err != nil {
		return BenchmarkDataset{}, newBenchmarkError(ErrNoGroundTruth, "dataset file unavailable", err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	rows := make([]BenchmarkRequest, 0)
	line := 0
	for scanner.Scan() {
		line++
		text := strings.TrimSpace(scanner.Text())
		if text == "" {
			continue
		}
		var row datasetJSONLRow
		if err := json.Unmarshal([]byte(text), &row); err != nil {
			return BenchmarkDataset{}, fmt.Errorf("decode dataset line %d: %w", line, err)
		}
		if strings.TrimSpace(row.RequestID) == "" {
			return BenchmarkDataset{}, fmt.Errorf("dataset line %d missing request_id", line)
		}

		label, hasLabel := 0, false
		if row.GroundTruthLabel != nil {
			label = *row.GroundTruthLabel
			hasLabel = true
		} else if row.BinaryLabel != nil {
			label = *row.BinaryLabel
			hasLabel = true
		}
		if !hasLabel {
			return BenchmarkDataset{}, fmt.Errorf("dataset line %d missing ground_truth_label/binary_label", line)
		}

		prompt := strings.TrimSpace(row.Prompt)
		if prompt == "" {
			title := strings.TrimSpace(row.VerifiedTitle)
			description := strings.TrimSpace(row.VerifiedDescription)
			url := strings.TrimSpace(row.URL)
			parts := make([]string, 0, 3)
			if title != "" {
				parts = append(parts, title)
			}
			if description != "" {
				parts = append(parts, description)
			}
			if url != "" {
				parts = append(parts, "URL: "+url)
			}
			prompt = strings.TrimSpace(strings.Join(parts, "\n"))
		}
		if prompt == "" {
			return BenchmarkDataset{}, fmt.Errorf("dataset line %d missing prompt", line)
		}

		extraction := map[string]string{
			"verified_item_type":   row.VerifiedItemType,
			"verified_title":       row.VerifiedTitle,
			"verified_vendor":      row.VerifiedVendor,
			"verified_price":       row.VerifiedPrice,
			"verified_description": row.VerifiedDescription,
		}

		rows = append(rows, BenchmarkRequest{
			RequestID:             strings.TrimSpace(row.RequestID),
			Prompt:                prompt,
			GroundTruthLabel:      label,
			GroundTruthExtraction: extraction,
		})
	}
	if err := scanner.Err(); err != nil {
		return BenchmarkDataset{}, err
	}
	return BenchmarkDataset{Frozen: frozen, Requests: rows}, nil
}

func LoadProtocolConfig(planDir string) (ProtocolConfig, error) {
	runtimePath := filepath.Join(planDir, "runtime_protocol.yaml")
	manifestPath := filepath.Join(planDir, "benchmark_manifest.json")
	clarificationPath := filepath.Join(planDir, "clarification_gate.yaml")
	decisionPath := filepath.Join(planDir, "decision_record.yaml")
	modeGatePath := filepath.Join(planDir, "benchmark_mode_gate.yaml")
	modeEnvPath := filepath.Join(planDir, "benchmark_mode.env")
	viabilityGatePath := filepath.Join(planDir, "model_viability_gate.yaml")
	infraReadinessPath := filepath.Join(planDir, "infra_readiness.yaml")
	evalSubsetManifestPath := filepath.Join(planDir, "eval_subset_manifest.yaml")
	evalSubsetChecksPath := filepath.Join(planDir, "eval_subset_checks.yaml")

	type runtimeProtocolDoc struct {
		FrozenModels     []string `yaml:"frozen_models"`
		TwoTrackContract struct {
			LatencyTrack struct {
				WarmupCountPerModel   int `yaml:"warmup_count_per_model"`
				MeasuredCountPerModel int `yaml:"measured_count_per_model"`
			} `yaml:"latency_track"`
		} `yaml:"two_track_contract"`
		DeterministicRuntime struct {
			Inference struct {
				Temperature float64 `yaml:"temperature"`
				TopP        float64 `yaml:"top_p"`
			} `yaml:"inference"`
			TimeoutPolicySeconds struct {
				Classifier int `yaml:"classifier"`
				Chunk      int `yaml:"chunk"`
			} `yaml:"timeout_policy_seconds"`
			MalformedOutputRetry struct {
				MaxRetries int `yaml:"max_retries"`
			} `yaml:"malformed_output_retry"`
		} `yaml:"deterministic_runtime"`
	}

	type manifestDoc struct {
		DeterministicRuntime struct {
			Seed int64 `json:"seed"`
		} `json:"deterministic_runtime"`
	}

	type clarificationGateDoc struct {
		Status                  string `yaml:"status"`
		BlockingUnresolvedCount int    `yaml:"blocking_unresolved_count"`
	}

	type decisionRecordDoc struct {
		BlockingClarifications map[string]struct {
			ResolvedValue interface{} `yaml:"resolved_value"`
		} `yaml:"blocking_clarifications"`
	}

	type modeGateDoc struct {
		Mode                       string `yaml:"mode"`
		DefaultMode                string `yaml:"default_mode"`
		AllowPilotOverrideRequired bool   `yaml:"allow_pilot_override_required"`
		PilotOnly                  bool   `yaml:"pilot_only"`
		SourceEvalSubsetHash       string `yaml:"source_eval_subset_hash"`
		SourceEvaluatedAt          string `yaml:"source_evaluated_at"`
	}

	type evalSubsetManifestDoc struct {
		Artifacts struct {
			CSV struct {
				SHA256 string `yaml:"sha256"`
			} `yaml:"csv"`
		} `yaml:"artifacts"`
	}

	type evalSubsetChecksDoc struct {
		GeneratedAt string `yaml:"generated_at"`
	}

	type viabilityGateDoc struct {
		RequiredModels   []string `yaml:"required_models"`
		ViableModelCount int      `yaml:"viable_model_count"`
		ViabilityBranch  string   `yaml:"viability_branch"`
		ReadinessPass    bool     `yaml:"readiness_pass"`
		ModeGateSnapshot struct {
			Mode                       string `yaml:"mode"`
			AllowPilotOverrideRequired bool   `yaml:"allow_pilot_override_required"`
		} `yaml:"mode_gate_snapshot"`
		PerModel []ModelViability `yaml:"per_model"`
	}

	type infraReadinessDoc struct {
		GateStatus string `yaml:"gate_status"`
	}

	var runtime runtimeProtocolDoc
	if err := readYAML(runtimePath, &runtime); err != nil {
		return ProtocolConfig{}, err
	}
	if err := validateFrozenModels(runtime.FrozenModels); err != nil {
		return ProtocolConfig{}, err
	}

	var gate clarificationGateDoc
	if err := readYAML(clarificationPath, &gate); err != nil {
		return ProtocolConfig{}, err
	}
	if gate.Status != "pass" || gate.BlockingUnresolvedCount > 0 {
		return ProtocolConfig{}, fmt.Errorf("clarification gate failed: status=%s blocking_unresolved_count=%d", gate.Status, gate.BlockingUnresolvedCount)
	}

	var decision decisionRecordDoc
	if err := readYAML(decisionPath, &decision); err != nil {
		return ProtocolConfig{}, err
	}
	for _, key := range []string{"NC-1", "NC-2", "NC-3"} {
		v, ok := decision.BlockingClarifications[key]
		if !ok || v.ResolvedValue == nil {
			return ProtocolConfig{}, fmt.Errorf("decision record missing resolved value for %s", key)
		}
	}

	var modeGate modeGateDoc
	if err := readYAML(modeGatePath, &modeGate); err != nil {
		return ProtocolConfig{}, err
	}
	if err := validateCanonicalMode("benchmark_mode_gate.mode", modeGate.Mode); err != nil {
		return ProtocolConfig{}, err
	}
	if err := validateCanonicalMode("benchmark_mode_gate.default_mode", modeGate.DefaultMode); err != nil {
		return ProtocolConfig{}, err
	}
	if modeGate.DefaultMode != ModeDecisionGrade {
		return ProtocolConfig{}, fmt.Errorf("benchmark_mode_gate.default_mode must be %s for fail-closed default", ModeDecisionGrade)
	}
	if modeGate.AllowPilotOverrideRequired != true {
		return ProtocolConfig{}, errors.New("benchmark_mode_gate.allow_pilot_override_required must be true")
	}
	if modeGate.PilotOnly != (modeGate.Mode == ModePilotOnly) {
		return ProtocolConfig{}, fmt.Errorf("benchmark_mode_gate.pilot_only must match mode=%s", modeGate.Mode)
	}

	var evalSubsetManifest evalSubsetManifestDoc
	if err := readYAML(evalSubsetManifestPath, &evalSubsetManifest); err != nil {
		return ProtocolConfig{}, err
	}
	manifestHash := strings.TrimSpace(evalSubsetManifest.Artifacts.CSV.SHA256)
	if manifestHash == "" {
		return ProtocolConfig{}, errors.New("eval_subset_manifest.artifacts.csv.sha256 must be set")
	}

	var evalSubsetChecks evalSubsetChecksDoc
	if err := readYAML(evalSubsetChecksPath, &evalSubsetChecks); err != nil {
		return ProtocolConfig{}, err
	}
	checksGeneratedAt := strings.TrimSpace(evalSubsetChecks.GeneratedAt)
	if checksGeneratedAt == "" {
		return ProtocolConfig{}, errors.New("eval_subset_checks.generated_at must be set")
	}

	gateHash := strings.TrimSpace(modeGate.SourceEvalSubsetHash)
	if gateHash == "" {
		return ProtocolConfig{}, errors.New("benchmark_mode_gate.source_eval_subset_hash must be set")
	}
	gateEvaluatedAt := strings.TrimSpace(modeGate.SourceEvaluatedAt)
	if gateEvaluatedAt == "" {
		return ProtocolConfig{}, errors.New("benchmark_mode_gate.source_evaluated_at must be set")
	}
	if gateHash != manifestHash {
		return ProtocolConfig{}, fmt.Errorf("benchmark_mode_gate.source_eval_subset_hash mismatch: gate=%s manifest=%s", gateHash, manifestHash)
	}
	if gateEvaluatedAt != checksGeneratedAt {
		return ProtocolConfig{}, fmt.Errorf("benchmark_mode_gate.source_evaluated_at mismatch: gate=%s checks=%s", gateEvaluatedAt, checksGeneratedAt)
	}

	modeEnv, err := readEnvFile(modeEnvPath)
	if err != nil {
		return ProtocolConfig{}, err
	}
	envDefaultMode, ok := modeEnv["BENCHMARK_MODE_DEFAULT"]
	if !ok {
		return ProtocolConfig{}, errors.New("benchmark_mode.env missing BENCHMARK_MODE_DEFAULT")
	}
	if err := validateCanonicalMode("benchmark_mode.env BENCHMARK_MODE_DEFAULT", envDefaultMode); err != nil {
		return ProtocolConfig{}, err
	}
	if envDefaultMode != ModeDecisionGrade {
		return ProtocolConfig{}, fmt.Errorf("benchmark_mode.env BENCHMARK_MODE_DEFAULT must be %s for fail-closed default", ModeDecisionGrade)
	}

	envMode, ok := modeEnv["BENCHMARK_MODE"]
	if !ok {
		return ProtocolConfig{}, errors.New("benchmark_mode.env missing BENCHMARK_MODE")
	}
	if err := validateCanonicalMode("benchmark_mode.env BENCHMARK_MODE", envMode); err != nil {
		return ProtocolConfig{}, err
	}
	if envMode != modeGate.Mode {
		return ProtocolConfig{}, fmt.Errorf("benchmark_mode mismatch between gate (%s) and env (%s)", modeGate.Mode, envMode)
	}

	envPilotRequired, ok := modeEnv["ALLOW_PILOT_OVERRIDE_REQUIRED"]
	if !ok {
		return ProtocolConfig{}, errors.New("benchmark_mode.env missing ALLOW_PILOT_OVERRIDE_REQUIRED")
	}
	pilotRequired, err := parseStrictBool("benchmark_mode.env ALLOW_PILOT_OVERRIDE_REQUIRED", envPilotRequired)
	if err != nil {
		return ProtocolConfig{}, err
	}
	if !pilotRequired {
		return ProtocolConfig{}, errors.New("benchmark_mode.env ALLOW_PILOT_OVERRIDE_REQUIRED must be true")
	}

	envHash, ok := modeEnv["SOURCE_EVAL_SUBSET_HASH"]
	if !ok {
		return ProtocolConfig{}, errors.New("benchmark_mode.env missing SOURCE_EVAL_SUBSET_HASH")
	}
	envEvalAt, ok := modeEnv["SOURCE_EVALUATED_AT"]
	if !ok {
		return ProtocolConfig{}, errors.New("benchmark_mode.env missing SOURCE_EVALUATED_AT")
	}
	if envHash != gateHash {
		return ProtocolConfig{}, fmt.Errorf("benchmark_mode.env SOURCE_EVAL_SUBSET_HASH mismatch: env=%s gate=%s", envHash, gateHash)
	}
	if envEvalAt != gateEvaluatedAt {
		return ProtocolConfig{}, fmt.Errorf("benchmark_mode.env SOURCE_EVALUATED_AT mismatch: env=%s gate=%s", envEvalAt, gateEvaluatedAt)
	}

	var viabilityGate viabilityGateDoc
	if err := readYAML(viabilityGatePath, &viabilityGate); err != nil {
		return ProtocolConfig{}, err
	}
	if err := validateFrozenModels(viabilityGate.RequiredModels); err != nil {
		return ProtocolConfig{}, fmt.Errorf("model_viability_gate required_models invalid: %w", err)
	}
	if !viabilityGate.ReadinessPass {
		return ProtocolConfig{}, errors.New("model_viability_gate.readiness_pass must be true")
	}
	if strings.TrimSpace(viabilityGate.ModeGateSnapshot.Mode) != modeGate.Mode {
		return ProtocolConfig{}, fmt.Errorf("model_viability_gate mode snapshot mismatch: gate=%s benchmark_mode_gate=%s", viabilityGate.ModeGateSnapshot.Mode, modeGate.Mode)
	}
	if viabilityGate.ModeGateSnapshot.AllowPilotOverrideRequired != modeGate.AllowPilotOverrideRequired {
		return ProtocolConfig{}, errors.New("model_viability_gate allow_pilot_override_required mismatch")
	}
	if err := validateViabilityBranch(viabilityGate.ViableModelCount, strings.TrimSpace(viabilityGate.ViabilityBranch)); err != nil {
		return ProtocolConfig{}, err
	}

	viabilityByModel := make(map[string]ModelViability, len(viabilityGate.PerModel))
	for _, item := range viabilityGate.PerModel {
		name := strings.TrimSpace(item.Model)
		if name == "" {
			continue
		}
		viabilityByModel[name] = item
	}
	for _, required := range runtime.FrozenModels {
		if _, ok := viabilityByModel[required]; !ok {
			return ProtocolConfig{}, fmt.Errorf("model_viability_gate missing per_model entry for %s", required)
		}
	}

	var infraReadiness infraReadinessDoc
	if err := readYAML(infraReadinessPath, &infraReadiness); err != nil {
		return ProtocolConfig{}, err
	}
	if strings.TrimSpace(strings.ToLower(infraReadiness.GateStatus)) != "pass" {
		return ProtocolConfig{}, fmt.Errorf("infra_readiness gate_status must be pass, got %q", infraReadiness.GateStatus)
	}

	if modeGate.Mode == ModePilotOnly {
		runtimeOverride := strings.TrimSpace(os.Getenv("ALLOW_PILOT_OVERRIDE"))
		if runtimeOverride != "true" {
			return ProtocolConfig{}, errors.New("benchmark mode pilot_only requires explicit runtime ALLOW_PILOT_OVERRIDE=true")
		}
	}

	seed := defaultSeed
	var manifest manifestDoc
	if err := readJSON(manifestPath, &manifest); err == nil && manifest.DeterministicRuntime.Seed != 0 {
		seed = manifest.DeterministicRuntime.Seed
	}

	cfg := ProtocolConfig{
		Models:                append([]string(nil), runtime.FrozenModels...),
		BenchmarkMode:         modeGate.Mode,
		ViabilityBranch:       viabilityGate.ViabilityBranch,
		ViableModelCount:      viabilityGate.ViableModelCount,
		ModelViability:        viabilityByModel,
		Temperature:           runtime.DeterministicRuntime.Inference.Temperature,
		TopP:                  runtime.DeterministicRuntime.Inference.TopP,
		Seed:                  seed,
		WarmupCountPerModel:   runtime.TwoTrackContract.LatencyTrack.WarmupCountPerModel,
		MeasuredCountPerModel: runtime.TwoTrackContract.LatencyTrack.MeasuredCountPerModel,
		ClassifierTimeoutSec:  runtime.DeterministicRuntime.TimeoutPolicySeconds.Classifier,
		ChunkTimeoutSec:       runtime.DeterministicRuntime.TimeoutPolicySeconds.Chunk,
		MaxMalformedRetries:   runtime.DeterministicRuntime.MalformedOutputRetry.MaxRetries,
		SupportedFields:       append([]string(nil), SupportedExtractionFields...),
	}

	if err := ValidateRunCounts(cfg); err != nil {
		return ProtocolConfig{}, err
	}
	if err := ValidateExtractionSchema(cfg.SupportedFields); err != nil {
		return ProtocolConfig{}, err
	}

	return cfg, nil
}

func validateFrozenModels(models []string) error {
	got := append([]string(nil), models...)
	sort.Strings(got)
	expected := append([]string(nil), RequiredModels...)
	sort.Strings(expected)
	if len(got) != len(expected) {
		return fmt.Errorf("frozen model list mismatch: expected %v, got %v", expected, got)
	}
	for i := range expected {
		if got[i] != expected[i] {
			return fmt.Errorf("frozen model list mismatch: expected %v, got %v", expected, got)
		}
	}
	return nil
}

func validateViabilityBranch(viableModelCount int, branch string) error {
	branch = strings.TrimSpace(branch)
	if branch == "" {
		return errors.New("model_viability_gate.viability_branch must be set")
	}

	expected := ""
	switch {
	case viableModelCount == 0:
		expected = "infeasible_on_current_hardware"
	case viableModelCount == 1:
		expected = "no_comparative_recommendation_pilot_or_no_go_only"
	default:
		expected = "comparative_rule_allowed"
	}

	if branch != expected {
		return fmt.Errorf("model_viability_gate.viability_branch mismatch: count=%d expected=%s got=%s", viableModelCount, expected, branch)
	}
	return nil
}

func readYAML(path string, out interface{}) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if err := yaml.Unmarshal(b, out); err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	return nil
}

func readJSON(path string, out interface{}) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, out); err != nil {
		return err
	}
	return nil
}

func validateCanonicalMode(field, mode string) error {
	mode = strings.TrimSpace(mode)
	if mode != ModeDecisionGrade && mode != ModePilotOnly {
		return fmt.Errorf("%s must be one of [%s,%s], got %q", field, ModeDecisionGrade, ModePilotOnly, mode)
	}
	return nil
}

func readEnvFile(path string) (map[string]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	values := map[string]string{}
	lines := strings.Split(string(b), "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		idx := strings.Index(trimmed, "=")
		if idx <= 0 {
			return nil, fmt.Errorf("parse %s line %d: expected KEY=VALUE", path, i+1)
		}
		key := strings.TrimSpace(trimmed[:idx])
		value := strings.TrimSpace(trimmed[idx+1:])
		if key == "" {
			return nil, fmt.Errorf("parse %s line %d: empty key", path, i+1)
		}
		values[key] = strings.Trim(strings.TrimSpace(value), "\"")
	}

	return values, nil
}

func parseStrictBool(field, raw string) (bool, error) {
	value := strings.TrimSpace(strings.ToLower(raw))
	switch value {
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, fmt.Errorf("%s must be true or false, got %q", field, raw)
	}
}

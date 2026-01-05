package llmanalyzer

// Input represents the extracted data to be analyzed
type Input struct {
	ExtractedAt string   `json:"extracted_at"`
	SourceFile  string   `json:"source_file"`
	Threads     []Thread `json:"threads"`
}

type Thread struct {
	ThreadTitle      string           `json:"thread_title"`
	ServiceProvider  ServiceProvider  `json:"service_provider"`
	SupportingPosts  []SupportingPost `json:"supporting_posts"`
	ThreatLevel      string           `json:"threat_level"`
	Classification   []string         `json:"classification"`
}

type ServiceProvider struct {
	Author      string    `json:"author"`
	PostID      string    `json:"post_id"`
	Contacts    []Contact `json:"contacts"`
	Pricing     []Pricing `json:"pricing"`
	Services    []string  `json:"services"`
	Targets     []string  `json:"targets"`
	PostCount   int       `json:"post_count"`
	Confidence  string    `json:"confidence"`
}

type Contact struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

type Pricing struct {
	Duration string `json:"duration"`
	Price    string `json:"price"`
	Currency string `json:"currency"`
}

type SupportingPost struct {
	Author    string `json:"author"`
	PostID    string `json:"post_id"`
	Type      string `json:"type"`
	Sentiment string `json:"sentiment"`
}

// Output represents the LLM-enriched analysis
type Output struct {
	AnalyzedAt string          `json:"analyzed_at"`
	SourceFile string          `json:"source_file"`
	Threads    []EnrichedThread `json:"threads"`
}

type EnrichedThread struct {
	ThreadTitle      string           `json:"thread_title"`
	ServiceProvider  ServiceProvider  `json:"service_provider"`
	SupportingPosts  []SupportingPost `json:"supporting_posts"`
	ThreatLevel      string           `json:"threat_level"`
	Classification   []string         `json:"classification"`
	
	// LLM-enhanced fields
	LLMAnalysis      LLMAnalysis      `json:"llm_analysis"`
}

type LLMAnalysis struct {
	IntentAnalysis       string   `json:"intent_analysis"`
	TrustIndicators      []string `json:"trust_indicators"`
	RedFlags             []string `json:"red_flags"`
	CommunicationStyle   string   `json:"communication_style"`
	ImpliedCapabilities  []string `json:"implied_capabilities"`
	NetworkIndicators    []string `json:"network_indicators"`
	TTPsIdentified       []string `json:"ttps_identified"` // Tactics, Techniques, and Procedures
	ConfidenceScore      float64  `json:"confidence_score"`
	RecommendedActions   []string `json:"recommended_actions"`
}

// OllamaRequest represents a request to Ollama API
type OllamaRequest struct {
	Model  string `json:"model"`
	Prompt string `json:"prompt"`
	Stream bool   `json:"stream"`
	Format string `json:"format,omitempty"`
}

// OllamaResponse represents the response from Ollama API
type OllamaResponse struct {
	Model     string `json:"model"`
	CreatedAt string `json:"created_at"`
	Response  string `json:"response"`
	Done      bool   `json:"done"`
}

package translator

// TranslateJob is the payload pushed to the translate queue.
type TranslateJob struct {
	URL string `json:"url"`
}

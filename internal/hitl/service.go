package hitl

import (
	"fmt"
	"strings"
)

func ValidateReview(in ReviewUpsertRequest) error {
	if strings.TrimSpace(in.URL) == "" {
		return fmt.Errorf("url is required")
	}
	if in.ExtractedAt.IsZero() {
		return fmt.Errorf("extracted_at is required")
	}
	if strings.TrimSpace(in.AnalystID) == "" {
		return fmt.Errorf("analyst_id is required")
	}
	if _, ok := AllowedLabels[in.Label]; !ok {
		return fmt.Errorf("invalid label: %s", in.Label)
	}
	if in.Label == "Other" && strings.TrimSpace(in.Note) == "" {
		return fmt.Errorf("note is required when label is Other")
	}
	return nil
}

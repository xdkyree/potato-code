package textutil

import (
	"sort"
	"strings"
)

// Interval represents a text range
type Interval struct {
	Start int
	End   int
}

// SmartChunk represents a context-aware chunk of text
type SmartChunk struct {
	Start int    // Starting index in original text
	End   int    // Ending index in original text
	Text  string // The actual text content
}

// CreateSmartContextChunks generates context-aware chunks around important locations
// Parameters:
//   - text: The full text content
//   - locations: Indices of important content (IOCs, keywords, etc.)
//   - windowSize: Characters before/after each location (default: 2000)
//   - maxChunkSize: Maximum size of merged chunk (default: 5000)
//
// Returns: List of non-overlapping, context-aware chunks
func CreateSmartContextChunks(text string, locations []int, windowSize, maxChunkSize int) []SmartChunk {
	if len(text) == 0 {
		return nil
	}

	// Default parameters
	if windowSize == 0 {
		windowSize = 2000
	}
	if maxChunkSize == 0 {
		maxChunkSize = 5000
	}

	// If no locations provided, return first chunk up to maxChunkSize
	if len(locations) == 0 {
		endIdx := min(len(text), maxChunkSize-1000) // Use slightly less for safety
		snappedEnd := snapToNewline(text, endIdx, true)
		return []SmartChunk{
			{
				Start: 0,
				End:   snappedEnd,
				Text:  text[0:snappedEnd],
			},
		}
	}

	// Step 1: Sort locations and deduplicate
	sort.Ints(locations)
	textLen := len(text)

	// Remove duplicates and invalid locations
	uniqueLocs := make([]int, 0, len(locations))
	lastLoc := -1
	for _, loc := range locations {
		if loc >= 0 && loc < textLen && loc != lastLoc {
			uniqueLocs = append(uniqueLocs, loc)
			lastLoc = loc
		}
	}

	if len(uniqueLocs) == 0 {
		// Fallback if all locations were invalid
		endIdx := min(len(text), maxChunkSize-1000)
		snappedEnd := snapToNewline(text, endIdx, true)
		return []SmartChunk{
			{
				Start: 0,
				End:   snappedEnd,
				Text:  text[0:snappedEnd],
			},
		}
	}

	// Step 2: Cluster nearby locations (within 800 chars = significant reduction of overlaps)
	clusters := clusterLocations(uniqueLocs, 800)

	// Step 3: Create intervals around each cluster (not individual locations!)
	intervals := make([]Interval, 0, len(clusters))

	for _, cluster := range clusters {
		// Find min and max of cluster
		minLoc := cluster[0]
		maxLoc := cluster[len(cluster)-1]

		// Create window around the entire cluster
		start := max(0, minLoc-windowSize)
		end := min(textLen, maxLoc+windowSize)

		// Ensure chunk doesn't exceed max size
		if end-start > maxChunkSize {
			// Shrink window to fit within maxChunkSize
			excess := (end - start) - maxChunkSize
			start += excess / 2
			end -= excess / 2
		}

		intervals = append(intervals, Interval{Start: start, End: end})
	}

	// Step 4: Merge any remaining overlaps
	merged := mergeIntervalsAggressively(intervals, maxChunkSize)

	// Step 5: Limit total number of chunks to avoid token explosion
	if len(merged) > 20 {
		// Keep first 10 and last 10 chunks, or distribute evenly
		merged = selectRepresentativeChunks(merged, 20)
	}

	// Step 5: Limit total number of chunks to avoid token explosion
	if len(merged) > 20 {
		// Keep first 10 and last 10 chunks, or distribute evenly
		merged = selectRepresentativeChunks(merged, 20)
	}

	// Step 6: Convert to SmartChunks with boundary snapping
	chunks := make([]SmartChunk, 0, len(merged))

	for _, interval := range merged {
		// Snap to nearest newlines
		snappedStart := snapToNewline(text, interval.Start, false)
		snappedEnd := snapToNewline(text, interval.End, true)

		// Ensure we don't exceed maxChunkSize after snapping
		if snappedEnd-snappedStart > maxChunkSize {
			// If snapping caused overflow, use original boundaries
			snappedStart = interval.Start
			snappedEnd = interval.End
		}

		chunks = append(chunks, SmartChunk{
			Start: snappedStart,
			End:   snappedEnd,
			Text:  text[snappedStart:snappedEnd],
		})
	}

	return chunks
}

// clusterLocations groups locations that are close together
// Locations within 'maxDistance' of each other are grouped into the same cluster
func clusterLocations(locations []int, maxDistance int) [][]int {
	if len(locations) == 0 {
		return nil
	}

	clusters := make([][]int, 0)
	currentCluster := []int{locations[0]}

	for i := 1; i < len(locations); i++ {
		if locations[i]-locations[i-1] <= maxDistance {
			// Close enough - add to current cluster
			currentCluster = append(currentCluster, locations[i])
		} else {
			// Too far - start new cluster
			clusters = append(clusters, currentCluster)
			currentCluster = []int{locations[i]}
		}
	}

	// Don't forget the last cluster
	clusters = append(clusters, currentCluster)

	return clusters
}

// mergeIntervalsAggressively merges overlapping intervals more aggressively
// Still respects maxChunkSize but tries harder to reduce chunk count
func mergeIntervalsAggressively(intervals []Interval, maxChunkSize int) []Interval {
	if len(intervals) == 0 {
		return nil
	}

	// Sort by start position
	sort.Slice(intervals, func(i, j int) bool {
		return intervals[i].Start < intervals[j].Start
	})

	merged := make([]Interval, 0)
	current := intervals[0]

	for i := 1; i < len(intervals); i++ {
		next := intervals[i]

		// Check if intervals overlap or are very close (within 500 chars)
		if next.Start <= current.End+500 {
			// They overlap or are close - try to merge
			potentialEnd := max(current.End, next.End)
			potentialLength := potentialEnd - current.Start

			if potentialLength <= maxChunkSize {
				// Safe to merge
				current.End = potentialEnd
			} else {
				// Would exceed limit - finalize current and start new
				merged = append(merged, current)
				current = next
			}
		} else {
			// Too far apart - finalize current and start new
			merged = append(merged, current)
			current = next
		}
	}

	// Don't forget the last interval
	merged = append(merged, current)

	return merged
}

// selectRepresentativeChunks reduces chunk count by selecting representative chunks
// Prioritizes beginning and end of document, plus evenly distributed middle chunks
func selectRepresentativeChunks(intervals []Interval, maxCount int) []Interval {
	if len(intervals) <= maxCount {
		return intervals
	}

	// Take first 40% and last 40% of maxCount, distribute rest evenly
	firstCount := maxCount * 2 / 5
	lastCount := maxCount * 2 / 5
	middleCount := maxCount - firstCount - lastCount

	selected := make([]Interval, 0, maxCount)

	// First chunks
	for i := 0; i < firstCount && i < len(intervals); i++ {
		selected = append(selected, intervals[i])
	}

	// Middle chunks (evenly distributed)
	if middleCount > 0 && len(intervals) > firstCount+lastCount {
		middleStart := firstCount
		middleEnd := len(intervals) - lastCount
		step := (middleEnd - middleStart) / middleCount
		if step < 1 {
			step = 1
		}
		for i := 0; i < middleCount; i++ {
			idx := middleStart + i*step
			if idx < middleEnd {
				selected = append(selected, intervals[idx])
			}
		}
	}

	// Last chunks
	startIdx := len(intervals) - lastCount
	if startIdx < 0 {
		startIdx = 0
	}
	for i := startIdx; i < len(intervals); i++ {
		selected = append(selected, intervals[i])
	}

	return selected
}

// snapToNewline adjusts an index to the nearest newline
// If forward=true, snaps forward; if false, snaps backward
func snapToNewline(text string, index int, forward bool) int {
	if index <= 0 {
		return 0
	}
	if index >= len(text) {
		return len(text)
	}

	// Search distance (don't search more than 200 chars)
	maxSearch := 200

	if forward {
		// Snap forward to next newline
		for i := 0; i < maxSearch && index+i < len(text); i++ {
			if text[index+i] == '\n' {
				return index + i + 1 // Include the newline
			}
		}
		// If no newline found, return original
		return index
	} else {
		// Snap backward to previous newline
		for i := 0; i < maxSearch && index-i >= 0; i++ {
			if text[index-i] == '\n' {
				return index - i + 1 // Start after the newline
			}
		}
		// If no newline found, return original
		return index
	}
}

// FindIOCLocations searches text for IOC patterns and returns their locations
// This is a lightweight function to find approximate locations without full regex extraction
// Uses WORD BOUNDARIES to avoid matching keywords inside base64 strings or random text
func FindIOCLocations(text string, keywords []string) []int {
	locations := make([]int, 0)
	textLower := strings.ToLower(text)

	// Find keyword locations with word boundaries
	for _, keyword := range keywords {
		keywordLower := strings.ToLower(keyword)
		index := 0

		for {
			pos := strings.Index(textLower[index:], keywordLower)
			if pos == -1 {
				break
			}

			actualPos := index + pos

			// Check word boundaries to avoid matching inside longer strings
			isWordStart := actualPos == 0 || !isWordChar(rune(textLower[actualPos-1]))
			isWordEnd := actualPos+len(keywordLower) >= len(textLower) ||
				!isWordChar(rune(textLower[actualPos+len(keywordLower)]))

			if isWordStart && isWordEnd {
				locations = append(locations, actualPos)
			}

			index = actualPos + len(keywordLower)
		}
	}

	// Simple pattern matching for common IOC formats
	// Bitcoin addresses (rough pattern)
	bitcoinPattern := []string{"1", "3", "bc1"}
	for _, prefix := range bitcoinPattern {
		index := 0
		for {
			pos := strings.Index(text[index:], prefix)
			if pos == -1 {
				break
			}
			actualPos := index + pos
			// Check if it looks like a bitcoin address (alphanumeric, reasonable length)
			if actualPos+26 <= len(text) {
				segment := text[actualPos : actualPos+26]
				if isAlphanumericString(segment) {
					locations = append(locations, actualPos)
				}
			}
			index = actualPos + 1
		}
	}

	// IP addresses (rough pattern)
	for i := 0; i < len(text)-7; i++ {
		if text[i] >= '0' && text[i] <= '9' {
			// Potential IP start
			end := i
			dotCount := 0
			for end < len(text) && (text[end] >= '0' && text[end] <= '9' || text[end] == '.') {
				if text[end] == '.' {
					dotCount++
				}
				end++
			}
			if dotCount == 3 {
				locations = append(locations, i)
			}
		}
	}

	return locations
}

// isWordChar checks if a rune is a word character (alphanumeric or underscore ONLY)
// Hyphens are NOT word chars, so they act as boundaries (e.g., "anti-ddos" matches "ddos")
func isWordChar(r rune) bool {
	return (r >= 'a' && r <= 'z') ||
		(r >= 'A' && r <= 'Z') ||
		(r >= '0' && r <= '9') ||
		r == '_'
}

// isAlphanumericString checks if string contains only alphanumeric characters
func isAlphanumericString(s string) bool {
	for _, c := range s {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')) {
			return false
		}
	}
	return true
}

// min returns the minimum of two integers
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// max returns the maximum of two integers
func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

package contenthash

import (
"fmt"
"hash/fnv"
"regexp"
"strings"
)

var (
urlPattern   = regexp.MustCompile(`https?://[^\s]+`)
tagPattern   = regexp.MustCompile(`<[^>]+>`)
spacePattern = regexp.MustCompile(`\s+`)
)

var stopwords = map[string]bool{
"the": true, "and": true, "for": true, "with": true, "this": true,
"that": true, "from": true, "was": true, "are": true, "been": true,
"have": true, "has": true, "had": true, "will": true, "can": true,
"but": true, "not": true, "you": true, "all": true, "were": true,
"when": true, "there": true, "use": true, "how": true, "said": true,
"each": true, "she": true, "which": true, "their": true, "time": true,
"out": true, "many": true, "then": true, "them": true, "would": true,
"like": true, "him": true, "into": true, "could": true, "more": true,
}

// SimHash is a 64-bit similarity hash. Similar documents have similar hash values
// (measured by Hamming distance), enabling detection of near-duplicates and mirrors.
type SimHash uint64

type weightVector [64]int

// GenerateSimHash creates a SimHash from text content.
func GenerateSimHash(text string) SimHash {
normalized := normalizeText(text)
features := extractFeatures(normalized)
return computeSimHash(features)
}

// GenerateContentHash creates a compact content-based hash string for use as a Redis key.
// Format: "simhash:<16-char-hex>"
func GenerateContentHash(content string) string {
return "simhash:" + GenerateSimHash(content).String()
}

func (s SimHash) String() string {
return fmt.Sprintf("%016x", uint64(s))
}

func normalizeText(text string) string {
text = strings.ToLower(text)
text = urlPattern.ReplaceAllString(text, "")
text = tagPattern.ReplaceAllString(text, " ")
text = spacePattern.ReplaceAllString(text, " ")
return strings.TrimSpace(text)
}

func extractFeatures(text string) map[string]int {
features := make(map[string]int)
tokens := strings.Fields(text)

var filtered []string
for _, token := range tokens {
if len(token) > 2 && !stopwords[token] {
filtered = append(filtered, token)
}
}

for _, token := range filtered {
features[token]++
}
for i := 0; i < len(filtered)-1; i++ {
features[filtered[i]+" "+filtered[i+1]]++
}
for i := 0; i < len(filtered)-2; i++ {
features[filtered[i]+" "+filtered[i+1]+" "+filtered[i+2]]++
}
// Skip-grams: non-contiguous pairs to reduce order sensitivity
for i := 0; i < len(filtered)-2; i++ {
features[filtered[i]+"~"+filtered[i+2]]++
}

return features
}

func computeSimHash(features map[string]int) SimHash {
var v weightVector
for feature, weight := range features {
h := hashFeature(feature)
for i := 0; i < 64; i++ {
if (h>>uint(i))&1 == 1 {
v[i] += weight
} else {
v[i] -= weight
}
}
}
var simhash SimHash
for i := 0; i < 64; i++ {
if v[i] > 0 {
simhash |= (1 << uint(i))
}
}
return simhash
}

func hashFeature(feature string) uint64 {
h := fnv.New64a()
h.Write([]byte(feature))
return h.Sum64()
}

package voice

import (
	"math"
	"strings"
	"unicode"
)

// DefaultCorrectionThreshold is the minimum combined edit + phonetic score
// required to replace a mangled span with a vocabulary term.
const DefaultCorrectionThreshold = 0.78

// TermCorrector fuzzy-matches STT transcripts against cluster and technical
// vocabulary using normalized Levenshtein distance and phonetic matching.
type TermCorrector struct {
	vocab     Vocabulary
	entries   []vocabEntry
	threshold float64
}

type vocabEntry struct {
	term string
	norm string
	phon string
}

// NewTermCorrector builds a Corrector from vocab with the given confidence
// threshold (DefaultCorrectionThreshold if <= 0).
func NewTermCorrector(vocab Vocabulary, threshold float64) *TermCorrector {
	if threshold <= 0 {
		threshold = DefaultCorrectionThreshold
	}
	terms := vocab.AllTerms()
	entries := make([]vocabEntry, 0, len(terms))
	for _, t := range terms {
		norm := normalizeAlphaNum(t)
		if norm == "" {
			continue
		}
		entries = append(entries, vocabEntry{
			term: t,
			norm: norm,
			phon: phoneticKey(t),
		})
	}
	return &TermCorrector{vocab: vocab, entries: entries, threshold: threshold}
}

// Hints returns up to 50 vocabulary terms to pass to HintableSTT providers.
func (c *TermCorrector) Hints() []string {
	return c.vocab.PromptHints(50)
}

type tokenSpan struct {
	raw   string // original word without trailing punctuation
	start int    // byte start in original text
	end   int    // byte end of raw word (before trailing punctuation)
	ascii bool
}

// stopWords never start or end a multi-word technical span (e.g. "in", "the", "pod").
var stopWords = map[string]bool{
	"a": true, "an": true, "the": true, "is": true, "are": true, "was": true,
	"were": true, "be": true, "been": true, "being": true, "in": true, "on": true,
	"at": true, "to": true, "for": true, "of": true, "with": true, "by": true,
	"from": true, "and": true, "or": true, "not": true, "no": true, "yes": true,
	"has": true, "have": true, "had": true, "did": true, "do": true, "does": true,
	"why": true, "what": true, "when": true, "where": true, "which": true, "who": true,
	"how": true, "pod": true, "pods": true, "container": true, "containers": true,
	"deployment": true, "deployments": true, "service": true, "services": true,
	"namespace": true, "namespaces": true, "my": true, "our": true, "this": true,
	"that": true, "it": true, "its": true, "run": true, "show": true, "tell": true,
	"please": true, "check": true, "fix": true,
	"mein": true, "kyun": true, "kya": true, "hai": true, "ho": true, "raha": true,
}

// ordinaryWords must never be fuzzy-rewritten as single tokens into technical
// terms (prevents over-correction like "failing" -> "FailedScheduling"), though
// they can start/end multi-word technical phrases like "crash loop back off" or
// "image pull back off".
var ordinaryWords = map[string]bool{
	"docker": true, "cluster": true, "node": true, "nodes": true, "memory": true,
	"cpu": true, "port": true, "ports": true, "image": true, "logs": true,
	"log": true, "error": true, "errors": true, "fail": true, "failed": true,
	"failing": true, "failure": true, "crash": true, "crashed": true,
	"crashing": true, "start": true, "started": true, "starting": true,
	"stop": true, "stopped": true, "running": true, "ignore": true,
	"delete": true, "restart": true, "killed": true, "kill": true,
	"working": true, "broken": true, "issue": true, "problem": true, "status": true,
}

// Correct replaces mangled technical terms and resource names in text while
// preserving ordinary words and non-ASCII scripts.
func (c *TermCorrector) Correct(text string) (string, []Correction) {
	tokens := tokenizeSpans(text)
	if len(tokens) == 0 || len(c.entries) == 0 {
		return text, nil
	}

	var out strings.Builder
	var changes []Correction
	cursor := 0

	for i := 0; i < len(tokens); {
		if !tokens[i].ascii {
			i++
			continue
		}

		// Try multi-word n-grams (longest first, up to 6 words) then single token.
		bestLen := 0
		var bestEntry vocabEntry
		var bestScore float64
		var bestMethod string

		maxN := min(6, len(tokens)-i)
		for n := maxN; n >= 1; n-- {
			if !allASCII(tokens[i : i+n]) {
				continue
			}
			// Do not merge across large gaps or sentence boundaries.
			if n > 1 && hasSentenceBreak(text, tokens[i:i+n]) {
				continue
			}
			// Never include leading or trailing stopwords (e.g. "pod", "in", "for")
			// inside a multi-word technical span.
			if n > 1 && (stopWords[strings.ToLower(tokens[i].raw)] || stopWords[strings.ToLower(tokens[i+n-1].raw)]) {
				continue
			}
			rawSpan := spanText(text, tokens[i], tokens[i+n-1])
			if n == 1 && isProtectedSingleWord(tokens[i].raw, c.entries) {
				continue
			}
			entry, score, method, ok := c.matchSpan(rawSpan, n)
			if ok && score > bestScore {
				bestLen = n
				bestEntry = entry
				bestScore = score
				bestMethod = method
				if score >= 0.99 {
					break
				}
			}
		}

		if bestLen > 0 {
			start := tokens[i].start
			end := tokens[i+bestLen-1].end
			orig := text[start:end]
			if orig != bestEntry.term {
				out.WriteString(text[cursor:start])
				out.WriteString(bestEntry.term)
				cursor = end
				changes = append(changes, Correction{
					Original:  orig,
					Corrected: bestEntry.term,
					Score:     math.Round(bestScore*1000) / 1000,
					Method:    bestMethod,
				})
			}
			i += bestLen
			continue
		}
		i++
	}

	if len(changes) == 0 {
		return text, nil
	}
	out.WriteString(text[cursor:])
	return out.String(), changes
}

func (c *TermCorrector) matchSpan(raw string, tokenCount int) (vocabEntry, float64, string, bool) {
	candNorm := normalizeSpokenDigits(raw)
	if len(candNorm) < 3 {
		return vocabEntry{}, 0, "", false
	}
	candPhon := phoneticKey(replaceSpokenDigitsWords(raw))

	// Determine threshold: stricter for single short tokens so ordinary words
	// are never over-corrected.
	thresh := c.threshold
	if tokenCount == 1 && len(candNorm) <= 5 {
		thresh = max(thresh, 0.88)
	}

	var best vocabEntry
	var bestScore float64
	var bestMethod string

	for _, e := range c.entries {
		if e.norm == candNorm {
			return e, 1.0, "exact_norm", true
		}
		// Never match a short ordinary span onto a much longer identifier or vice versa.
		minL := min(len(candNorm), len(e.norm))
		maxL := max(len(candNorm), len(e.norm))
		if maxL == 0 || float64(minL)/float64(maxL) < 0.55 {
			continue
		}
		// Avoid fuzzy matching very short single words (< 5 chars) unless exact normalized match.
		if tokenCount == 1 && len(candNorm) < 5 {
			continue
		}
		// Single-token check: prevent rewriting ordinary/stop words unless exact case fix.
		if tokenCount == 1 && (ordinaryWords[strings.ToLower(raw)] || stopWords[strings.ToLower(raw)]) && strings.ToLower(e.term) != strings.ToLower(raw) {
			continue
		}

		editSim := normalizedSimilarity(candNorm, e.norm)
		phonSim := normalizedSimilarity(candPhon, e.phon)
		score := 0.55*editSim + 0.45*phonSim
		method := "fuzzy+phonetic"
		if phonSim >= 0.99 && len(candPhon) >= 5 && editSim >= 0.35 {
			score = max(score, 0.92)
			method = "phonetic_exact"
		}
		if score >= thresh && score > bestScore {
			best = e
			bestScore = score
			bestMethod = method
		}
	}
	if bestScore == 0 {
		return vocabEntry{}, 0, "", false
	}
	return best, bestScore, bestMethod, true
}

func isProtectedSingleWord(raw string, entries []vocabEntry) bool {
	low := strings.ToLower(raw)
	if !ordinaryWords[low] && !stopWords[low] {
		return false
	}
	// Still allow canonicalizing exact case (e.g., "docker" stays "docker",
	// "configmap" -> "ConfigMap" isn't in ordinaryWords).
	for _, e := range entries {
		if strings.ToLower(e.term) == low && e.term != raw {
			return false
		}
	}
	return true
}

func tokenizeSpans(text string) []tokenSpan {
	var out []tokenSpan
	i := 0
	for i < len(text) {
		// Skip whitespace and punctuation separators.
		for i < len(text) && isSeparatorByte(text[i]) {
			i++
		}
		if i >= len(text) {
			break
		}
		start := i
		for i < len(text) && !isSeparatorByte(text[i]) {
			i++
		}
		end := i
		// Trim trailing sentence punctuation like .,?!:;
		for end > start && strings.ContainsRune(".,?!:;)'\"", rune(text[end-1])) {
			end--
		}
		for start < end && strings.ContainsRune("('\"", rune(text[start])) {
			start++
		}
		if start < end {
			tok := text[start:end]
			out = append(out, tokenSpan{
				raw:   tok,
				start: start,
				end:   end,
				ascii: isASCIIWord(tok),
			})
		}
	}
	return out
}

func isSeparatorByte(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '/'
}

func isASCIIWord(s string) bool {
	for _, r := range s {
		if r > unicode.MaxASCII {
			return false
		}
	}
	return true
}

func allASCII(spans []tokenSpan) bool {
	for _, s := range spans {
		if !s.ascii {
			return false
		}
	}
	return true
}

func hasSentenceBreak(text string, spans []tokenSpan) bool {
	for i := 0; i+1 < len(spans); i++ {
		between := text[spans[i].end:spans[i+1].start]
		if strings.ContainsAny(between, ".?!\n,") {
			return true
		}
	}
	return false
}

func spanText(text string, first, last tokenSpan) string {
	return text[first.start:last.end]
}

var spokenDigitWords = map[string]string{
	"zero": "0", "oh": "0",
	"one": "1", "two": "2", "three": "3", "four": "4",
	"five": "5", "six": "6", "seven": "7", "eight": "8", "nine": "9",
}

func replaceSpokenDigitsWords(s string) string {
	fields := strings.Fields(s)
	for i, f := range fields {
		if d, ok := spokenDigitWords[strings.ToLower(f)]; ok {
			fields[i] = d
		}
	}
	return strings.Join(fields, " ")
}

func normalizeSpokenDigits(s string) string {
	return normalizeAlphaNum(replaceSpokenDigitsWords(s))
}

func normalizeAlphaNum(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// phoneticKey converts a technical term or spoken phrase into a canonical
// phonetic representation tailored for Kubernetes/Docker STT confusions
// (e.g., kube/cube, ctl/control/cuddle, pull/pool, loop/lube, backoff/backup).
func phoneticKey(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	k := b.String()
	if k == "" {
		return ""
	}
	replacer := strings.NewReplacer(
		"kube", "kyub",
		"cube", "kyub",
		"control", "ktl",
		"cuddle", "ktl",
		"ph", "f",
		"ck", "k",
		"qu", "kw",
		"ohm", "um",
		"oo", "u",
		"ee", "i",
		"ea", "i",
		"sh", "S",
		"ch", "C",
		"th", "T",
		"ce", "se",
		"ci", "si",
		"cy", "sy",
		"c", "k",
		"z", "s",
		"v", "f",
		"p", "b",
	)
	k = replacer.Replace(k)

	// Collapse consecutive duplicate characters.
	var out strings.Builder
	var prev rune
	for _, r := range k {
		if r == prev {
			continue
		}
		out.WriteRune(r)
		prev = r
	}
	return out.String()
}

func normalizedSimilarity(a, b string) float64 {
	if a == b {
		return 1.0
	}
	maxLen := max(len(a), len(b))
	if maxLen == 0 {
		return 1.0
	}
	d := levenshtein(a, b)
	return 1.0 - float64(d)/float64(maxLen)
}

func levenshtein(a, b string) int {
	if a == b {
		return 0
	}
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 {
		return len(rb)
	}
	if len(rb) == 0 {
		return len(ra)
	}
	prev := make([]int, len(rb)+1)
	curr := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		curr[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			curr[j] = min(prev[j]+1, min(curr[j-1]+1, prev[j-1]+cost))
		}
		prev, curr = curr, prev
	}
	return prev[len(rb)]
}

// TermErrorRate computes how many expected technical terms are missing or
// mangled in transcript (case-insensitive exact substring check), returning
// (missingCount, totalTerms, errorRate).
func TermErrorRate(expectedTerms []string, transcript string) (int, int, float64) {
	if len(expectedTerms) == 0 {
		return 0, 0, 0
	}
	low := strings.ToLower(transcript)
	errs := 0
	for _, term := range expectedTerms {
		if term == "" {
			continue
		}
		if !strings.Contains(low, strings.ToLower(term)) {
			errs++
		}
	}
	return errs, len(expectedTerms), float64(errs) / float64(len(expectedTerms))
}

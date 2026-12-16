package voice

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"hody/internal/model"
)

var (
	codeFenceRE   = regexp.MustCompile("(?s)```.*?```")
	inlineCodeRE  = regexp.MustCompile("`([^`]*)`")
	urlRE         = regexp.MustCompile(`https?://\S+`)
	secretPlaceRE = regexp.MustCompile(`\[SECRET_\d+\]`)
	sha256RE      = regexp.MustCompile(`(?i)\bsha256:[a-f0-9]{8,}\b`)
	longHexRE     = regexp.MustCompile(`\b[a-fA-F0-9]{12,}\b`)
	// Kubernetes pod hash suffix like -7d9f8b6c5d-x2k9p or -5c9d8f7b6-m4n8k
	podSuffixRE   = regexp.MustCompile(`([a-z0-9-]+)-[0-9a-f]{5,10}-[a-z0-9]{5}\b`)
	evidenceRefRE = regexp.MustCompile(`\s*\((?:E\d+(?:\s*,\s*E\d+)*)\)`)
	multiSpaceRE  = regexp.MustCompile(`\s+`)
)

// SpokenSummary converts a full diagnosis session into at most 3 concise,
// speakable sentences (root cause, evidence, proposed fix) with code blocks,
// YAML, URLs, and long IDs removed.
func SpokenSummary(s *model.Session) string {
	if s == nil {
		return "No diagnosis session was available."
	}
	if s.Status == model.StatusFailed && s.Error != "" {
		return sanitizeForSpeech(fmt.Sprintf("The diagnosis for %s failed: %s.", speakTarget(s.Target), cleanPhrase(s.Error)))
	}

	var sentences []string

	if s1 := SpokenRootCauseSentence(s); s1 != "" {
		sentences = append(sentences, s1)
	}
	if rc := s.RootCause; rc != nil {
		if evSentence := evidenceSentence(s, rc); evSentence != "" {
			sentences = append(sentences, evSentence)
		}
	}
	if fixSent := fixSentence(s); fixSent != "" {
		sentences = append(sentences, fixSent)
	}

	if len(sentences) > 3 {
		sentences = sentences[:3]
	}
	return strings.Join(sentences, " ")
}

// SpokenRootCauseSentence builds the first spoken sentence as soon as the
// conclude step produces a RootCause, allowing streaming TTS to start while
// propose_fix and review_fix are still running.
func SpokenRootCauseSentence(s *model.Session) string {
	if s == nil {
		return ""
	}
	if s.Status == model.StatusFailed && s.Error != "" {
		return sanitizeForSpeech(fmt.Sprintf("The diagnosis for %s failed: %s.", speakTarget(s.Target), cleanPhrase(s.Error)))
	}
	rc := s.RootCause
	if rc == nil {
		if s.Status == model.StatusComplete {
			return fmt.Sprintf("The diagnosis for %s completed with status %s.", speakTarget(s.Target), s.Status)
		}
		return ""
	}
	if rc.Outcome == model.OutcomeRootCause {
		cause := cleanPhrase(rc.Summary)
		if cause == "" {
			cause = strings.ReplaceAll(rc.Category, "_", " ")
		}
		s1 := fmt.Sprintf("For %s, the root cause is %s", speakTarget(s.Target), lowercaseFirst(ensureNoTrailingPeriod(cause)))
		if rc.Object != "" {
			obj := cleanPhrase(rc.Object)
			if obj != "" && !strings.Contains(strings.ToLower(s1), strings.ToLower(obj)) {
				s1 += " in " + obj
			}
		}
		return s1 + "."
	}
	if len(rc.NextChecks) > 0 {
		return fmt.Sprintf("For %s, there is not enough evidence to name a root cause; next check: %s.",
			speakTarget(s.Target), lowercaseFirst(ensureNoTrailingPeriod(cleanPhrase(rc.NextChecks[0]))))
	}
	return fmt.Sprintf("For %s, there is not enough evidence to name a root cause yet.", speakTarget(s.Target))
}

func speakTarget(t model.Target) string {
	if t.Platform == model.PlatformDocker {
		if t.Container == "" {
			return "the Docker container"
		}
		return "Docker container " + cleanPhrase(t.Container)
	}
	name := podSuffixRE.ReplaceAllString(t.Pod, "$1")
	if name == "" {
		name = "the Kubernetes pod"
	} else {
		name = "pod " + name
	}
	if t.Namespace != "" && t.Namespace != "default" {
		return name + " in namespace " + t.Namespace
	}
	return name
}

func evidenceSentence(s *model.Session, rc *model.RootCause) string {
	var sources []string
	seen := map[string]bool{}
	for _, id := range rc.EvidenceIDs {
		ev := s.FindEvidence(id)
		if ev == nil {
			continue
		}
		name := speakToolName(ev.Tool)
		if !seen[name] {
			seen[name] = true
			sources = append(sources, name)
		}
	}
	symptom := cleanPhrase(rc.Symptom)
	switch {
	case len(sources) > 0 && symptom != "":
		return fmt.Sprintf("This is backed by %s showing %s.", joinList(sources), lowercaseFirst(ensureNoTrailingPeriod(symptom)))
	case len(sources) > 0:
		return fmt.Sprintf("This is backed by evidence from %s.", joinList(sources))
	case symptom != "":
		return fmt.Sprintf("The observed failure is %s.", lowercaseFirst(ensureNoTrailingPeriod(symptom)))
	default:
		return ""
	}
}

func fixSentence(s *model.Session) string {
	if s.Fix == nil {
		if s.RootCause != nil && s.RootCause.Outcome == model.OutcomeInsufficient {
			return "No fix was proposed; see terminal for suggested next checks."
		}
		return ""
	}
	prefix := "A fix is ready"
	if s.Fix.Manual() {
		prefix = "Manual steps are required"
	} else if s.Fix.ApplyError != "" {
		prefix = "A proposed fix could not be applied cleanly"
	} else if expl := cleanPhrase(s.Fix.Explanation); expl != "" {
		first := ensureNoTrailingPeriod(firstSentence(expl))
		if first != "" && len(first) <= 120 {
			prefix = first
		}
	}

	if s.Review != nil {
		switch s.Review.Verdict {
		case model.VerdictBlock:
			prefix = "Warning: the proposed fix was blocked by safety review"
		case model.VerdictWarn:
			prefix += ", with a safety warning"
		}
	}
	return prefix + "; see terminal for the full fix."
}

func speakToolName(tool string) string {
	switch tool {
	case "docker.inspect_container":
		return "container inspect"
	case "docker.logs":
		return "container logs"
	case "docker.events":
		return "Docker events"
	case "docker.config":
		return "container config"
	case "docker.inspect_image":
		return "image metadata"
	case "k8s.pod_status":
		return "pod status"
	case "k8s.events":
		return "Kubernetes events"
	case "k8s.logs":
		return "pod logs"
	case "k8s.deployment":
		return "deployment status"
	case "k8s.what_changed":
		return "rollout diff"
	case "k8s.configmap_keys":
		return "ConfigMap keys"
	case "k8s.services":
		return "services"
	case "k8s.node_conditions":
		return "node conditions"
	case "k8s.quotas":
		return "resource quotas"
	case "k8s.manifest", "local.file":
		return "manifest"
	default:
		return strings.ReplaceAll(strings.ReplaceAll(tool, ".", " "), "_", " ")
	}
}

func sanitizeForSpeech(text string) string {
	text = codeFenceRE.ReplaceAllString(text, "")
	text = inlineCodeRE.ReplaceAllString(text, "$1")
	text = urlRE.ReplaceAllString(text, "a link")
	text = secretPlaceRE.ReplaceAllString(text, "a hidden secret")
	text = sha256RE.ReplaceAllString(text, "image digest")
	text = longHexRE.ReplaceAllString(text, "ID")
	text = podSuffixRE.ReplaceAllString(text, "$1")
	text = evidenceRefRE.ReplaceAllString(text, "")
	// Drop YAML-looking lines (e.g., "key: value" lines inside explanations).
	var kept []string
	for _, line := range strings.Split(text, "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "---") || strings.HasPrefix(trim, "+++") || strings.HasPrefix(trim, "@@") {
			continue
		}
		kept = append(kept, trim)
	}
	return strings.TrimSpace(multiSpaceRE.ReplaceAllString(strings.Join(kept, " "), " "))
}

func cleanPhrase(s string) string {
	return sanitizeForSpeech(s)
}

func ensureNoTrailingPeriod(s string) string {
	return strings.TrimRight(strings.TrimSpace(s), ".!?")
}

func ensureTrailingPeriod(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if strings.HasSuffix(s, ".") || strings.HasSuffix(s, "!") || strings.HasSuffix(s, "?") {
		return s
	}
	return s + "."
}

func lowercaseFirst(s string) string {
	if s == "" {
		return ""
	}
	runes := []rune(s)
	if len(runes) >= 2 && unicode.IsUpper(runes[0]) && unicode.IsUpper(runes[1]) {
		return s // preserve acronyms like OOMKilled, HTTP, DNS
	}
	runes[0] = unicode.ToLower(runes[0])
	return string(runes)
}

func firstSentence(s string) string {
	parts := SplitSentences(s)
	if len(parts) == 0 {
		return ""
	}
	return parts[0]
}

func joinList(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	case 2:
		return items[0] + " and " + items[1]
	default:
		return strings.Join(items[:len(items)-1], ", ") + ", and " + items[len(items)-1]
	}
}

// SplitSentences splits a spoken summary into sentences for streaming TTS
// while avoiding splits inside version numbers (e.g. 2.4.0) or decimals.
func SplitSentences(text string) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	var out []string
	var cur strings.Builder
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		cur.WriteRune(r)
		if r == '.' || r == '!' || r == '?' || r == '।' {
			prevDigit := i > 0 && unicode.IsDigit(runes[i-1])
			nextDigit := i+1 < len(runes) && unicode.IsDigit(runes[i+1])
			nextSpaceOrEnd := i+1 == len(runes) || unicode.IsSpace(runes[i+1])
			if !(prevDigit && nextDigit) && nextSpaceOrEnd {
				if s := strings.TrimSpace(cur.String()); s != "" {
					out = append(out, s)
				}
				cur.Reset()
			}
		}
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		out = append(out, s)
	}
	return out
}

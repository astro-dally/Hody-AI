package voice

import (
	"errors"
	"regexp"
	"strings"

	"hody/internal/model"
)

var (
	k8sPodSlashRE  = regexp.MustCompile(`(?i)\bpod/([a-z0-9](?:[-a-z0-9.]{0,251}[a-z0-9])?)\b`)
	k8sPodWordRE   = regexp.MustCompile(`(?i)\bpod\s+([a-z0-9](?:[-a-z0-9.]{0,251}[a-z0-9])?)\b`)
	k8sPodBeforeRE = regexp.MustCompile(`(?i)\b([a-z0-9](?:[-a-z0-9.]{0,251}[a-z0-9])?)\s+pod\b`)
	k8sNsFlagRE    = regexp.MustCompile(`(?i)(?:-n|--namespace|namespace|ns)\s+([a-z0-9](?:[-a-z0-9]{0,61}[a-z0-9])?)\b`)
	k8sNsBeforeRE  = regexp.MustCompile(`(?i)\b([a-z0-9](?:[-a-z0-9]{0,61}[a-z0-9])?)\s+namespace\b`)
	dockerWordRE   = regexp.MustCompile(`(?i)\b(?:docker\s+container|container)\s+([A-Za-z0-9][A-Za-z0-9_.-]{0,127})\b`)
	dockerBeforeRE = regexp.MustCompile(`(?i)\b([A-Za-z0-9][A-Za-z0-9_.-]{0,127})\s+container\b`)
	deployWordRE   = regexp.MustCompile(`(?i)\bdeployment(?:/|\s+)([a-z0-9](?:[-a-z0-9]{0,61}[a-z0-9])?)\b`)
	stopTargetWord = map[string]bool{
		"is": true, "was": true, "has": true, "failed": true, "failing": true,
		"crashing": true, "crashed": true, "running": true, "in": true, "on": true,
		"with": true, "and": true, "or": true, "the": true, "a": true, "my": true,
		"this": true, "that": true, "why": true, "check": true, "fix": true,
		"mein": true, "me": true, "ke": true, "ka": true, "ki": true,
		"kyun": true, "kyu": true, "kya": true, "kaise": true,
	}
)

// ResolveTarget extracts a Docker or Kubernetes target from a redacted user
// query, falling back to explicit CLI/web options and optional cluster/Docker
// resource hints.
func ResolveTarget(query string, fallback model.Target, knownPods, knownContainers []string) (model.Target, error) {
	t := fallback
	if t.Platform == model.PlatformK8s && t.Namespace == "" {
		t.Namespace = "default"
	}

	if ns := matchSub(k8sNsFlagRE, query); ns != "" && !stopTargetWord[strings.ToLower(ns)] {
		t.Namespace = strings.ToLower(ns)
	} else if ns := matchSub(k8sNsBeforeRE, query); ns != "" && !stopTargetWord[strings.ToLower(ns)] {
		t.Namespace = strings.ToLower(ns)
	}

	// Check against known live cluster pods and Docker containers first.
	qLower := strings.ToLower(query)
	for _, p := range knownPods {
		if p != "" && strings.Contains(qLower, strings.ToLower(p)) {
			t.Platform = model.PlatformK8s
			t.Pod = p
			if t.Namespace == "" {
				t.Namespace = "default"
			}
			return t, nil
		}
	}
	for _, c := range knownContainers {
		if c != "" && strings.Contains(qLower, strings.ToLower(c)) {
			t.Platform = model.PlatformDocker
			t.Container = c
			return t, nil
		}
	}

	if pod := matchSub(k8sPodSlashRE, query); pod != "" {
		t.Platform = model.PlatformK8s
		t.Pod = strings.ToLower(pod)
		if t.Namespace == "" {
			t.Namespace = "default"
		}
		return t, nil
	}
	if pod := matchSub(k8sPodWordRE, query); pod != "" && !stopTargetWord[strings.ToLower(pod)] {
		t.Platform = model.PlatformK8s
		t.Pod = matchKnownPodPrefix(strings.ToLower(pod), knownPods)
		if t.Namespace == "" {
			t.Namespace = "default"
		}
		return t, nil
	}
	if pod := matchSub(k8sPodBeforeRE, query); pod != "" && !stopTargetWord[strings.ToLower(pod)] {
		t.Platform = model.PlatformK8s
		t.Pod = matchKnownPodPrefix(strings.ToLower(pod), knownPods)
		if t.Namespace == "" {
			t.Namespace = "default"
		}
		return t, nil
	}
	if c := matchSub(dockerWordRE, query); c != "" && !stopTargetWord[strings.ToLower(c)] {
		t.Platform = model.PlatformDocker
		t.Container = c
		return t, nil
	}
	if c := matchSub(dockerBeforeRE, query); c != "" && !stopTargetWord[strings.ToLower(c)] {
		t.Platform = model.PlatformDocker
		t.Container = c
		return t, nil
	}

	// Match pod by deployment prefix (e.g., "catalog" -> "catalog-6b8f9c7d4-q7x2m").
	if dep := matchSub(deployWordRE, query); dep != "" {
		for _, p := range knownPods {
			if strings.HasPrefix(strings.ToLower(p), strings.ToLower(dep)+"-") || strings.EqualFold(p, dep) {
				t.Platform = model.PlatformK8s
				t.Pod = p
				if t.Namespace == "" {
					t.Namespace = "default"
				}
				return t, nil
			}
		}
	}

	if t.Platform == model.PlatformDocker && t.Container != "" {
		return t, nil
	}
	if t.Platform == model.PlatformK8s && t.Pod != "" {
		return t, nil
	}
	return model.Target{}, errors.New("could not identify target container or pod from query (specify e.g. 'pod <name> in namespace <ns>' or 'container <name>', or pass --pod / --container)")
}

func matchKnownPodPrefix(name string, knownPods []string) string {
	for _, p := range knownPods {
		if strings.EqualFold(p, name) || strings.HasPrefix(strings.ToLower(p), name+"-") {
			return p
		}
	}
	return name
}

func matchSub(re *regexp.Regexp, s string) string {
	m := re.FindStringSubmatch(s)
	if len(m) < 2 {
		return ""
	}
	return strings.TrimSpace(m[1])
}

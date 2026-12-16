package voice

import (
	"sort"
	"strings"
)

// StaticTerms is Hody's baseline Kubernetes, Docker, and failure-state vocabulary.
var StaticTerms = []string{
	// Kubernetes error states & phases
	"CrashLoopBackOff",
	"ImagePullBackOff",
	"ErrImagePull",
	"CreateContainerConfigError",
	"OOMKilled",
	"RunContainerError",
	"ContainerCreating",
	"Terminating",
	"Pending",
	"Unschedulable",
	"FailedScheduling",
	"BackOff",
	"Evicted",
	"NodeNotReady",
	"FailedMount",
	// CLI & platform terms
	"kubectl",
	"kubelet",
	"kubeconfig",
	"docker",
	"ReplicaSet",
	"ConfigMap",
	"ResourceQuota",
	"EndpointSlice",
	"livenessProbe",
	"readinessProbe",
	"startupProbe",
	"mem_limit",
	"exitCode",
	"hostNetwork",
	"hostPath",
	"runAsNonRoot",
	"secretKeyRef",
	"configMapKeyRef",
}

// Vocabulary holds live cluster/Docker resource names plus static technical terms.
type Vocabulary struct {
	Pods        []string
	Deployments []string
	Services    []string
	Namespaces  []string
	Containers  []string
	Static      []string
}

// DefaultVocabulary returns a Vocabulary preloaded with StaticTerms.
func DefaultVocabulary() Vocabulary {
	return Vocabulary{Static: append([]string(nil), StaticTerms...)}
}

// AllTerms returns deduplicated terms ordered with live cluster/Docker names
// first (so STT keyterm lists prioritize active workload names), followed by
// static technical terms.
func (v Vocabulary) AllTerms() []string {
	var groups = [][]string{
		v.Pods,
		v.Deployments,
		v.Services,
		v.Containers,
		v.Namespaces,
		v.Static,
	}
	if len(v.Static) == 0 {
		groups[5] = StaticTerms
	}
	seen := map[string]bool{}
	var out []string
	for _, g := range groups {
		for _, t := range g {
			t = strings.TrimSpace(t)
			if t == "" {
				continue
			}
			low := strings.ToLower(t)
			if !seen[low] {
				seen[low] = true
				out = append(out, t)
			}
		}
	}
	return out
}

// PromptHints returns up to maxHints terms suitable for STT keyterms / initial_prompt.
func (v Vocabulary) PromptHints(maxHints int) []string {
	all := v.AllTerms()
	if maxHints > 0 && len(all) > maxHints {
		return all[:maxHints]
	}
	return all
}

// SortedDynamicTerms returns all live cluster/Docker terms sorted for deterministic matching.
func (v Vocabulary) SortedDynamicTerms() []string {
	seen := map[string]bool{}
	var out []string
	for _, g := range [][]string{v.Pods, v.Deployments, v.Services, v.Containers, v.Namespaces} {
		for _, t := range g {
			if t != "" && !seen[t] {
				seen[t] = true
				out = append(out, t)
			}
		}
	}
	sort.Strings(out)
	return out
}

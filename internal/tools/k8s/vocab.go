package k8s

import (
	"context"
	"sort"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ClusterVocab holds read-only resource names discovered from the cluster
// for voice STT hints and transcript correction.
type ClusterVocab struct {
	Pods        []string
	Deployments []string
	Services    []string
	Namespaces  []string
	Containers  []string
}

// ListVocabulary lists pods, deployments, services, namespaces, and container
// names in read-only mode. When namespace is empty, it lists across all
// namespaces. Secrets are never read.
func (c *Client) ListVocabulary(ctx context.Context, namespace string) (ClusterVocab, error) {
	var v ClusterVocab

	nsList, err := c.cs.CoreV1().Namespaces().List(ctx, metav1.ListOptions{})
	if err == nil {
		for _, n := range nsList.Items {
			v.Namespaces = append(v.Namespaces, n.Name)
		}
	}

	pods, podErr := c.cs.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{})
	if podErr == nil {
		for _, p := range pods.Items {
			v.Pods = append(v.Pods, p.Name)
			if p.Namespace != "" {
				v.Namespaces = append(v.Namespaces, p.Namespace)
			}
			for _, ct := range append(p.Spec.InitContainers, p.Spec.Containers...) {
				v.Containers = append(v.Containers, ct.Name)
			}
		}
	}

	deps, depErr := c.cs.AppsV1().Deployments(namespace).List(ctx, metav1.ListOptions{})
	if depErr == nil {
		for _, d := range deps.Items {
			v.Deployments = append(v.Deployments, d.Name)
		}
	}

	svcs, svcErr := c.cs.CoreV1().Services(namespace).List(ctx, metav1.ListOptions{})
	if svcErr == nil {
		for _, s := range svcs.Items {
			v.Services = append(v.Services, s.Name)
		}
	}

	v.Pods = dedupSorted(v.Pods)
	v.Deployments = dedupSorted(v.Deployments)
	v.Services = dedupSorted(v.Services)
	v.Namespaces = dedupSorted(v.Namespaces)
	v.Containers = dedupSorted(v.Containers)

	if err != nil && podErr != nil && depErr != nil && svcErr != nil {
		return v, podErr
	}
	return v, nil
}

func dedupSorted(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

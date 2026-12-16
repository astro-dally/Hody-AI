package docker

import (
	"context"
	"encoding/json"
	"net/url"
	"sort"
	"strings"
)

// ListContainerNames returns all container names (running or stopped) via the
// allowlisted GET /containers/json endpoint.
func (c *Client) ListContainerNames(ctx context.Context) ([]string, error) {
	body, err := c.get(ctx, "/containers/json", url.Values{"all": {"1"}})
	if err != nil {
		return nil, err
	}
	var list []Summary
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var names []string
	for _, s := range list {
		for _, n := range s.Names {
			n = strings.TrimPrefix(n, "/")
			if n != "" && !seen[n] {
				seen[n] = true
				names = append(names, n)
			}
		}
	}
	sort.Strings(names)
	return names, nil
}

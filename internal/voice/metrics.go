package voice

import (
	"math"
	"sort"
)

// LatencySummary reports distribution statistics (in milliseconds) over a set
// of measurements, such as time-to-first-audio across evaluation runs.
type LatencySummary struct {
	Count  int   `json:"count"`
	MinMs  int64 `json:"min_ms"`
	P50Ms  int64 `json:"p50_ms"`
	P95Ms  int64 `json:"p95_ms"`
	MaxMs  int64 `json:"max_ms"`
	MeanMs int64 `json:"mean_ms"`
}

// Percentile computes the p-th percentile (0 < p <= 100) using the nearest-rank
// method. Returns 0 when samples is empty.
func Percentile(samples []int64, p float64) int64 {
	if len(samples) == 0 {
		return 0
	}
	sorted := append([]int64(nil), samples...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	if p <= 0 {
		return sorted[0]
	}
	if p >= 100 {
		return sorted[len(sorted)-1]
	}
	rank := int(math.Ceil((p / 100.0) * float64(len(sorted))))
	if rank < 1 {
		rank = 1
	}
	if rank > len(sorted) {
		rank = len(sorted)
	}
	return sorted[rank-1]
}

// SummarizeLatency computes min, p50, p95, max, and mean over samples.
func SummarizeLatency(samples []int64) LatencySummary {
	if len(samples) == 0 {
		return LatencySummary{}
	}
	sorted := append([]int64(nil), samples...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	var sum int64
	for _, v := range sorted {
		sum += v
	}
	return LatencySummary{
		Count:  len(sorted),
		MinMs:  sorted[0],
		P50Ms:  Percentile(sorted, 50),
		P95Ms:  Percentile(sorted, 95),
		MaxMs:  sorted[len(sorted)-1],
		MeanMs: sum / int64(len(sorted)),
	}
}

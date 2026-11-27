package sqlite

import (
	"fmt"
	"time"
)

// SummaryStats holds persistent trace-volume metrics backed by SQLite so
// Home page counters and volume charts survive container restarts.
type SummaryStats struct {
	Window          string `json:"window"`            // "7d" | "24h" | "1h"
	WindowDays      int    `json:"window_days"`       // 7 (totals scope)
	TotalTraces     int64  `json:"total_traces"`      // traces in the last 7 days
	TotalMediaFiles int64  `json:"total_media_files"` // media attachments in the last 7 days
	BucketSeconds   int    `json:"bucket_seconds"`    // 3600 (7d/24h) or 60 (1h)
	Buckets         []int  `json:"buckets"`           // oldest -> newest
	WindowTotal     int    `json:"window_total"`
	WindowPeak      int    `json:"window_peak"`
}

// SummaryStats computes 7-day persistent totals (traces + media) and a
// bucketed request-volume series for window ("7d", "24h", or "1h").
func (s *Store) SummaryStats(now time.Time, window string) (SummaryStats, error) {
	var (
		numBuckets int
		bucketDur  time.Duration
	)
	switch window {
	case "1h":
		numBuckets = 60
		bucketDur = time.Minute
	case "24h":
		numBuckets = 24
		bucketDur = time.Hour
	default:
		window = "7d"
		numBuckets = 7 * 24 // 168 hourly buckets
		bucketDur = time.Hour
	}

	end := now.UTC()
	sevenDaysAgo := end.Add(-7 * 24 * time.Hour)
	sevenDaysMs := unixMs(sevenDaysAgo)
	endMs := unixMs(end)

	out := SummaryStats{
		Window:        window,
		WindowDays:    7,
		BucketSeconds: int(bucketDur.Seconds()),
		Buckets:       make([]int, numBuckets),
	}

	// 1. 7-day persistent totals (uses idx_ts range scan).
	if err := s.db.QueryRow(`
		SELECT COUNT(*), COALESCE(SUM(media_count), 0)
		FROM traces
		WHERE ts_start >= ? AND ts_start <= ?
	`, sevenDaysMs, endMs).Scan(&out.TotalTraces, &out.TotalMediaFiles); err != nil {
		return SummaryStats{}, fmt.Errorf("summary totals: %w", err)
	}

	// 2. Bucketed request volume for the selected window.
	winDur := time.Duration(numBuckets) * bucketDur
	winStartMs := unixMs(end.Add(-winDur))
	bucketMs := bucketDur.Milliseconds()

	rows, err := s.db.Query(`
		SELECT ts_start
		FROM traces
		WHERE ts_start >= ? AND ts_start <= ?
	`, winStartMs, endMs)
	if err != nil {
		return SummaryStats{}, fmt.Errorf("summary volume query: %w", err)
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var tsMs int64
		if err := rows.Scan(&tsMs); err != nil {
			return SummaryStats{}, err
		}
		idx := int((tsMs - winStartMs) / bucketMs)
		if idx < 0 {
			idx = 0
		}
		if idx >= numBuckets {
			idx = numBuckets - 1
		}
		out.Buckets[idx]++
		out.WindowTotal++
		if out.Buckets[idx] > out.WindowPeak {
			out.WindowPeak = out.Buckets[idx]
		}
	}
	if err := rows.Err(); err != nil {
		return SummaryStats{}, err
	}

	return out, nil
}

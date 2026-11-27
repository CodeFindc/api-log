package sqlite

import (
	"fmt"
	"math"
	"net"
	"sort"
	"strings"
	"time"
)

// IPModelRateStat holds per-(IP, model) request rate metrics over a rolling
// window (typically 60 minutes), including a per-minute histogram for charting.
type IPModelRateStat struct {
	IP            string    `json:"ip"`
	Model         string    `json:"model"`
	TotalRequests int64     `json:"total_requests"`
	CurrentRPM    int64     `json:"current_rpm"`
	PeakRPM       int64     `json:"peak_rpm"`
	AvgRPM        float64   `json:"avg_rpm"`
	ErrCount      int64     `json:"err_count"`
	LastSeen      time.Time `json:"last_seen"`
	PerMinute     []int     `json:"per_minute"`
}

// IPModelRateStats aggregates traces since (now - windowMinutes) grouped by
// (stripped client IP, model) into 1-minute buckets. Optional ipFilter and
// modelFilter perform case-insensitive substring matching.
func (s *Store) IPModelRateStats(now time.Time, windowMinutes int, ipFilter, modelFilter string) ([]IPModelRateStat, error) {
	if windowMinutes <= 0 {
		windowMinutes = 60
	}
	if windowMinutes > 1440 {
		windowMinutes = 1440
	}
	end := now.UTC()
	start := end.Add(-time.Duration(windowMinutes) * time.Minute)
	startMs := unixMs(start)
	endMs := unixMs(end)

	rows, err := s.db.Query(`
		SELECT ts_start, COALESCE(client, ''), COALESCE(model, ''), status
		FROM traces
		WHERE ts_start >= ? AND ts_start <= ?
		ORDER BY ts_start ASC
	`, startMs, endMs)
	if err != nil {
		return nil, fmt.Errorf("ip-model rate stats query: %w", err)
	}
	defer func() { _ = rows.Close() }()

	type key struct {
		ip    string
		model string
	}
	agg := make(map[key]*IPModelRateStat)

	ipSub := strings.ToLower(strings.TrimSpace(ipFilter))
	modelSub := strings.ToLower(strings.TrimSpace(modelFilter))

	for rows.Next() {
		var (
			tsMs   int64
			client string
			model  string
			status int
		)
		if err := rows.Scan(&tsMs, &client, &model, &status); err != nil {
			return nil, err
		}
		ip := stripClientPortSQLite(client)
		if ip == "" {
			ip = "unknown"
		}
		if model == "" {
			model = "(unknown)"
		}
		if ipSub != "" && !strings.Contains(strings.ToLower(ip), ipSub) {
			continue
		}
		if modelSub != "" && !strings.Contains(strings.ToLower(model), modelSub) {
			continue
		}

		k := key{ip: ip, model: model}
		st, ok := agg[k]
		if !ok {
			st = &IPModelRateStat{
				IP:        ip,
				Model:     model,
				PerMinute: make([]int, windowMinutes),
			}
			agg[k] = st
		}

		st.TotalRequests++
		if status >= 400 {
			st.ErrCount++
		}
		ts := time.UnixMilli(tsMs).UTC()
		if ts.After(st.LastSeen) {
			st.LastSeen = ts
		}

		bucket := int((tsMs - startMs) / 60_000)
		if bucket < 0 {
			bucket = 0
		}
		if bucket >= windowMinutes {
			bucket = windowMinutes - 1
		}
		st.PerMinute[bucket]++
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]IPModelRateStat, 0, len(agg))
	for _, st := range agg {
		var peak int64
		for _, c := range st.PerMinute {
			if int64(c) > peak {
				peak = int64(c)
			}
		}
		st.PeakRPM = peak
		if windowMinutes > 0 {
			st.CurrentRPM = int64(st.PerMinute[windowMinutes-1])
			st.AvgRPM = math.Round((float64(st.TotalRequests)/float64(windowMinutes))*100) / 100
		}
		out = append(out, *st)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].TotalRequests != out[j].TotalRequests {
			return out[i].TotalRequests > out[j].TotalRequests
		}
		if out[i].PeakRPM != out[j].PeakRPM {
			return out[i].PeakRPM > out[j].PeakRPM
		}
		if out[i].IP != out[j].IP {
			return out[i].IP < out[j].IP
		}
		return out[i].Model < out[j].Model
	})
	return out, nil
}

func stripClientPortSQLite(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(s); err == nil {
		return host
	}
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	return s
}

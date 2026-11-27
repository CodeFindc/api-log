package sqlite

import (
	"testing"
	"time"
)

func TestIPModelRateStats(t *testing.T) {
	s := openTestStore(t)
	now := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)

	insert := func(id string, at time.Time, client, model string, status int) {
		r := mkRow(id, at)
		r.Client = client
		r.Model = &model
		r.Status = status
		if err := s.AppendTrace(r, nil); err != nil {
			t.Fatalf("AppendTrace %s: %v", id, err)
		}
	}

	// 3 requests in the latest minute from 192.168.110.50 (different ports) to gpt-4o.
	insert("r1", now.Add(-30*time.Second), "192.168.110.50:51001", "gpt-4o", 200)
	insert("r2", now.Add(-20*time.Second), "192.168.110.50:51002", "gpt-4o", 200)
	insert("r3", now.Add(-10*time.Second), "192.168.110.50:51003", "gpt-4o", 429)
	// 1 earlier request 15m ago.
	insert("r4", now.Add(-15*time.Minute), "192.168.110.50:51004", "gpt-4o", 200)
	// Outside 60m window (should be excluded).
	insert("r5", now.Add(-90*time.Minute), "192.168.110.50:51005", "gpt-4o", 200)
	// Different model.
	insert("r6", now.Add(-5*time.Minute), "192.168.110.60:52001", "claude-sonnet-4-5", 200)

	stats, err := s.IPModelRateStats(now, 60, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(stats) != 2 {
		t.Fatalf("got %d stats, want 2: %+v", len(stats), stats)
	}
	top := stats[0]
	if top.IP != "192.168.110.50" || top.Model != "gpt-4o" {
		t.Fatalf("top = %+v, want 192.168.110.50 / gpt-4o", top)
	}
	if top.TotalRequests != 4 || top.CurrentRPM != 3 || top.PeakRPM != 3 || top.ErrCount != 1 {
		t.Errorf("unexpected metrics: %+v", top)
	}
	if len(top.PerMinute) != 60 {
		t.Errorf("PerMinute len = %d, want 60", len(top.PerMinute))
	}

	// Filter by model.
	filtered, err := s.IPModelRateStats(now, 60, "", "claude")
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 1 || filtered[0].IP != "192.168.110.60" {
		t.Fatalf("filtered = %+v", filtered)
	}
}

package sqlite

import (
	"testing"
	"time"
)

func TestSummaryStatsWindows(t *testing.T) {
	s := openTestStore(t)
	now := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)

	add := func(id string, at time.Time, media int) {
		r := mkRow(id, at)
		r.MediaCount = media
		if err := s.AppendTrace(r, nil); err != nil {
			t.Fatalf("AppendTrace %s: %v", id, err)
		}
	}

	add("t1", now.Add(-10*time.Minute), 2)
	add("t2", now.Add(-10*time.Minute+5*time.Second), 1)
	add("t3", now.Add(-3*time.Hour), 0)
	add("t4", now.Add(-5*24*time.Hour), 3)
	// Older than 7 days: excluded from 7d totals & buckets.
	add("t-old", now.Add(-9*24*time.Hour), 5)

	st7d, err := s.SummaryStats(now, "7d")
	if err != nil {
		t.Fatal(err)
	}
	if st7d.TotalTraces != 4 || st7d.TotalMediaFiles != 6 {
		t.Errorf("7d totals = (%d, %d), want (4, 6)", st7d.TotalTraces, st7d.TotalMediaFiles)
	}
	if len(st7d.Buckets) != 168 || st7d.WindowTotal != 4 || st7d.WindowPeak != 2 {
		t.Errorf("7d buckets len=%d total=%d peak=%d, want 168/4/2", len(st7d.Buckets), st7d.WindowTotal, st7d.WindowPeak)
	}

	st24h, err := s.SummaryStats(now, "24h")
	if err != nil {
		t.Fatal(err)
	}
	if len(st24h.Buckets) != 24 || st24h.WindowTotal != 3 || st24h.TotalTraces != 4 {
		t.Errorf("24h = %+v", st24h)
	}

	st1h, err := s.SummaryStats(now, "1h")
	if err != nil {
		t.Fatal(err)
	}
	if len(st1h.Buckets) != 60 || st1h.WindowTotal != 2 || st1h.WindowPeak != 2 {
		t.Errorf("1h = %+v", st1h)
	}
}

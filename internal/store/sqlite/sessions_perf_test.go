package sqlite

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestListSessionsWithSinceAndOrder(t *testing.T) {
	s := openTestStore(t)
	base := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)

	insertDirect := func(id, root, key, path, model string, status int, ts time.Time) {
		t.Helper()
		_, err := s.db.Exec(`
			INSERT INTO traces (
				id, ts_start, ts_end, client, method, path, upstream, status,
				disconnected, truncated_req, truncated_resp, model,
				key_hash, session_root_id, jsonl_path, jsonl_offset
			) VALUES (?, ?, ?, '127.0.0.1', 'POST', ?, 'http://gw', ?, 0, 0, 0, ?, ?, ?, 'data/test.jsonl', 0)
		`, id, unixMs(ts), unixMs(ts.Add(time.Second)), path, status, model, key, root)
		if err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}

	// Session A: started BEFORE since, ended AFTER since (2 turns, 2 keys, 1 ok, 1 err).
	insertDirect("01A1", "sess-A", "key1111111111111", "/v1/chat/completions", "gpt-4o", 200, base)
	insertDirect("01A2", "sess-A", "key2222222222222", "/v1/messages", "claude-sonnet", 500, base.Add(2*time.Hour))

	// Session B: entirely BEFORE since.
	insertDirect("01B1", "sess-B", "key1111111111111", "/v1/chat/completions", "gpt-4o-mini", 200, base.Add(10*time.Minute))

	// Session C: entirely AFTER since, latest overall.
	insertDirect("01C1", "sess-C", "key3333333333333", "/v1/responses", "o3", 200, base.Add(3*time.Hour))

	// Without since: C, A, B in last_ts DESC order.
	all, err := s.ListSessions(time.Time{}, 10)
	if err != nil {
		t.Fatalf("ListSessions all: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("len(all) = %d, want 3", len(all))
	}
	if all[0].SessionRootID != "sess-C" || all[1].SessionRootID != "sess-A" || all[2].SessionRootID != "sess-B" {
		t.Fatalf("unexpected order: %+v", all)
	}

	// With since = base + 1h: returns C and A; A must still report full n_turns=2 and first_ts=base.
	since := base.Add(time.Hour)
	recent, err := s.ListSessions(since, 10)
	if err != nil {
		t.Fatalf("ListSessions since: %v", err)
	}
	if len(recent) != 2 {
		t.Fatalf("len(recent) = %d, want 2", len(recent))
	}
	if recent[0].SessionRootID != "sess-C" || recent[1].SessionRootID != "sess-A" {
		t.Fatalf("unexpected recent order: %+v", recent)
	}
	sessA := recent[1]
	if sessA.NTurns != 2 || sessA.DistinctKeyCount != 2 || sessA.OkCount != 1 || sessA.ErrCount != 1 {
		t.Errorf("sess-A stats mismatch: %+v", sessA)
	}
	if !sessA.FirstTs.Equal(base) || !sessA.LastTs.Equal(base.Add(2*time.Hour)) {
		t.Errorf("sess-A timestamps mismatch: first=%v last=%v", sessA.FirstTs, sessA.LastTs)
	}
	if sessA.LastPath != "/v1/messages" || sessA.LastStatus != 500 || sessA.LastModel != "claude-sonnet" {
		t.Errorf("sess-A latest fields mismatch: path=%q status=%d model=%q",
			sessA.LastPath, sessA.LastStatus, sessA.LastModel)
	}

	// Verify List by session_root_id uses idx_session_root_ts without temp B-tree sort.
	rows, err := s.db.Query(`EXPLAIN QUERY PLAN SELECT id FROM traces WHERE session_root_id = ? ORDER BY ts_start DESC, id DESC LIMIT 100`, "sess-A")
	if err != nil {
		t.Fatalf("EXPLAIN QUERY PLAN: %v", err)
	}
	defer rows.Close()
	var plans []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		plans = append(plans, detail)
	}
	joined := strings.Join(plans, " | ")
	if !strings.Contains(joined, "idx_session_root_ts") {
		t.Errorf("expected idx_session_root_ts in query plan, got: %s", joined)
	}
	if strings.Contains(strings.ToUpper(joined), "TEMP B-TREE") {
		t.Errorf("unexpected TEMP B-TREE sort in query plan: %s", joined)
	}
}

func BenchmarkListSessions(b *testing.B) {
	dir := b.TempDir()
	s, err := Open(dir + "/bench.sqlite")
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	base := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	tx, err := s.db.Begin()
	if err != nil {
		b.Fatal(err)
	}
	stmt, err := tx.Prepare(`
		INSERT INTO traces (
			id, ts_start, ts_end, client, method, path, upstream, status,
			disconnected, truncated_req, truncated_resp, model,
			key_hash, session_root_id, jsonl_path, jsonl_offset
		) VALUES (?, ?, ?, '127.0.0.1', 'POST', '/v1/messages', 'http://gw', 200, 0, 0, 0, 'claude-sonnet', 'aaaaaaaaaaaaaaaa', ?, 'data/test.jsonl', 0)
	`)
	if err != nil {
		b.Fatal(err)
	}
	// 500 sessions × 10 turns = 5,000 rows.
	for sess := 0; sess < 500; sess++ {
		root := fmt.Sprintf("sess-%04d", sess)
		for turn := 0; turn < 10; turn++ {
			id := fmt.Sprintf("t-%04d-%02d", sess, turn)
			ts := base.Add(time.Duration(sess*10+turn) * time.Second)
			if _, err := stmt.Exec(id, unixMs(ts), unixMs(ts.Add(time.Second)), root); err != nil {
				b.Fatal(err)
			}
		}
	}
	_ = stmt.Close()
	if err := tx.Commit(); err != nil {
		b.Fatal(err)
	}

	b.ResetTimer()
	b.Run("all_limit100", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			got, err := s.ListSessions(time.Time{}, 100)
			if err != nil || len(got) != 100 {
				b.Fatalf("ListSessions: len=%d err=%v", len(got), err)
			}
		}
	})
	since := base.Add(4500 * time.Second)
	b.Run("since_recent", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			got, err := s.ListSessions(since, 100)
			if err != nil || len(got) == 0 {
				b.Fatalf("ListSessions since: len=%d err=%v", len(got), err)
			}
		}
	})
}

package sqlite

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrNotFound is returned by GetByID when no row matches the given id.
var ErrNotFound = errors.New("trace not found")

// ListFilters bounds and filters /api/traces queries per ARCHITECTURE § 6.2.
// All fields are optional; zero values mean "no constraint".
type ListFilters struct {
	Since         time.Time // ts_start >= Since (zero = no bound)
	Until         time.Time // ts_start <  Until (zero = no bound)
	Status        *int      // exact match if set
	StatusBucket  int       // 0 = no constraint; 2/4/5 = match 2xx/4xx/5xx range
	Model         string    // exact match if set
	Path          string    // exact match if set
	PathPrefix    string    // matched as `LIKE <prefix>%`; mutually exclusive with Path
	KeyHashPrefix     string    // accepts 8- or 16-char prefix; matches by LIKE
	SessionRootID     string    // exact match if set
	Project           string    // exact match on client_project if set
	UpstreamRequestID string    // exact match on upstream_request_id if set
	Client            string    // exact client IP match (auto-matches bare IP and IP:port / [IP]:port)
	ClientPrefix      string    // matched as `LIKE <prefix>%`; mutually exclusive with Client
	Limit             int       // 1..500; <=0 means default 100

	// Cursor is opaque base64 of "<ts_start_ms>:<id>"; rows strictly older
	// than the cursor (ts_start DESC, id DESC ordering) are returned.
	// Empty = first page.
	CursorTsStart int64
	CursorID      string
}

// ListPage is the paginated result.
type ListPage struct {
	Rows         []Row
	NextCursorMs int64  // 0 if no next page
	NextCursorID string // empty if no next page
}

// List returns at most filters.Limit (default 100, max 500) rows
// ordered by (ts_start DESC, id DESC) that match the filters.
//
// Always orders by ts_start DESC for cursor stability. To page, pass
// the previous page's NextCursorMs / NextCursorID back as
// filters.CursorTsStart / filters.CursorID.
func (s *Store) List(filters ListFilters) (ListPage, error) {
	limit := filters.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}

	conds, args := buildListConds(filters)
	if filters.CursorTsStart > 0 || filters.CursorID != "" {
		// Strict (ts_start, id) ordering — keyset pagination.
		conds = append(conds,
			"(ts_start < ? OR (ts_start = ? AND id < ?))")
		args = append(args,
			filters.CursorTsStart, filters.CursorTsStart, filters.CursorID)
	}

	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}

	q := fmt.Sprintf(`
		SELECT %s
		FROM traces
		%s
		ORDER BY ts_start DESC, id DESC
		LIMIT ?
	`, selectColumns, where)
	args = append(args, limit+1) // fetch one extra to detect "more available"

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return ListPage{}, fmt.Errorf("list query: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]Row, 0, limit)
	for rows.Next() {
		r, err := scanRow(rows)
		if err != nil {
			return ListPage{}, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return ListPage{}, err
	}

	page := ListPage{Rows: out}
	if len(out) > limit {
		// Trim the extra and record the cursor for the next page.
		last := out[limit-1]
		page.Rows = out[:limit]
		page.NextCursorMs = unixMs(last.TsStart)
		page.NextCursorID = last.ID
	}
	return page, nil
}

// SessionSummary is one row of the /api/sessions response — an
// aggregate over a session_root_id. Useful for "what conversations are
// happening" without paging through every per-turn trace.
type SessionSummary struct {
	SessionRootID    string
	NTurns           int64
	FirstTs          time.Time
	LastTs           time.Time
	LastPath         string
	LastStatus       int
	LastModel        string
	DistinctKeyCount int64
	OkCount          int64
	ErrCount         int64
}

// ListSessions returns the most recent sessions, latest-activity first.
// limit defaults to 100, max 500. Optional since filter applies to the
// session's last-activity timestamp.
func (s *Store) ListSessions(since time.Time, limit int) ([]SessionSummary, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	whereClause := ""
	args := make([]any, 0, 2)
	if !since.IsZero() {
		whereClause = "WHERE ts_start >= ?"
		args = append(args, unixMs(since))
	}
	args = append(args, limit)
	// Two-stage CTE:
	//  1. recent_sessions narrows to at most `limit` session_root_ids
	//     ordered by last_ts DESC (uses idx_ts when `since` is set, or
	//     covering index idx_session_root_ts otherwise).
	//  2. agg computes per-session stats and resolves the latest trace ID
	//     ONLY for those <= limit sessions via idx_session_root_ts, then
	//     joins traces once by primary key to fetch path/status/model.
	q := `
		WITH recent_sessions AS (
			SELECT session_root_id, MAX(ts_start) AS last_ts
			FROM traces
			` + whereClause + `
			GROUP BY session_root_id
			ORDER BY last_ts DESC
			LIMIT ?
		),
		agg AS (
			SELECT
			  t.session_root_id,
			  COUNT(*) AS n_turns,
			  MIN(t.ts_start) AS first_ts,
			  MAX(t.ts_start) AS last_ts,
			  COUNT(DISTINCT t.key_hash) AS keys,
			  SUM(CASE WHEN t.status >= 200 AND t.status < 300 THEN 1 ELSE 0 END) AS ok,
			  SUM(CASE WHEN t.status >= 400 THEN 1 ELSE 0 END) AS errs,
			  (SELECT t2.id FROM traces t2
			   WHERE t2.session_root_id = t.session_root_id
			   ORDER BY t2.ts_start DESC, t2.id DESC
			   LIMIT 1) AS last_id
			FROM recent_sessions rs
			JOIN traces t ON t.session_root_id = rs.session_root_id
			GROUP BY t.session_root_id
		)
		SELECT
		  agg.session_root_id,
		  agg.n_turns,
		  agg.first_ts,
		  agg.last_ts,
		  agg.keys,
		  agg.ok,
		  agg.errs,
		  latest.path AS last_path,
		  latest.status AS last_status,
		  COALESCE(latest.model, '') AS last_model
		FROM agg
		LEFT JOIN traces latest ON latest.id = agg.last_id
		ORDER BY agg.last_ts DESC`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]SessionSummary, 0, limit)
	for rows.Next() {
		var (
			s        SessionSummary
			firstMs  int64
			lastMs   int64
			lastPath sql.NullString
			lastStat sql.NullInt64
			lastMdl  sql.NullString
		)
		if err := rows.Scan(&s.SessionRootID, &s.NTurns, &firstMs, &lastMs,
			&s.DistinctKeyCount, &s.OkCount, &s.ErrCount,
			&lastPath, &lastStat, &lastMdl); err != nil {
			return nil, err
		}
		s.FirstTs = time.UnixMilli(firstMs).UTC()
		s.LastTs = time.UnixMilli(lastMs).UTC()
		if lastPath.Valid {
			s.LastPath = lastPath.String
		}
		if lastStat.Valid {
			s.LastStatus = int(lastStat.Int64)
		}
		if lastMdl.Valid {
			s.LastModel = lastMdl.String
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// GetByID returns the row with the given trace ID. Returns ErrNotFound
// when no such row exists.
func (s *Store) GetByID(id string) (Row, error) {
	q := fmt.Sprintf("SELECT %s FROM traces WHERE id = ?", selectColumns)
	row := s.db.QueryRow(q, id)
	r, err := scanRow(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Row{}, ErrNotFound
		}
		return Row{}, err
	}
	return r, nil
}

// rowScanner is satisfied by both *sql.Row and *sql.Rows.
type rowScanner interface {
	Scan(dest ...any) error
}

const selectColumns = `
	id, ts_start, ts_end, client, method, path, upstream, status,
	disconnected, truncated_req, truncated_resp,
	model, stream, prompt_tokens, completion_tokens, total_tokens, finish_reason,
	key_hash, prefix_len, prefix_canonical_hash,
	parent_id, session_root_id,
	jsonl_path, jsonl_offset,
	media_count,
	cached_tokens, cache_creation_tokens, reasoning_tokens,
	client_kind, client_version,
	client_project,
	upstream_request_id
`

func scanRow(rs rowScanner) (Row, error) {
	var (
		r                   Row
		tsStartMs           int64
		tsEndMs             int64
		disc                int
		truncReq            int
		truncResp           int
		model               sql.NullString
		stream              sql.NullInt64
		promptTokens        sql.NullInt64
		completionToks      sql.NullInt64
		totalTokens         sql.NullInt64
		finishReason        sql.NullString
		prefixLen           sql.NullInt64
		prefixHash          sql.NullString
		parentID            sql.NullString
		mediaCount          sql.NullInt64
		cachedTokens        sql.NullInt64
		cacheCreationTokens sql.NullInt64
		reasoningTokens     sql.NullInt64
		clientKind          sql.NullString
		clientVersion       sql.NullString
		clientProject       sql.NullString
		upstreamRequestID   sql.NullString
	)
	err := rs.Scan(
		&r.ID, &tsStartMs, &tsEndMs, &r.Client, &r.Method, &r.Path, &r.Upstream, &r.Status,
		&disc, &truncReq, &truncResp,
		&model, &stream, &promptTokens, &completionToks, &totalTokens, &finishReason,
		&r.KeyHash, &prefixLen, &prefixHash,
		&parentID, &r.SessionRootID,
		&r.JSONLPath, &r.JSONLOffset,
		&mediaCount,
		&cachedTokens, &cacheCreationTokens, &reasoningTokens,
		&clientKind, &clientVersion,
		&clientProject,
		&upstreamRequestID,
	)
	if err != nil {
		return Row{}, err
	}
	r.TsStart = time.UnixMilli(tsStartMs).UTC()
	r.TsEnd = time.UnixMilli(tsEndMs).UTC()
	r.Disconnected = disc != 0
	r.TruncatedReq = truncReq != 0
	r.TruncatedResp = truncResp != 0
	if model.Valid {
		v := model.String
		r.Model = &v
	}
	if stream.Valid {
		b := stream.Int64 != 0
		r.Stream = &b
	}
	if promptTokens.Valid {
		v := promptTokens.Int64
		r.PromptTokens = &v
	}
	if completionToks.Valid {
		v := completionToks.Int64
		r.CompletionTokens = &v
	}
	if totalTokens.Valid {
		v := totalTokens.Int64
		r.TotalTokens = &v
	}
	if finishReason.Valid {
		v := finishReason.String
		r.FinishReason = &v
	}
	if prefixLen.Valid {
		v := int(prefixLen.Int64)
		r.PrefixLen = &v
	}
	if prefixHash.Valid {
		v := prefixHash.String
		r.PrefixCanonicalHash = &v
	}
	if parentID.Valid {
		v := parentID.String
		r.ParentID = &v
	}
	if mediaCount.Valid {
		r.MediaCount = int(mediaCount.Int64)
	}
	if cachedTokens.Valid {
		v := cachedTokens.Int64
		r.CachedTokens = &v
	}
	if cacheCreationTokens.Valid {
		v := cacheCreationTokens.Int64
		r.CacheCreationTokens = &v
	}
	if reasoningTokens.Valid {
		v := reasoningTokens.Int64
		r.ReasoningTokens = &v
	}
	if clientKind.Valid {
		v := clientKind.String
		r.ClientKind = &v
	}
	if clientVersion.Valid {
		v := clientVersion.String
		r.ClientVersion = &v
	}
	if clientProject.Valid {
		v := clientProject.String
		r.ClientProject = &v
	}
	if upstreamRequestID.Valid {
		v := upstreamRequestID.String
		r.UpstreamRequestID = &v
	}
	return r, nil
}

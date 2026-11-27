package api

import (
	"net/http"
	"time"
)

// getStatsSummary handles GET /api/stats/summary?window=7d|24h|1h.
// Returns SQLite-backed 7-day persistent totals (survives process restarts)
// plus a bucketed request-volume series for the Home page.
func getStatsSummary(deps Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		win := r.URL.Query().Get("window")
		if win == "" {
			win = "7d"
		}
		switch win {
		case "7d", "24h", "1h":
		default:
			writeError(w, http.StatusBadRequest, "bad_param", map[string]string{"param": "window"})
			return
		}

		st, err := deps.Store.SummaryStats(time.Now().UTC(), win)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", map[string]string{"detail": err.Error()})
			return
		}

		resp := map[string]any{
			"window":            st.Window,
			"window_days":       st.WindowDays,
			"total_traces":      st.TotalTraces,
			"total_media_files": st.TotalMediaFiles,
			"bucket_seconds":    st.BucketSeconds,
			"buckets":           st.Buckets,
			"window_total":      st.WindowTotal,
			"window_peak":       st.WindowPeak,
		}
		if deps.StorageCoord != nil {
			resp["data_dir_bytes"] = deps.StorageCoord.Status().DataDirBytes
		}
		writeJSON(w, http.StatusOK, resp)
	})
}

package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/2nd1st/api-log/internal/ids"
	"github.com/2nd1st/api-log/internal/policy"
	"github.com/2nd1st/api-log/internal/runtime"
)

const policyConfigMaxBytes = 256 * 1024

func getPolicyStats(deps Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		minutes := 60
		if v := q.Get("minutes"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 1440 {
				writeError(w, http.StatusBadRequest, "bad_param", map[string]string{"param": "minutes"})
				return
			}
			minutes = n
		}
		ipFilter := q.Get("ip")
		modelFilter := q.Get("model")

		now := time.Now().UTC()
		stats, err := deps.Store.IPModelRateStats(now, minutes, ipFilter, modelFilter)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", map[string]string{"detail": err.Error()})
			return
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"window_minutes": minutes,
			"generated_at":   now.Format(time.RFC3339),
			"stats":          stats,
		})
	})
}

func getConfigPolicies(deps Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ov, err := runtime.LoadOverrides(deps.DataDir)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "override_read_failed", map[string]string{"detail": err.Error()})
			return
		}
		rules := []policy.Rule{}
		if ov.Policies != nil {
			rules = runtimePoliciesToRules(ov.Policies)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"enabled": true,
			"rules":   rules,
		})
	})
}

func putConfigPolicies(deps Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, policyConfigMaxBytes)
		var body struct {
			Rules *[]policy.Rule `json:"rules"`
		}
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "bad_body", map[string]string{"detail": err.Error()})
			return
		}
		if body.Rules == nil {
			writeError(w, http.StatusBadRequest, "missing_field", map[string]string{"field": "rules"})
			return
		}

		rules := *body.Rules
		now := time.Now().UTC().Format(time.RFC3339)
		for i := range rules {
			if strings.TrimSpace(rules[i].ID) == "" {
				rules[i].ID = "pol-" + ids.NewTraceID()
			}
			if rules[i].CreatedAt == "" {
				rules[i].CreatedAt = now
			}
		}
		if err := policy.ValidateRules(rules); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_policy", map[string]string{"detail": err.Error()})
			return
		}

		if err := persistAndReloadPolicies(deps, rules); err != nil {
			writeError(w, http.StatusInternalServerError, "policy_save_failed", map[string]string{"detail": err.Error()})
			return
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"rules": rules,
		})
	})
}

func postConfigPolicy(deps Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, policyConfigMaxBytes)
		var rule policy.Rule
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&rule); err != nil {
			writeError(w, http.StatusBadRequest, "bad_body", map[string]string{"detail": err.Error()})
			return
		}
		if strings.TrimSpace(rule.ID) == "" {
			rule.ID = "pol-" + ids.NewTraceID()
		}
		if rule.CreatedAt == "" {
			rule.CreatedAt = time.Now().UTC().Format(time.RFC3339)
		}

		ov, err := runtime.LoadOverrides(deps.DataDir)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "override_read_failed", map[string]string{"detail": err.Error()})
			return
		}
		rules := runtimePoliciesToRules(ov.Policies)
		replaced := false
		for i := range rules {
			if rules[i].ID == rule.ID {
				rules[i] = rule
				replaced = true
				break
			}
		}
		if !replaced {
			rules = append(rules, rule)
		}

		if err := policy.ValidateRules(rules); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_policy", map[string]string{"detail": err.Error()})
			return
		}
		if err := persistAndReloadPolicies(deps, rules); err != nil {
			writeError(w, http.StatusInternalServerError, "policy_save_failed", map[string]string{"detail": err.Error()})
			return
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"rule":  rule,
			"rules": rules,
		})
	})
}

func deleteConfigPolicy(deps Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.PathValue("id"))
		if id == "" {
			writeError(w, http.StatusBadRequest, "missing_param", map[string]string{"param": "id"})
			return
		}

		ov, err := runtime.LoadOverrides(deps.DataDir)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "override_read_failed", map[string]string{"detail": err.Error()})
			return
		}
		existing := runtimePoliciesToRules(ov.Policies)
		next := make([]policy.Rule, 0, len(existing))
		found := false
		for _, rl := range existing {
			if rl.ID == id {
				found = true
				continue
			}
			next = append(next, rl)
		}
		if !found {
			writeError(w, http.StatusNotFound, "not_found", map[string]string{"detail": "no policy rule with id=" + id})
			return
		}

		if err := persistAndReloadPolicies(deps, next); err != nil {
			writeError(w, http.StatusInternalServerError, "policy_save_failed", map[string]string{"detail": err.Error()})
			return
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"rules": next,
		})
	})
}

func persistAndReloadPolicies(deps Deps, rules []policy.Rule) error {
	persisted := make([]runtime.PolicyRuleOverride, 0, len(rules))
	for _, r := range rules {
		persisted = append(persisted, runtime.PolicyRuleOverride{
			ID:        r.ID,
			Enabled:   r.Enabled,
			IP:        r.IP,
			Model:     r.Model,
			Action:    r.Action,
			RPMLimit:  r.RPMLimit,
			Note:      r.Note,
			CreatedAt: r.CreatedAt,
		})
	}
	if err := runtime.SaveOverride(deps.DataDir, func(ov *runtime.Overrides) {
		ov.Policies = &runtime.PoliciesOverride{Rules: persisted}
	}); err != nil {
		return err
	}
	if deps.PolicyEngine != nil {
		return deps.PolicyEngine.Reload(rules)
	}
	return nil
}

func runtimePoliciesToRules(ov *runtime.PoliciesOverride) []policy.Rule {
	if ov == nil || len(ov.Rules) == 0 {
		return []policy.Rule{}
	}
	out := make([]policy.Rule, 0, len(ov.Rules))
	for _, r := range ov.Rules {
		out = append(out, policy.Rule{
			ID:        r.ID,
			Enabled:   r.Enabled,
			IP:        r.IP,
			Model:     r.Model,
			Action:    r.Action,
			RPMLimit:  r.RPMLimit,
			Note:      r.Note,
			CreatedAt: r.CreatedAt,
		})
	}
	return out
}

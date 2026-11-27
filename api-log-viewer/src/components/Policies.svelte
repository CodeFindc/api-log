<script lang="ts">
  import { t } from '../lib/i18n.svelte';

  interface IPModelRateStat {
    ip: string;
    model: string;
    total_requests: number;
    current_rpm: number;
    peak_rpm: number;
    avg_rpm: number;
    err_count: number;
    last_seen: string;
    per_minute: number[];
  }

  interface PolicyRule {
    id: string;
    enabled: boolean;
    ip: string;
    model: string;
    action: 'block' | 'rate_limit';
    rpm_limit?: number;
    note?: string;
    created_at?: string;
  }

  interface Props {
    authFetch: (path: string, opts?: RequestInit) => Promise<Response>;
  }

  const { authFetch }: Props = $props();

  let stats = $state<IPModelRateStat[]>([]);
  let rules = $state<PolicyRule[]>([]);
  let disabled = $state<boolean>(false);
  let loading = $state<boolean>(false);
  let errMsg = $state<string>('');
  let ipFilter = $state<string>('');
  let modelFilter = $state<string>('');
  let generatedAt = $state<string>('');

  // Modal / inline editor state
  let editorOpen = $state<boolean>(false);
  let saving = $state<boolean>(false);
  let formError = $state<string>('');
  let editId = $state<string>('');
  let editIp = $state<string>('');
  let editModel = $state<string>('');
  let editAction = $state<'rate_limit' | 'block'>('rate_limit');
  let editRpm = $state<number>(10);
  let editEnabled = $state<boolean>(true);
  let editNote = $state<string>('');

  async function loadAll() {
    loading = true;
    errMsg = '';
    try {
      const qs = new URLSearchParams({ minutes: '60' });
      if (ipFilter.trim()) qs.set('ip', ipFilter.trim());
      if (modelFilter.trim()) qs.set('model', modelFilter.trim());

      const [rStats, rRules] = await Promise.all([
        authFetch('api/policies/stats?' + qs.toString()),
        authFetch('api/config/policies'),
      ]);
      if (rStats.status === 404 || rRules.status === 404) {
        disabled = true;
        loading = false;
        return;
      }
      disabled = false;
      if (!rStats.ok) throw new Error(`stats HTTP ${rStats.status}`);
      if (!rRules.ok) throw new Error(`policies HTTP ${rRules.status}`);

      const jStats = await rStats.json();
      const jRules = await rRules.json();
      stats = (jStats.stats || []) as IPModelRateStat[];
      generatedAt = jStats.generated_at || '';
      rules = (jRules.rules || []) as PolicyRule[];
    } catch (e: any) {
      errMsg = e?.message || String(e);
    } finally {
      loading = false;
    }
  }

  $effect(() => {
    loadAll();
    const timer = setInterval(() => {
      if (!editorOpen) loadAll();
    }, 10_000);
    return () => clearInterval(timer);
  });

  function openNewRule(prefill?: { ip?: string; model?: string; action?: 'rate_limit' | 'block'; rpm?: number }) {
    editId = '';
    editIp = prefill?.ip ?? '';
    editModel = prefill?.model ?? '*';
    editAction = prefill?.action ?? 'rate_limit';
    editRpm = prefill?.rpm ?? 10;
    editEnabled = true;
    editNote = '';
    formError = '';
    editorOpen = true;
  }

  function openEditRule(r: PolicyRule) {
    editId = r.id;
    editIp = r.ip;
    editModel = r.model;
    editAction = r.action;
    editRpm = r.rpm_limit ?? 10;
    editEnabled = r.enabled;
    editNote = r.note ?? '';
    formError = '';
    editorOpen = true;
  }

  async function saveRule() {
    formError = '';
    const ip = editIp.trim();
    const model = editModel.trim();
    if (!ip) {
      formError = t('policies.errIpRequired');
      return;
    }
    if (!model) {
      formError = t('policies.errModelRequired');
      return;
    }
    if (editAction === 'rate_limit' && (!Number.isFinite(editRpm) || editRpm <= 0)) {
      formError = t('policies.errRpmPositive');
      return;
    }

    saving = true;
    try {
      const payload: Record<string, unknown> = {
        id: editId || undefined,
        enabled: editEnabled,
        ip,
        model,
        action: editAction,
        note: editNote.trim() || undefined,
      };
      if (editAction === 'rate_limit') {
        payload.rpm_limit = Math.floor(editRpm);
      }
      const r = await authFetch('api/config/policies', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      });
      const j = await r.json();
      if (!r.ok) {
        formError = j?.detail || j?.error || `HTTP ${r.status}`;
        return;
      }
      rules = (j.rules || []) as PolicyRule[];
      editorOpen = false;
    } catch (e: any) {
      formError = e?.message || String(e);
    } finally {
      saving = false;
    }
  }

  async function quickBlock(ip: string, model: string) {
    errMsg = '';
    try {
      const r = await authFetch('api/config/policies', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          enabled: true,
          ip,
          model,
          action: 'block',
        }),
      });
      const j = await r.json();
      if (!r.ok) throw new Error(j?.detail || j?.error || `HTTP ${r.status}`);
      rules = (j.rules || []) as PolicyRule[];
    } catch (e: any) {
      errMsg = e?.message || String(e);
    }
  }

  async function toggleRule(rule: PolicyRule) {
    errMsg = '';
    try {
      const r = await authFetch('api/config/policies', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ ...rule, enabled: !rule.enabled }),
      });
      const j = await r.json();
      if (!r.ok) throw new Error(j?.detail || j?.error || `HTTP ${r.status}`);
      rules = (j.rules || []) as PolicyRule[];
    } catch (e: any) {
      errMsg = e?.message || String(e);
    }
  }

  async function deleteRule(id: string) {
    errMsg = '';
    try {
      const r = await authFetch('api/config/policies/' + encodeURIComponent(id), {
        method: 'DELETE',
      });
      const j = await r.json();
      if (!r.ok) throw new Error(j?.detail || j?.error || `HTTP ${r.status}`);
      rules = (j.rules || []) as PolicyRule[];
    } catch (e: any) {
      errMsg = e?.message || String(e);
    }
  }

  function matchRuleFor(ip: string, model: string): PolicyRule | null {
    let best: PolicyRule | null = null;
    const ml = model.toLowerCase();
    for (const r of rules) {
      if (!r.enabled) continue;
      const ipMatch =
        r.ip === '*' ||
        r.ip === ip ||
        (r.ip.endsWith('*') && ip.startsWith(r.ip.slice(0, -1)));
      if (!ipMatch) continue;
      const rm = r.model.toLowerCase();
      const modelMatch =
        rm === '*' ||
        rm === ml ||
        (rm.endsWith('*') && ml.startsWith(rm.slice(0, -1)));
      if (!modelMatch) continue;
      if (r.action === 'block') return r;
      if (!best || (r.rpm_limit ?? Infinity) < (best.rpm_limit ?? Infinity)) {
        best = r;
      }
    }
    return best;
  }

  function sparkPoints(series: number[]): string {
    if (!series || series.length === 0) return '';
    const max = Math.max(1, ...series);
    const w = 120;
    const h = 22;
    const step = series.length > 1 ? w / (series.length - 1) : w;
    return series
      .map((v, i) => `${(i * step).toFixed(1)},${(h - (v / max) * (h - 2) - 1).toFixed(1)}`)
      .join(' ');
  }
</script>

<div class="policies">
  <div class="page-container">
    {#if disabled}
      <div class="card notice">
        <h2>{t('policies.disabledTitle')}</h2>
        <p>{t('policies.disabledNote')}</p>
        <code>APILOG_POLICY_ENABLED=true</code>
      </div>
    {:else}
      {#if errMsg}
        <div class="err-banner">{errMsg}</div>
      {/if}

      <!-- Section 1: 1h IP x Model Per-Minute Request Rate Stats -->
      <section class="card">
        <div class="card-head">
          <div>
            <h2>{t('policies.statsTitle')}</h2>
            <p class="sub">{t('policies.statsSub')}</p>
          </div>
          <div class="controls">
            <input
              class="input"
              placeholder={t('policies.filterIp')}
              bind:value={ipFilter}
              onkeydown={(e) => e.key === 'Enter' && loadAll()}
            />
            <input
              class="input"
              placeholder={t('policies.filterModel')}
              bind:value={modelFilter}
              onkeydown={(e) => e.key === 'Enter' && loadAll()}
            />
            <button type="button" class="btn" onclick={loadAll} disabled={loading}>
              {loading ? t('ui.loading') : t('ui.reload')}
            </button>
          </div>
        </div>

        {#if stats.length === 0}
          <p class="empty">{t('policies.noStats')}</p>
        {:else}
          <div class="tbl-wrap">
            <table>
              <thead>
                <tr>
                  <th>{t('policies.colIp')}</th>
                  <th>{t('policies.colModel')}</th>
                  <th class="num">{t('policies.colTotal')}</th>
                  <th class="num">{t('policies.colCurrentRpm')}</th>
                  <th class="num">{t('policies.colPeakRpm')}</th>
                  <th class="num">{t('policies.colAvgRpm')}</th>
                  <th>{t('policies.colTrend')}</th>
                  <th>{t('policies.colActivePolicy')}</th>
                  <th>{t('policies.colActions')}</th>
                </tr>
              </thead>
              <tbody>
                {#each stats as row (`${row.ip}|${row.model}`)}
                  {@const matched = matchRuleFor(row.ip, row.model)}
                  <tr>
                    <td class="mono">{row.ip}</td>
                    <td class="mono">{row.model}</td>
                    <td class="num mono">{row.total_requests}</td>
                    <td class="num mono">{row.current_rpm}</td>
                    <td class="num mono">{row.peak_rpm}</td>
                    <td class="num mono">{row.avg_rpm.toFixed(2)}</td>
                    <td>
                      <svg class="spark" viewBox="0 0 120 22" preserveAspectRatio="none" aria-label="60m trend">
                        <polyline fill="none" stroke="currentColor" stroke-width="1.4" points={sparkPoints(row.per_minute)} />
                      </svg>
                    </td>
                    <td>
                      {#if matched}
                        {#if matched.action === 'block'}
                          <span class="badge bad">{t('policies.badgeBlocked')}</span>
                        {:else}
                          <span class="badge warn">{t('policies.badgeRateLimit', { rpm: matched.rpm_limit ?? 0 })}</span>
                        {/if}
                      {:else}
                        <span class="dim">{t('ui.dash')}</span>
                      {/if}
                    </td>
                    <td class="row-actions">
                      <button
                        type="button"
                        class="btn-sm"
                        onclick={() =>
                          openNewRule({
                            ip: row.ip,
                            model: row.model,
                            action: 'rate_limit',
                            rpm: Math.max(1, Math.ceil(row.peak_rpm || 10)),
                          })}
                      >{t('policies.btnLimit')}</button>
                      <button
                        type="button"
                        class="btn-sm danger"
                        onclick={() => quickBlock(row.ip, row.model)}
                      >{t('policies.btnBlock')}</button>
                    </td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
          {#if generatedAt}
            <div class="foot-meta">{generatedAt}</div>
          {/if}
        {/if}
      </section>

      <!-- Section 2: Policy Rules Management -->
      <section class="card">
        <div class="card-head">
          <div>
            <h2>{t('policies.rulesTitle')}</h2>
            <p class="sub">{t('policies.rulesSub')}</p>
          </div>
          <button type="button" class="btn primary" onclick={() => openNewRule()}>
            + {t('policies.addRule')}
          </button>
        </div>

        {#if editorOpen}
          <div class="editor">
            <div class="editor-grid">
              <label>
                <span>{t('policies.colIp')}</span>
                <input class="input" bind:value={editIp} placeholder="192.168.110.50 / 192.168.110.* / 10.0.0.0/24 / *" />
              </label>
              <label>
                <span>{t('policies.colModel')}</span>
                <input class="input" bind:value={editModel} placeholder="gpt-4o / claude-* / *" />
              </label>
              <label>
                <span>{t('policies.colAction')}</span>
                <select class="input" bind:value={editAction}>
                  <option value="rate_limit">{t('policies.actionRateLimit')}</option>
                  <option value="block">{t('policies.actionBlock')}</option>
                </select>
              </label>
              {#if editAction === 'rate_limit'}
                <label>
                  <span>{t('policies.rpmLimit')}</span>
                  <input class="input" type="number" min="1" bind:value={editRpm} />
                </label>
              {/if}
              <label>
                <span>{t('policies.note')}</span>
                <input class="input" bind:value={editNote} placeholder={t('policies.notePlaceholder')} />
              </label>
            </div>
            {#if formError}
              <div class="err-inline">{formError}</div>
            {/if}
            <div class="editor-actions">
              <label class="chk">
                <input type="checkbox" bind:checked={editEnabled} />
                <span>{t('policies.enabled')}</span>
              </label>
              <div class="spacer"></div>
              <button type="button" class="btn" onclick={() => (editorOpen = false)}>{t('ui.cancel')}</button>
              <button type="button" class="btn primary" onclick={saveRule} disabled={saving}>
                {saving ? t('ui.loading') : t('ui.save')}
              </button>
            </div>
          </div>
        {/if}

        {#if rules.length === 0}
          <p class="empty">{t('policies.noRules')}</p>
        {:else}
          <div class="tbl-wrap">
            <table>
              <thead>
                <tr>
                  <th>{t('policies.colStatus')}</th>
                  <th>{t('policies.colIp')}</th>
                  <th>{t('policies.colModel')}</th>
                  <th>{t('policies.colAction')}</th>
                  <th>{t('policies.note')}</th>
                  <th>{t('policies.colActions')}</th>
                </tr>
              </thead>
              <tbody>
                {#each rules as rule (rule.id)}
                  <tr class:off={!rule.enabled}>
                    <td>
                      <button type="button" class="btn-sm" onclick={() => toggleRule(rule)}>
                        {rule.enabled ? t('policies.stateOn') : t('policies.stateOff')}
                      </button>
                    </td>
                    <td class="mono">{rule.ip}</td>
                    <td class="mono">{rule.model}</td>
                    <td>
                      {#if rule.action === 'block'}
                        <span class="badge bad">{t('policies.badgeBlocked')}</span>
                      {:else}
                        <span class="badge warn">{t('policies.badgeRateLimit', { rpm: rule.rpm_limit ?? 0 })}</span>
                      {/if}
                    </td>
                    <td class="dim">{rule.note || '—'}</td>
                    <td class="row-actions">
                      <button type="button" class="btn-sm" onclick={() => openEditRule(rule)}>{t('policies.btnEdit')}</button>
                      <button type="button" class="btn-sm danger" onclick={() => deleteRule(rule.id)}>{t('policies.btnDelete')}</button>
                    </td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
        {/if}
      </section>
    {/if}
  </div>
</div>

<style>
  .policies {
    display: flex;
    flex-direction: column;
    overflow: auto;
    flex: 1;
    min-height: 0;
  }
  .policies :global(.page-container) {
    display: flex;
    flex-direction: column;
    gap: var(--space-section, 20px);
    padding: 20px;
    max-width: 1240px;
    width: 100%;
    margin: 0 auto;
  }
  .card {
    background: var(--surface);
    border: 1px solid var(--border);
    border-radius: var(--radius-md, 6px);
    padding: 16px;
  }
  .notice code {
    display: inline-block;
    margin-top: 8px;
    padding: 4px 8px;
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: 4px;
    font-family: var(--font-mono);
  }
  .card-head {
    display: flex;
    justify-content: space-between;
    align-items: flex-start;
    gap: 12px;
    flex-wrap: wrap;
    margin-bottom: 12px;
  }
  h2 {
    margin: 0;
    font-size: 14px;
    font-weight: 600;
    color: var(--fg);
  }
  .sub {
    margin: 4px 0 0;
    font-size: 12px;
    color: var(--fg-muted);
  }
  .controls {
    display: flex;
    gap: 8px;
    align-items: center;
    flex-wrap: wrap;
  }
  .input {
    background: var(--bg);
    color: var(--fg);
    border: 1px solid var(--border);
    border-radius: var(--radius-md, 4px);
    padding: 5px 8px;
    font-family: var(--font-mono);
    font-size: 12px;
  }
  .btn, .btn-sm {
    background: transparent;
    color: var(--fg-muted);
    border: 1px solid var(--border-strong, var(--border));
    border-radius: var(--radius-md, 4px);
    padding: 5px 10px;
    font-size: 12px;
    cursor: pointer;
  }
  .btn-sm {
    padding: 2px 8px;
    font-size: 11px;
  }
  .btn:hover, .btn-sm:hover {
    color: var(--fg);
    border-color: var(--fg);
  }
  .btn.primary {
    border-color: var(--accent);
    color: var(--accent);
  }
  .btn-sm.danger:hover {
    color: var(--err);
    border-color: var(--err);
  }
  .tbl-wrap {
    overflow-x: auto;
  }
  table {
    width: 100%;
    border-collapse: collapse;
    font-size: 12px;
  }
  th {
    text-align: left;
    padding: 6px 8px;
    color: var(--fg-muted);
    font-size: 11px;
    font-weight: 500;
    border-bottom: 1px solid var(--border);
    white-space: nowrap;
  }
  td {
    padding: 7px 8px;
    border-bottom: 1px solid var(--border);
    white-space: nowrap;
  }
  tr.off {
    opacity: 0.55;
  }
  .num {
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
  .mono {
    font-family: var(--font-mono);
  }
  .dim {
    color: var(--fg-dim);
  }
  .spark {
    width: 120px;
    height: 22px;
    color: var(--accent);
    display: block;
  }
  .badge {
    display: inline-block;
    padding: 1px 6px;
    border-radius: 4px;
    font-size: 11px;
    font-family: var(--font-mono);
    border: 1px solid currentColor;
  }
  .badge.bad {
    color: var(--err);
  }
  .badge.warn {
    color: var(--warn);
  }
  .row-actions {
    display: flex;
    gap: 6px;
  }
  .editor {
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: 6px;
    padding: 12px;
    margin-bottom: 14px;
  }
  .editor-grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
    gap: 10px;
  }
  .editor-grid label {
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: 11px;
    color: var(--fg-muted);
  }
  .editor-actions {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-top: 12px;
  }
  .chk {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: 12px;
    color: var(--fg);
  }
  .spacer {
    flex: 1;
  }
  .err-banner, .err-inline {
    color: var(--err);
    font-size: 12px;
    margin-top: 8px;
  }
  .empty {
    color: var(--fg-muted);
    font-size: 12px;
    margin: 8px 0;
  }
  .foot-meta {
    margin-top: 8px;
    font-size: 11px;
    color: var(--fg-dim);
    font-family: var(--font-mono);
    text-align: right;
  }
</style>

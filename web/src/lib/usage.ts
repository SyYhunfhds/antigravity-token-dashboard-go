import type {
  CacheCoachingData,
  CacheFlipIncident,
  CallRow,
  DistributionRow,
  HierarchyFilter,
  OverviewBucket,
  OverviewGrain,
  OverviewRangePreset,
  PricingModel,
  RateTable,
  TeamUsagePayload,
  TelemetryConversation,
  TelemetryData,
  TelemetryTurn,
  TurnsStore,
  UsageRangePreset,
} from '../types/telemetry';
import { formatLocalDate, formatShortStamp, normalizeHexColor, TEAM_COLOR_PRESETS } from './format';

export const OVERVIEW_HOUR_MS = 3_600_000;
export const USAGE_WEEK_MS = 7 * 86_400_000;
export const USAGE_CYCLE_SLACK_MS = 10_000;
export const TEAM_ALL_GROUPS_ID = '__all__';
export const SWARM_WORKTREE_RE = /^swarm-.+-[0-9a-f]{8}$/i;

export interface CycleTrackBound {
  start: number;
  end: number;
  reset: number;
  confirmed: boolean;
  source?: string;
}

export interface TimeWindow {
  start: number | null;
  end: number | null;
  confirmed?: boolean;
  tracks?: Record<string, CycleTrackBound>;
  groupTracks?: Map<string, Record<string, CycleTrackBound>>;
}

export function resolveConvoWorkspaces(convos: readonly TelemetryConversation[]): Map<string, string> {
  const byId = new Map<string, TelemetryConversation>();
  for (const convo of convos) {
    if (convo?.convo_id) byId.set(convo.convo_id, convo);
  }
  const direct = new Map<string, string>();
  const byWorktree = new Map<string, string>();
  for (const convo of convos) {
    const own = convo.workspace_name || convo.workspace || '';
    if (!SWARM_WORKTREE_RE.test(own)) {
      direct.set(convo.convo_id, own);
      continue;
    }
    const seen = new Set<string>([convo.convo_id]);
    let cur: TelemetryConversation | undefined = convo;
    while (cur) {
      const pid = cur.parent_convo_id || cur.parent_id;
      if (!pid || seen.has(pid)) break;
      seen.add(pid);
      const parent = byId.get(pid);
      if (!parent) break;
      const pws = parent.workspace_name || parent.workspace || '';
      if (pws && !SWARM_WORKTREE_RE.test(pws)) {
        direct.set(convo.convo_id, pws);
        if (!byWorktree.has(own)) byWorktree.set(own, pws);
        break;
      }
      cur = parent;
    }
  }
  const resolved = new Map<string, string>();
  for (const convo of convos) {
    const own = convo.workspace_name || convo.workspace || '';
    resolved.set(convo.convo_id, direct.get(convo.convo_id) || byWorktree.get(own) || own);
  }
  return resolved;
}

export function normalizeSwarmWorkspaces(data: TelemetryData | null | undefined): void {
  const convos = data?.conversations;
  if (!Array.isArray(convos) || !convos.length) return;
  const byId = new Map<string, TelemetryConversation>();
  for (const convo of convos) {
    if (convo?.convo_id) byId.set(convo.convo_id, convo);
  }
  const direct = new Map<string, string>();
  const byWorktree = new Map<string, string>();
  for (const convo of convos) {
    const own = convo.workspace_name || convo.workspace || '';
    if (!SWARM_WORKTREE_RE.test(own)) continue;
    const seen = new Set<string>([convo.convo_id]);
    let cur: TelemetryConversation | undefined = convo;
    while (cur) {
      const pid = cur.parent_convo_id || cur.parent_id;
      if (!pid || seen.has(pid)) break;
      seen.add(pid);
      const parent = byId.get(pid);
      if (!parent) break;
      const pws = parent.workspace_name || parent.workspace || '';
      if (pws && !SWARM_WORKTREE_RE.test(pws)) {
        direct.set(convo.convo_id, pws);
        if (!byWorktree.has(own)) byWorktree.set(own, pws);
        break;
      }
      cur = parent;
    }
  }
  if (!direct.size && !byWorktree.size) return;
  for (const convo of convos) {
    const own = convo.workspace_name || convo.workspace || '';
    const mapped = direct.get(convo.convo_id) || byWorktree.get(own);
    if (mapped) {
      convo.workspace = mapped;
      convo.workspace_name = mapped;
    }
  }
  if (Array.isArray(data?.workspaces)) {
    const merged = new Map<string, { workspace: string; conversation_count: number }>();
    for (const item of data.workspaces) {
      if (!item || typeof item !== 'object') continue;
      const name = byWorktree.get(item.workspace) || item.workspace;
      const existing = merged.get(name);
      if (!existing) {
        merged.set(name, { ...item, workspace: name });
      } else {
        existing.conversation_count = (existing.conversation_count || 0) + (item.conversation_count || 0);
      }
    }
    data.workspaces = [...merged.values()];
  }
}

export function parseTs(value: string | number | undefined | null): number | null {
  if (value == null || value === '') return null;
  const ms = typeof value === 'number' ? value : Date.parse(value);
  return Number.isNaN(ms) ? null : ms;
}

export function isSubagent(convo: TelemetryConversation): boolean {
  return Boolean(convo.is_subagent || convo.parent_convo_id || convo.parent_id);
}

export function turnsOfConvo(
  convo: TelemetryConversation,
  turnsStore: TurnsStore | null,
  hasTurnsRevision: boolean,
): TelemetryTurn[] {
  if (convo.usage_scoped && Array.isArray(convo.turns)) return convo.turns;
  if (turnsStore && convo.convo_id && Array.isArray(turnsStore[convo.convo_id])) {
    return turnsStore[convo.convo_id];
  }
  if (!hasTurnsRevision && Array.isArray(convo.turns)) return convo.turns;
  return [];
}

export function pricingEntry(modelId: string | undefined, pricing: Record<string, PricingModel>): PricingModel | undefined {
  const raw = String(modelId ?? '');
  if (Object.prototype.hasOwnProperty.call(pricing, raw)) return pricing[raw];
  const placeholder = /^MODEL_PLACEHOLDER_M([0-9]{1,9})$/i.exec(raw);
  const digits = placeholder?.[1] ?? (/^[0-9]{3}$/.test(raw) ? raw : null);
  if (digits != null) {
    return pricing[String(Number(digits) + (digits.length <= 3 ? 1000 : 0))];
  }
  return undefined;
}

export function modelNameOf(turn: Pick<TelemetryTurn, 'model_id' | 'model_name'>, pricing: Record<string, PricingModel>): string {
  const entry = pricingEntry(turn.model_id, pricing);
  if (entry?.name) return entry.name;
  const fallback = turn.model_name;
  if (fallback && !/^Model\s+\d+$/i.test(fallback)) return fallback;
  return turn.model_id ? `未登记模型 ${turn.model_id}` : '未知模型';
}

export function overviewModelOf(turn: Pick<TelemetryTurn, 'model_id' | 'model_name'>, pricing: Record<string, PricingModel>): { key: string; label: string } {
  const name = modelNameOf(turn, pricing);
  const entry = pricingEntry(turn.model_id, pricing);
  const stripEffort = (label: string) =>
    label.replace(/\s*\((?:Low|Medium|High|XHigh|Minimal|Thinking)\)$/i, '');
  let label = stripEffort(entry?.canonical_name || entry?.taxonomy_name || name);
  const orchestrator = /^Orchestrator(?:\s+Executor)?\s*\(([^)]+)\)$/i.exec(label);
  if (orchestrator) {
    const family = orchestrator[1].trim().toLowerCase();
    for (const candidate of Object.values(pricing)) {
      const base = stripEffort(candidate.canonical_name || candidate.taxonomy_name || candidate.name || '');
      const lower = base.toLowerCase();
      if (lower === `gemini 4 ${family}` || lower === family) {
        label = base;
        break;
      }
    }
  }
  return { key: label.toLowerCase(), label };
}

export function ratesOn(entry: PricingModel, timestamp: string | number | undefined): RateTable | undefined {
  let rates = entry.rates_per_million;
  const changes = Object.entries(entry.changes_on || {});
  if (changes.length && timestamp != null) {
    const naive =
      typeof timestamp === 'string' &&
      /^\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?$/.test(timestamp);
    const instant = new Date(naive ? `${timestamp}Z` : timestamp);
    if (Number.isFinite(instant.getTime())) {
      const day = instant.toISOString().slice(0, 10);
      let effective = '';
      for (const [date, change] of changes) {
        if (date > effective && date <= day) {
          rates = change;
          effective = date;
        }
      }
    }
  }
  if (!rates) return undefined;
  const raw = rates as RateTable & { input?: number; cache_read?: number; output?: number };
  if (
    raw.prompt_uncached == null &&
    raw.prompt_cached == null &&
    raw.candidate_output == null &&
    (raw.input != null || raw.cache_read != null || raw.output != null)
  ) {
    return {
      ...raw,
      prompt_uncached: raw.input,
      prompt_cached: raw.cache_read,
      candidate_output: raw.output,
    };
  }
  return rates;
}

export function quotaMultiplierOf(modelId: string | undefined, pricing: Record<string, PricingModel>): number {
  const entry = pricingEntry(modelId, pricing);
  const m = Number(entry?.quota_multiplier);
  return Number.isFinite(m) && m > 0 ? m : 1;
}

export function rateCostOf(
  modelId: string | undefined,
  pricing: Record<string, PricingModel>,
  timestamp: string | number | undefined,
  input: number | null,
  cached: number | null,
  output: number | null,
): number | null {
  if (
    modelId === 'default' ||
    input == null ||
    cached == null ||
    output == null ||
    !Number.isSafeInteger(input) ||
    !Number.isSafeInteger(cached) ||
    !Number.isSafeInteger(output) ||
    input < 0 ||
    cached < 0 ||
    output < 0
  ) {
    return null;
  }
  const entry = pricingEntry(modelId, pricing);
  if (!entry) return null;
  const rates = ratesOn(entry, timestamp);
  const u = rates?.prompt_uncached;
  const c = rates?.prompt_cached;
  const o = rates?.candidate_output;
  if (u == null || c == null || o == null || !Number.isFinite(u) || !Number.isFinite(c) || !Number.isFinite(o)) {
    return null;
  }
  return (input * u + cached * c + output * o) / 1_000_000;
}

export function quotaTrackOf(turn: Pick<TelemetryTurn, 'model_id' | 'quota_track'>, data: TelemetryData | null): string | undefined {
  const catalog = data?.catalog || {};
  const model = (catalog.models || {})[turn.model_id || ''] || {};
  const p = (data?.pricing_models || {})[turn.model_id || ''] || {};
  const family = (catalog.families || {})[model.family || p.family || ''] || {};
  return turn.quota_track || model.track_id || family.track_id;
}

export function cycleBounds(now: number, data: TelemetryData | null): TimeWindow {
  const providers = data?.quotas?.providers || {};
  const fallback: CycleTrackBound = { start: 0, end: 0, reset: 0, confirmed: false };
  const tracks: Record<string, CycleTrackBound> = {};
  for (const providerId of ['gemini', 'claude_gpt'] as const) {
    const weekly = providers[providerId]?.weekly;
    const cycle = weekly?.account_cycle;
    const end = cycle
      ? cycle.known
        ? parseTs(cycle.reset)
        : null
      : weekly?.live_desktop_sync
        ? parseTs(weekly.reset_time)
        : null;
    const start = cycle ? parseTs(cycle.start) : end !== null ? end - USAGE_WEEK_MS : null;
    tracks[providerId] =
      start !== null && end !== null && end > now && start <= now && start < end
        ? { start, end: now, reset: end, confirmed: true, source: cycle?.source }
        : fallback;
  }
  return { start: null, end: null, confirmed: false, tracks };
}

export function inTimeWindow(timestamp: string | undefined, win: TimeWindow): boolean {
  const t = parseTs(timestamp);
  if (t === null) return win.start === null && win.end === null;
  if (win.start !== null && t < win.start) return false;
  if (win.end !== null && t > win.end) return false;
  return true;
}

export function turnInWindow(turn: TelemetryTurn, win: TimeWindow, data: TelemetryData | null): boolean {
  if (win.tracks) {
    const trackId = quotaTrackOf(turn, data);
    const bounds = trackId ? win.tracks[trackId] : undefined;
    if (!bounds || !bounds.confirmed) return false;
    return inTimeWindow(turn.timestamp, {
      start: bounds.start - USAGE_CYCLE_SLACK_MS,
      end: bounds.end,
    });
  }
  return inTimeWindow(turn.timestamp, win);
}

export function usageWindowBounds(
  range: UsageRangePreset | string,
  now: number,
  data: TelemetryData | null,
  custom?: { start: string; end: string } | null,
): TimeWindow {
  if (range === 'all') return { start: null, end: null };
  if (range === '24h' || range === 'last24Hours') return { start: now - 86_400_000, end: now };
  if (range === '7d') {
    const today = new Date(now);
    today.setHours(0, 0, 0, 0);
    const d = new Date(today);
    d.setDate(d.getDate() - 6);
    return { start: d.getTime(), end: now };
  }
  if (range === 'custom') {
    const start = custom?.start ? new Date(`${custom.start}T00:00:00`).getTime() : null;
    let end: number | null = null;
    if (custom?.end) {
      const d = new Date(`${custom.end}T00:00:00`);
      d.setDate(d.getDate() + 1);
      end = d.getTime() - 1;
    }
    return { start: Number.isFinite(start) ? start : null, end: Number.isFinite(end) ? end : null };
  }
  return overviewWindowBounds(range as OverviewRangePreset, now, data, custom);
}

export function overviewWindowBounds(
  range: OverviewRangePreset,
  now: number,
  data: TelemetryData | null,
  custom?: { start: string; end: string } | null,
): TimeWindow {
  const today = new Date(now);
  today.setHours(0, 0, 0, 0);
  switch (range) {
    case 'today':
      return { start: today.getTime(), end: now };
    case 'yesterday': {
      const end = today.getTime() - 1;
      const d = new Date(today);
      d.setDate(d.getDate() - 1);
      return { start: d.getTime(), end };
    }
    case '7days': {
      const d = new Date(today);
      d.setDate(d.getDate() - 6);
      return { start: d.getTime(), end: now };
    }
    case '14days': {
      const d = new Date(today);
      d.setDate(d.getDate() - 13);
      return { start: d.getTime(), end: now };
    }
    case '30days': {
      const d = new Date(today);
      d.setDate(d.getDate() - 29);
      return { start: d.getTime(), end: now };
    }
    case 'thisMonth':
      return { start: new Date(today.getFullYear(), today.getMonth(), 1).getTime(), end: now };
    case 'lastMonth':
      return {
        start: new Date(today.getFullYear(), today.getMonth() - 1, 1).getTime(),
        end: new Date(today.getFullYear(), today.getMonth(), 1).getTime() - 1,
      };
    case 'cycle':
      return cycleBounds(now, data);
    case 'last24Hours':
      return { start: now - 86_400_000, end: now };
    case 'custom':
    default:
      return usageWindowBounds('custom', now, data, custom);
  }
}

export function windowLabel(win: TimeWindow): string {
  if (win.tracks) {
    const ids = ['gemini', 'claude_gpt'] as const;
    if (ids.every((id) => !win.tracks?.[id]?.confirmed)) {
      return '本周期暂不可用：未获取账号重置时间。请打开 Antigravity 并等待后台同步。查看历史请另选“近 7 天”或“全部”。';
    }
    return (
      ids
        .map((id) => {
          const track = win.tracks![id];
          const name = id === 'gemini' ? 'Gemini' : 'Claude/GPT';
          return (
            name +
            (track?.confirmed
              ? `：${formatShortStamp(track.start)} 起，重置 ${formatShortStamp(track.reset)}${track.source === 'cached' ? '（上次同步）' : ''}`
              : '：周期未知，未计入本周期统计')
          );
        })
        .join('；') + '（均统计至当前时间）'
    );
  }
  if (win.start === null && win.end === null) return '全部历史';
  if (win.start === null) return `截至 ${formatShortStamp(win.end!)}`;
  if (win.end === null) return `${formatShortStamp(win.start)} 起`;
  return `${formatShortStamp(win.start)} ~ ${formatShortStamp(win.end)}`;
}

export function bucketStart(ts: number, grain: OverviewGrain): number {
  if (grain === 'day') return new Date(ts).setHours(0, 0, 0, 0);
  return Math.floor(ts / OVERVIEW_HOUR_MS) * OVERVIEW_HOUR_MS;
}

function addCost(obj: { cost_usd: number | null; actual_cost_usd?: number | null }, amount: number | null, field: 'cost_usd' | 'actual_cost_usd' = 'cost_usd') {
  if (amount == null) {
    if (obj[field] === undefined) obj[field] = null;
    return;
  }
  obj[field] = (obj[field] ?? 0) + amount;
}

function buildOverviewBuckets(
  byTime: Map<number, Omit<OverviewBucket, 'date'>>,
  grain: OverviewGrain,
  start: number,
  end: number,
  empty: Omit<OverviewBucket, 'date'>,
): OverviewBucket[] {
  if (!byTime.size) return [];
  const buckets: OverviewBucket[] = [];
  for (let ts = bucketStart(start, grain); ts <= end; ) {
    const date =
      formatLocalDate(ts) + (grain === 'hour' ? ` ${formatShortStamp(ts).split(' ')[1]}` : '');
    const found = byTime.get(ts);
    buckets.push({
      date,
      ...(found ?? { ...empty, groups: new Map(), groupCosts: new Map() }),
    });
    if (grain === 'hour') {
      ts += OVERVIEW_HOUR_MS;
    } else {
      const day = new Date(ts);
      day.setDate(day.getDate() + 1);
      ts = bucketStart(day.getTime(), grain);
    }
  }
  return buckets;
}

interface InternalGroup {
  key: string;
  label: string;
  color?: string | null;
  tokens: number;
  calls: number | null;
  cost_usd: number | null;
  actual_cost_usd: number | null;
  pairs: Map<string, { tokens: number; calls: number | null; cost_usd: number | null; actual_cost_usd: number | null }>;
}

function toDistributionRows(groups: Map<string, InternalGroup>, counterpart: Map<string, InternalGroup>): DistributionRow[] {
  const byTokens = (a: { tokens: number; label: string }, b: { tokens: number; label: string }) =>
    b.tokens - a.tokens || a.label.localeCompare(b.label);
  return [...groups.values()]
    .map(({ pairs, ...row }) => ({
      ...row,
      breakdown: [...pairs]
        .map(([key, amount]) => ({
          key,
          label: counterpart.get(key)?.label || key,
          ...amount,
        }))
        .sort(byTokens),
    }))
    .sort(byTokens);
}

export function aggregatePersonalOverview(
  data: TelemetryData,
  turnsStore: TurnsStore | null,
  win: TimeWindow,
  grain: OverviewGrain,
  start: number,
  end: number,
): { skipped: number; buckets: OverviewBucket[]; models: DistributionRow[]; groups: DistributionRow[] } {
  const pricing = data.pricing_models || {};
  const convos = data.conversations || [];
  const hasRev = Boolean(data.turns_revision);
  const models = new Map<string, InternalGroup>();
  const workspaces = new Map<string, InternalGroup>();
  const byTime = new Map<number, Omit<OverviewBucket, 'date'>>();
  const resolvedWorkspaces = resolveConvoWorkspaces(convos);
  const turnModelCache = new Map<
    string,
    {
      modelKey: string;
      label: string;
      entry: PricingModel | undefined;
      hasChangesOn: boolean;
      multiplier: number;
    }
  >();
  const describeTurnModel = (turn: Pick<TelemetryTurn, 'model_id' | 'model_name'>) => {
    const cacheKey = `${turn.model_id ?? ''}\0${turn.model_name ?? ''}`;
    let info = turnModelCache.get(cacheKey);
    if (!info) {
      const overview = overviewModelOf(turn, pricing);
      const entry = pricingEntry(turn.model_id, pricing);
      info = {
        modelKey: overview.key,
        label: overview.label,
        entry,
        hasChangesOn: Boolean(entry && Object.prototype.hasOwnProperty.call(entry, 'changes_on')),
        multiplier: quotaMultiplierOf(turn.model_id, pricing),
      };
      turnModelCache.set(cacheKey, info);
    }
    return info;
  };
  let skipped = 0;

  for (const convo of convos) {
    const workspace = resolvedWorkspaces.get(convo.convo_id) || convo.workspace_name || convo.workspace || '';
    const workspaceKey = workspace;
    for (const turn of turnsOfConvo(convo, turnsStore, hasRev)) {
      if (!turnInWindow(turn, win, data)) continue;
      const ts = parseTs(turn.timestamp);
      if (ts === null) continue;
      const u = turn.prompt_tokens_uncached;
      const c = turn.cached_tokens;
      const o = turn.output_tokens_total;
      if (
        u == null ||
        c == null ||
        o == null ||
        !Number.isSafeInteger(u) ||
        !Number.isSafeInteger(c) ||
        !Number.isSafeInteger(o) ||
        u < 0 ||
        c < 0 ||
        o < 0
      ) {
        skipped++;
        continue;
      }
      const tokens = u + c + o;
      const { modelKey, label, entry, hasChangesOn, multiplier } = describeTurnModel(turn);
      const estimate = turn.estimated_cost_usd;
      const amount = hasChangesOn
        ? rateCostOf(turn.model_id, pricing, turn.timestamp, u, c, o)
        : turn.model_id !== 'default' && entry?.rates_per_million && estimate != null && Number.isFinite(estimate) && estimate >= 0
          ? estimate
          : null;
      const actualAmount = amount == null ? null : amount * multiplier;

      let model = models.get(modelKey);
      if (!model) {
        model = { key: modelKey, label, tokens: 0, calls: 0, cost_usd: null, actual_cost_usd: null, pairs: new Map() };
        models.set(modelKey, model);
      }
      model.tokens += tokens;
      model.calls = (model.calls ?? 0) + 1;
      addCost(model, amount, 'cost_usd');
      addCost(model, actualAmount, 'actual_cost_usd');

      const timeKey = bucketStart(ts, grain);
      let bucket = byTime.get(timeKey);
      if (!bucket) {
        bucket = {
          input_tokens: 0,
          cache_read_tokens: 0,
          output_tokens: 0,
          cost_usd: null,
          actual_cost_usd: null,
          has_breakdown: true,
          groups: new Map(),
          groupCosts: new Map(),
        };
        byTime.set(timeKey, bucket);
      }
      bucket.input_tokens += u;
      bucket.cache_read_tokens += c;
      bucket.output_tokens += o;
      addCost(bucket, amount, 'cost_usd');
      addCost(bucket, actualAmount, 'actual_cost_usd');

      if (workspace) {
        let item = workspaces.get(workspaceKey);
        if (!item) {
          item = { key: workspaceKey, label: workspace, tokens: 0, calls: 0, cost_usd: null, actual_cost_usd: null, pairs: new Map() };
          workspaces.set(workspaceKey, item);
        }
        let pair = model.pairs.get(workspaceKey);
        if (!pair) {
          pair = { tokens: 0, calls: 0, cost_usd: null, actual_cost_usd: null };
          model.pairs.set(workspaceKey, pair);
          item.pairs.set(modelKey, pair);
        }
        pair.calls = (pair.calls ?? 0) + 1;
        pair.tokens += tokens;
        addCost(pair, amount, 'cost_usd');
        addCost(pair, actualAmount, 'actual_cost_usd');
        item.calls = (item.calls ?? 0) + 1;
        item.tokens += tokens;
        addCost(item, amount, 'cost_usd');
        addCost(item, actualAmount, 'actual_cost_usd');

        bucket.groups.set(workspaceKey, (bucket.groups.get(workspaceKey) ?? 0) + tokens);
        if (actualAmount !== null) {
          bucket.groupCosts.set(workspaceKey, (bucket.groupCosts.get(workspaceKey) ?? 0) + actualAmount);
        }
      }
    }
  }

  return {
    skipped,
    buckets: buildOverviewBuckets(byTime, grain, start, end, {
      input_tokens: 0,
      cache_read_tokens: 0,
      output_tokens: 0,
      cost_usd: 0,
      actual_cost_usd: 0,
      has_breakdown: true,
      groups: new Map(),
      groupCosts: new Map(),
    }),
    models: toDistributionRows(models, workspaces),
    groups: toDistributionRows(workspaces, models),
  };
}

export function effectiveTeamMemberColors(
  teamUsage: Pick<TeamUsagePayload, 'members' | 'member_colors' | 'member' | 'color'> | null,
): Map<string, string> {
  if (!teamUsage) return new Map();
  const ids = new Set((teamUsage.members ?? []).map(([id]) => id));
  const explicit = new Map<string, string>();
  if (teamUsage.member_colors) {
    for (const [mid, col] of Object.entries(teamUsage.member_colors)) {
      const norm = normalizeHexColor(col);
      if (norm) explicit.set(mid, norm);
    }
  }
  const own = teamUsage.member;
  const ownColor = teamUsage.color === undefined ? explicit.get(own) : normalizeHexColor(teamUsage.color);
  const ordered = [...ids].sort();
  if (own && !ids.has(own)) ordered.push(own);
  return new Map(
    ordered.map((id, index) => {
      const chosen = id === own ? ownColor : explicit.get(id);
      if (chosen) return [id, chosen];
      const color =
        TEAM_COLOR_PRESETS[index] ??
        `#${((0x64748b + (index - TEAM_COLOR_PRESETS.length) * 0x9e3779) % 0x1000000)
          .toString(16)
          .padStart(6, '0')}`;
      return [id, color];
    }),
  );
}

export function snapshotCycleTracks(
  snapshot: TeamUsagePayload | null | undefined,
  now: number,
): Record<string, CycleTrackBound> {
  const fallback: CycleTrackBound = { start: 0, end: 0, reset: 0, confirmed: false };
  const tracks: Record<string, CycleTrackBound> = { gemini: fallback, claude_gpt: fallback };
  const buckets = snapshot?.account_quota?.buckets;
  if (buckets && typeof buckets === 'object') {
    for (const [providerId, bucketKey] of [
      ['gemini', 'gemini_weekly'],
      ['claude_gpt', 'claude_weekly'],
    ] as const) {
      const reading = buckets[bucketKey];
      if (!reading || (reading.remaining_fraction ?? 0) >= 1) continue;
      const end = parseTs(reading.reset_time);
      const start = end !== null ? end - USAGE_WEEK_MS : null;
      if (start !== null && end !== null && end > now && start <= now && start < end) {
        tracks[providerId] = { start, end: now, reset: end, confirmed: true, source: 'shared' };
      }
    }
  }
  return tracks;
}

export function familyCycleBounds(
  now: number,
  options: {
    isAllGroups: boolean;
    activeGroup: string;
    teamUsage: TeamUsagePayload | null;
    teamSnapshots: ReadonlyMap<string, TeamUsagePayload>;
  },
): TimeWindow {
  const { isAllGroups, activeGroup, teamUsage, teamSnapshots } = options;
  if (isAllGroups) {
    const fallback: CycleTrackBound = { start: 0, end: 0, reset: 0, confirmed: false };
    const union: Record<string, CycleTrackBound> = { gemini: fallback, claude_gpt: fallback };
    const groupTracks = new Map<string, Record<string, CycleTrackBound>>();
    const groups = teamUsage?.groups ?? [];
    for (const g of groups) {
      const snap =
        teamSnapshots.get(g.id) ||
        (teamUsage?.group === g.id && Array.isArray(teamUsage.rows) ? teamUsage : null);
      if (!snap) continue;
      const tracks = snapshotCycleTracks(snap, now);
      groupTracks.set(g.id, tracks);
      for (const providerId of ['gemini', 'claude_gpt'] as const) {
        const t = tracks[providerId];
        if (!t.confirmed) continue;
        const cur = union[providerId];
        if (!cur.confirmed) {
          union[providerId] = { ...t };
        } else {
          union[providerId] = {
            ...cur,
            start: Math.min(cur.start, t.start),
            reset: Math.max(cur.reset, t.reset),
          };
        }
      }
    }
    return { start: null, end: null, confirmed: false, tracks: union, groupTracks };
  }
  const activeSnap =
    (activeGroup ? teamSnapshots.get(activeGroup) : null) ||
    (teamUsage && (!activeGroup || teamUsage.group === activeGroup) ? teamUsage : null);
  return { start: null, end: null, confirmed: false, tracks: snapshotCycleTracks(activeSnap, now) };
}

export function aggregateFamilyOverview(
  teamUsage: TeamUsagePayload | null,
  teamEnabled: boolean,
  data: TelemetryData | null,
  start: number,
  end: number,
  grain: OverviewGrain,
  now: number,
  win: TimeWindow,
  options?: {
    isAllGroups?: boolean;
    activeGroup?: string;
    teamSnapshots?: ReadonlyMap<string, TeamUsagePayload>;
    teamInFlight?: boolean;
  },
): { buckets: OverviewBucket[]; models: DistributionRow[]; groups: DistributionRow[]; status: string } {
  const emptyResult = {
    buckets: [] as OverviewBucket[],
    models: [] as DistributionRow[],
    groups: [] as DistributionRow[],
    status: teamEnabled ? '等待首次同步' : '家庭组用量需要通过本地后台启动看板。',
  };
  if (!teamUsage) return emptyResult;
  const teamGroups = teamUsage.groups ?? [];
  const isAllGroups = Boolean(options?.isAllGroups && teamGroups.length > 1);
  const activeGroup = options?.activeGroup ?? teamUsage.group ?? '';
  const snapshotsMap = options?.teamSnapshots;

  const pricing = data?.pricing_models || {};
  const modelInfoCache = new Map<string, { key: string; label: string; multiplier: number; trackId: string }>();
  const describeModel = (modelId: string) => {
    let info = modelInfoCache.get(modelId);
    if (!info) {
      const overview = overviewModelOf({ model_id: modelId }, pricing);
      const trackId =
        quotaTrackOf({ model_id: modelId }, data) ||
        (/claude|gpt|3p/i.test(modelId) ? 'claude_gpt' : 'gemini');
      info = {
        key: overview.key,
        label: overview.label,
        multiplier: quotaMultiplierOf(modelId, pricing),
        trackId,
      };
      modelInfoCache.set(modelId, info);
    }
    return info;
  };

  const emptyBucket: Omit<OverviewBucket, 'date'> = {
    total_tokens: 0,
    input_tokens: 0,
    cache_read_tokens: 0,
    output_tokens: 0,
    cost_usd: 0,
    actual_cost_usd: 0,
    has_breakdown: false,
    groups: new Map(),
    groupCosts: new Map(),
  };

  if (isAllGroups) {
    const entries: { group: { id: string; name: string }; snapshot: TeamUsagePayload }[] = [];
    for (const group of teamGroups) {
      const snap =
        snapshotsMap?.get(group.id) ||
        (teamUsage.group === group.id && (Array.isArray(teamUsage.rows) || Array.isArray(teamUsage.hourly))
          ? teamUsage
          : null);
      if (snap) entries.push({ group, snapshot: snap });
    }
    if (!entries.length) {
      return {
        ...emptyResult,
        status: options?.teamInFlight ? '正在读取全部家庭组数据…' : '暂未收到家庭组数据，等待下次同步。',
      };
    }
    const loadedNames = entries.map((e) => e.group.name).join(' + ');
    const latestSync = Math.max(0, ...entries.map((e) => Number(e.snapshot.lastSync) || 0));
    let status =
      entries.length < teamGroups.length
        ? options?.teamInFlight
          ? `正在读取全部家庭组，已载入 ${loadedNames}`
          : `部分家庭组数据暂不可用，已载入 ${loadedNames}`
        : `全部（${loadedNames}）`;
    if (latestSync > 0) {
      status += ` · 上次同步 ${formatShortStamp(latestSync * 1000)}`;
    }
    if (start > end) return { ...emptyResult, status };

    const currentHour = bucketStart(now, 'hour');
    const oldest = currentHour - (30 * 24 - 1) * OVERVIEW_HOUR_MS;
    const firstHour = Math.max(oldest, bucketStart(start, 'hour'));
    const byTime = new Map<number, Omit<OverviewBucket, 'date'>>();
    const models = new Map<string, InternalGroup>();
    const members = new Map<string, InternalGroup>();

    const allNames = new Map<string, string>();
    const explicitColors: Record<string, string> = {};
    const memberGroupNames = new Map<string, string>();
    for (const { group, snapshot: snap } of entries) {
      const snapColors = snap.member_colors;
      for (const [memberId, name] of snap.members ?? []) {
        if (!allNames.has(memberId)) {
          allNames.set(memberId, name);
          memberGroupNames.set(memberId, group.name);
        }
        if (!(memberId in explicitColors) && snapColors && snapColors[memberId]) {
          explicitColors[memberId] = snapColors[memberId];
        }
      }
    }
    const allColors = effectiveTeamMemberColors({
      members: [...allNames],
      member_colors: explicitColors,
      member: teamUsage.member,
      color: teamUsage.color,
    });
    const nicknames = new Map<string, number>();
    for (const name of allNames.values()) nicknames.set(name, (nicknames.get(name) ?? 0) + 1);

    const zeroTimes = new Set<number>();
    const seenMembers = new Set<string>();
    for (const { group, snapshot: snap } of entries) {
      const groupMemberIds = new Set<string>();
      for (const [memberId] of snap.members ?? []) {
        if (!seenMembers.has(memberId)) {
          seenMembers.add(memberId);
          groupMemberIds.add(memberId);
        }
      }
      const rows = snap.hourly ?? snap.rows ?? [];
      const groupTrackSource = win.groupTracks?.get(group.id) ?? win.tracks ?? null;
      const tracks = new Map<
        string,
        {
          firstHour: number;
          cycleStart: number;
          reports: Map<string, { distance: number; models: NonNullable<TeamUsagePayload['cycle_splits']>[number][3] }>;
        }
      >();
      if (groupTrackSource) {
        for (const [id, track] of Object.entries(groupTrackSource)) {
          if (track.confirmed) {
            tracks.set(id, {
              firstHour: bucketStart(track.start, 'hour'),
              cycleStart: Math.round(track.start / 1000),
              reports: new Map(),
            });
          }
        }
      }
      for (const [memberId, trackId, cycleStart, splitModels] of snap.cycle_splits ?? []) {
        const track = tracks.get(trackId);
        if (!track || track.firstHour < firstHour || track.firstHour > end || !groupMemberIds.has(memberId)) continue;
        const distance = Math.abs(cycleStart - track.cycleStart);
        if (distance <= 2 && distance < (track.reports.get(memberId)?.distance ?? Infinity)) {
          track.reports.set(memberId, { distance, models: splitModels });
        }
      }

      const emitRow = (row: NonNullable<TeamUsagePayload['rows']>[number]) => {
        const [memberId, seconds, modelId, tokens, calls, input, cached, output, microUsd] = row;
        const hour = seconds * 1000;
        const modelMeta = describeModel(modelId);
        const cost =
          microUsd == null
            ? rateCostOf(modelId, pricing, hour, input ?? null, cached ?? null, output ?? null)
            : microUsd / 1_000_000;
        const actualCost = cost == null ? null : cost * modelMeta.multiplier;
        let member = members.get(memberId);
        if (!member) {
          const name = allNames.get(memberId) || memberId;
          const label =
            (nicknames.get(name) ?? 0) > 1
              ? `${name} (${memberGroupNames.get(memberId) || memberId.slice(0, 8)})`
              : name;
          member = {
            key: memberId,
            label,
            color: allColors.get(memberId) ?? null,
            tokens: 0,
            calls: null,
            cost_usd: null,
            actual_cost_usd: null,
            pairs: new Map(),
          };
          members.set(memberId, member);
        }
        const { key: modelKey, label } = modelMeta;
        let model = models.get(modelKey);
        if (!model) {
          model = { key: modelKey, label, tokens: 0, calls: null, cost_usd: null, actual_cost_usd: null, pairs: new Map() };
          models.set(modelKey, model);
        }
        let pair = model.pairs.get(memberId);
        if (!pair) {
          pair = { tokens: 0, calls: null, cost_usd: null, actual_cost_usd: null };
          model.pairs.set(memberId, pair);
          member.pairs.set(modelKey, pair);
        }
        for (const target of [member, model, pair]) {
          target.tokens += tokens;
          if (calls != null) target.calls = (target.calls ?? 0) + calls;
          addCost(target, cost, 'cost_usd');
          addCost(target, actualCost, 'actual_cost_usd');
        }

        const time = bucketStart(hour, grain);
        let bucket = byTime.get(time);
        if (!bucket) {
          bucket = {
            ...emptyBucket,
            cost_usd: null,
            actual_cost_usd: null,
            groups: new Map(),
            groupCosts: new Map(),
          };
          byTime.set(time, bucket);
        }
        bucket.total_tokens = (bucket.total_tokens ?? 0) + tokens;
        bucket.groups.set(memberId, (bucket.groups.get(memberId) ?? 0) + tokens);
        addCost(bucket, cost, 'cost_usd');
        addCost(bucket, actualCost, 'actual_cost_usd');
        if (actualCost !== null) {
          bucket.groupCosts.set(memberId, (bucket.groupCosts.get(memberId) ?? 0) + actualCost);
        }
        if (input != null && cached != null && output != null) {
          bucket.has_breakdown = true;
          bucket.input_tokens += input;
          bucket.cache_read_tokens += cached;
          bucket.output_tokens += output;
        }
      };

      for (const row of rows) {
        const [memberId, seconds, modelId] = row;
        const hour = seconds * 1000;
        if (hour < firstHour || hour > end || !groupMemberIds.has(memberId)) continue;
        if (win.tracks) {
          const track = tracks.get(describeModel(modelId).trackId);
          if (!track || hour < track.firstHour || (hour === track.firstHour && track.reports.has(memberId))) continue;
        }
        emitRow(row);
      }
      for (const { firstHour: hour, reports } of tracks.values()) {
        for (const [memberId, { models: splitModels }] of reports) {
          const time = bucketStart(hour, grain);
          if (!splitModels.length) zeroTimes.add(time);
          for (const m of splitModels) {
            emitRow([memberId, hour / 1000, ...m]);
          }
        }
      }
    }
    for (const time of zeroTimes) {
      if (!byTime.has(time)) byTime.set(time, { ...emptyBucket, groups: new Map(), groupCosts: new Map() });
    }
    return {
      status,
      buckets: buildOverviewBuckets(byTime, grain, firstHour, end, emptyBucket),
      models: toDistributionRows(models, members),
      groups: toDistributionRows(members, models),
    };
  }

  const activeSnap =
    (activeGroup ? snapshotsMap?.get(activeGroup) : null) ||
    (teamUsage.group === activeGroup || !activeGroup ? teamUsage : null);
  if (activeGroup && (!activeSnap || activeSnap.group !== activeGroup)) {
    const targetName = teamGroups.find((item) => item.id === activeGroup)?.name || '';
    return {
      ...emptyResult,
      status: targetName ? `${targetName} · 正在读取…` : '正在读取家庭组数据…',
    };
  }
  const effectiveUsage = activeSnap || teamUsage;
  const groupName =
    effectiveUsage.group && Array.isArray(teamGroups)
      ? teamGroups.find((g) => g.id === effectiveUsage.group)?.name || ''
      : '';
  let status = groupName
    ? `${groupName} · ${effectiveUsage.status || '已连接'}`
    : effectiveUsage.status || '已连接';
  if (effectiveUsage.lastSync) {
    status += ` · 上次同步 ${formatShortStamp(effectiveUsage.lastSync * 1000)}`;
  }
  const rows = effectiveUsage.hourly ?? effectiveUsage.rows ?? [];
  if (start > end) return { ...emptyResult, status };

  const currentHour = bucketStart(now, 'hour');
  const oldest = currentHour - (30 * 24 - 1) * OVERVIEW_HOUR_MS;
  const firstHour = Math.max(oldest, bucketStart(start, 'hour'));
  const names = new Map(effectiveUsage.members || []);
  const colors = effectiveTeamMemberColors(effectiveUsage);
  const nicknames = new Map<string, number>();
  for (const name of names.values()) nicknames.set(name, (nicknames.get(name) ?? 0) + 1);

  const byTime = new Map<number, Omit<OverviewBucket, 'date'>>();
  const models = new Map<string, InternalGroup>();
  const members = new Map<string, InternalGroup>();

  const tracks = new Map<
    string,
    { firstHour: number; cycleStart: number; reports: Map<string, { distance: number; models: NonNullable<TeamUsagePayload['cycle_splits']>[number][3] }> }
  >();
  if (win.tracks) {
    for (const [id, track] of Object.entries(win.tracks)) {
      if (track.confirmed) {
        tracks.set(id, {
          firstHour: bucketStart(track.start, 'hour'),
          cycleStart: Math.round(track.start / 1000),
          reports: new Map(),
        });
      }
    }
  }

  for (const [memberId, trackId, cycleStart, splitModels] of effectiveUsage.cycle_splits ?? []) {
    const track = tracks.get(trackId);
    if (!track || track.firstHour < firstHour || track.firstHour > end || !names.has(memberId)) continue;
    const distance = Math.abs(cycleStart - track.cycleStart);
    if (distance <= 2 && distance < (track.reports.get(memberId)?.distance ?? Infinity)) {
      track.reports.set(memberId, { distance, models: splitModels });
    }
  }

  const zeroTimes = new Set<number>();
  const allRows: NonNullable<TeamUsagePayload['rows']> = [];
  for (const row of rows) {
    const [memberId, seconds, modelId] = row;
    const hour = seconds * 1000;
    if (hour < firstHour || hour > end || !names.has(memberId)) continue;
    if (win.tracks) {
      const track = tracks.get(describeModel(modelId).trackId);
      if (!track || hour < track.firstHour || (hour === track.firstHour && track.reports.has(memberId))) continue;
    }
    allRows.push(row);
  }
  for (const { firstHour: hour, reports } of tracks.values()) {
    for (const [memberId, { models: splitModels }] of reports) {
      const time = bucketStart(hour, grain);
      if (!splitModels.length) zeroTimes.add(time);
      for (const m of splitModels) {
        allRows.push([memberId, hour / 1000, ...m]);
      }
    }
  }

  for (const [memberId, seconds, modelId, tokens, calls, input, cached, output, microUsd] of allRows) {
    const hour = seconds * 1000;
    const modelMeta = describeModel(modelId);
    const cost =
      microUsd == null
        ? rateCostOf(modelId, pricing, hour, input ?? null, cached ?? null, output ?? null)
        : microUsd / 1_000_000;
    const actualCost = cost == null ? null : cost * modelMeta.multiplier;

    let member = members.get(memberId);
    if (!member) {
      const name = names.get(memberId) || memberId;
      const label = (nicknames.get(name) ?? 0) > 1 ? `${name} (${memberId.slice(0, 8)})` : name;
      member = {
        key: memberId,
        label,
        color: colors.get(memberId) ?? null,
        tokens: 0,
        calls: null,
        cost_usd: null,
        actual_cost_usd: null,
        pairs: new Map(),
      };
      members.set(memberId, member);
    }
    const { key: modelKey, label } = modelMeta;
    let model = models.get(modelKey);
    if (!model) {
      model = { key: modelKey, label, tokens: 0, calls: null, cost_usd: null, actual_cost_usd: null, pairs: new Map() };
      models.set(modelKey, model);
    }
    let pair = model.pairs.get(memberId);
    if (!pair) {
      pair = { tokens: 0, calls: null, cost_usd: null, actual_cost_usd: null };
      model.pairs.set(memberId, pair);
      member.pairs.set(modelKey, pair);
    }
    for (const target of [member, model, pair]) {
      target.tokens += tokens;
      if (calls != null) target.calls = (target.calls ?? 0) + calls;
      addCost(target, cost, 'cost_usd');
      addCost(target, actualCost, 'actual_cost_usd');
    }

    const time = bucketStart(hour, grain);
    let bucket = byTime.get(time);
    if (!bucket) {
      bucket = {
        total_tokens: 0,
        input_tokens: 0,
        cache_read_tokens: 0,
        output_tokens: 0,
        cost_usd: null,
        actual_cost_usd: null,
        has_breakdown: false,
        groups: new Map(),
        groupCosts: new Map(),
      };
      byTime.set(time, bucket);
    }
    bucket.total_tokens = (bucket.total_tokens ?? 0) + tokens;
    bucket.groups.set(memberId, (bucket.groups.get(memberId) ?? 0) + tokens);
    addCost(bucket, cost, 'cost_usd');
    addCost(bucket, actualCost, 'actual_cost_usd');
    if (actualCost !== null) {
      bucket.groupCosts.set(memberId, (bucket.groupCosts.get(memberId) ?? 0) + actualCost);
    }
    if (input != null && cached != null && output != null) {
      bucket.has_breakdown = true;
      bucket.input_tokens += input;
      bucket.cache_read_tokens += cached;
      bucket.output_tokens += output;
    }
  }

  for (const time of zeroTimes) {
    if (!byTime.has(time)) byTime.set(time, { ...emptyBucket, groups: new Map(), groupCosts: new Map() });
  }

  return {
    status,
    buckets: buildOverviewBuckets(byTime, grain, firstHour, end, emptyBucket),
    models: toDistributionRows(models, members),
    groups: toDistributionRows(members, models),
  };
}

function cleanNum(value: unknown): number | null {
  if (value === null || value === undefined || value === '') return null;
  const n = Number(value);
  return Number.isFinite(n) && n >= 0 ? n : null;
}

const EFFORT_PATTERN = /\s*\(([^()]+)\)\s*$/;

export function splitModelEffortLabel(label: string): { modelName: string; effort: string } {
  const match = EFFORT_PATTERN.exec(label);
  if (!match) return { modelName: label, effort: '' };
  return { modelName: label.slice(0, match.index).trim(), effort: match[1] };
}

export function collectAllCallRows(data: TelemetryData | null, turnsStore: TurnsStore | null): CallRow[] {
  if (!data?.conversations) return [];
  const pricing = data.pricing_models || {};
  const hasRev = Boolean(data.turns_revision);
  const resolvedWorkspaces = resolveConvoWorkspaces(data.conversations);
  const rows: CallRow[] = [];
  const modelCache = new Map<
    string,
    {
      model: string;
      modelName: string;
      effort: string;
      overviewModel: { key: string; label: string };
      multiplier: number;
    }
  >();
  let idx = 0;

  for (const convo of data.conversations) {
    const sub = isSubagent(convo);
    const workspace =
      resolvedWorkspaces.get(convo.convo_id) || convo.workspace_name || convo.workspace || '未知工作区';
    for (const turn of turnsOfConvo(convo, turnsStore, hasRev)) {
      const cached = cleanNum(turn.cached_tokens);
      const total = cleanNum(turn.total_input_tokens);
      const uncached =
        cleanNum(turn.prompt_tokens_uncached) ??
        (total !== null && cached !== null && total >= cached ? total - cached : null);
      const output = cleanNum(turn.output_tokens_total);
      const input =
        total ?? (uncached === null && cached === null ? null : (uncached ?? 0) + (cached ?? 0));
      const cost = rateCostOf(turn.model_id, pricing, turn.timestamp, uncached, cached, output);
      const cacheKey = `${turn.model_id ?? ''}\0${turn.model_name ?? ''}`;
      let modelMeta = modelCache.get(cacheKey);
      if (!modelMeta) {
        const model = modelNameOf(turn, pricing);
        const { modelName, effort } = splitModelEffortLabel(model);
        modelMeta = {
          model,
          modelName,
          effort,
          overviewModel: overviewModelOf(turn, pricing),
          multiplier: quotaMultiplierOf(turn.model_id, pricing),
        };
        modelCache.set(cacheKey, modelMeta);
      }
      const { model, modelName, effort, overviewModel, multiplier } = modelMeta;
      const thinking = cleanNum(turn.thinking_tokens) ?? 0;
      const answer = output != null ? Math.max(0, output - thinking) : null;
      rows.push({
        id: `${convo.convo_id}:${turn.step_idx ?? turn.timestamp ?? idx}:${idx}`,
        convo,
        turn,
        timestamp: turn.timestamp || '',
        ms: parseTs(turn.timestamp),
        workspace,
        sessionId: convo.convo_id || '',
        sessionTitle: convo.title || '未命名会话',
        isSubagent: sub,
        subagentRole: convo.subagent_role || convo.subagent_type || '',
        model,
        modelName,
        effort,
        overviewModel,
        input,
        uncached,
        cached,
        output,
        thinking,
        answer,
        cacheHitPct: cached != null && input != null && input > 0 ? (100 * cached) / input : null,
        cost,
        actualCost: cost == null ? null : cost * multiplier,
        multiplier,
        ttft: cleanNum(turn.ttft_ms),
        latency: cleanNum(turn.latency_ms),
      });
      idx++;
    }
  }
  return rows.sort((a, b) => (b.ms ?? -Infinity) - (a.ms ?? -Infinity));
}

export interface UsageFilterValues {
  range: UsageRangePreset;
  startDate: string;
  endDate: string;
  workspace: string;
  model: string;
  hierarchy: HierarchyFilter;
  search: string;
}

export function filterCallRows(
  rows: CallRow[],
  filters: UsageFilterValues,
  win: TimeWindow,
  data: TelemetryData | null,
): CallRow[] {
  const q = filters.search.trim().toLowerCase();
  return rows.filter((row) => {
    if (!turnInWindow(row.turn, win, data)) return false;
    if (filters.workspace !== 'all' && row.workspace !== filters.workspace) return false;
    if (filters.model !== 'all' && row.model !== filters.model) return false;
    if (filters.hierarchy === 'main_only' && row.isSubagent) return false;
    if (filters.hierarchy === 'subagents_only' && !row.isSubagent) return false;
    if (
      q &&
      ![row.sessionTitle, row.sessionId, row.workspace, row.model].some((v) =>
        v.toLowerCase().includes(q),
      )
    ) {
      return false;
    }
    return true;
  });
}

export interface UsageSummaryResult {
  totals: {
    main: number;
    child: number;
    uncached: number;
    cached: number;
    output: number;
    thinking: number;
    latency: number;
    timed: number;
    cost_usd: number | null;
    actual_cost_usd: number | null;
    tokens: number;
    cacheInput: number;
    cacheMatched: number;
  };
  scopedConversations: TelemetryConversation[];
  incidents: CacheFlipIncident[];
  waste: number;
  wasteCost: number | null;
  actualWasteCost: number | null;
  models: DistributionRow[];
  workspaces: DistributionRow[];
  kinds: DistributionRow[];
  sessions: DistributionRow[];
  paths: DistributionRow[];
}

export function summarizeUsage(
  rows: CallRow[],
  pricing: Record<string, PricingModel>,
  coaching: CacheCoachingData | undefined,
): UsageSummaryResult {
  const models = new Map<string, DistributionRow>();
  const workspaces = new Map<string, DistributionRow>();
  const sessions = new Map<string, DistributionRow>();
  const kinds = new Map<string, DistributionRow>();
  const turnsBySession = new Map<string, CallRow[]>();

  const ensureGroup = (map: Map<string, DistributionRow>, key: string, label: string) => {
    let g = map.get(key);
    if (!g) {
      g = { key, label, tokens: 0, calls: 0, cost_usd: null, actual_cost_usd: null, breakdown: [] };
      map.set(key, g);
    }
    return g;
  };
  const addToGroup = (g: DistributionRow, tokens: number, cost: number | null, actualCost: number | null) => {
    g.tokens += tokens;
    g.calls = (g.calls ?? 0) + 1;
    addCost(g, cost, 'cost_usd');
    addCost(g, actualCost, 'actual_cost_usd');
  };

  const totals = {
    main: 0,
    child: 0,
    uncached: 0,
    cached: 0,
    output: 0,
    thinking: 0,
    latency: 0,
    timed: 0,
    cost_usd: null as number | null,
    actual_cost_usd: null as number | null,
    tokens: 0,
    cacheInput: 0,
    cacheMatched: 0,
  };

  for (const row of rows) {
    const tokens = (row.input ?? 0) + (row.output ?? 0);
    const m = row.overviewModel ?? overviewModelOf(row.turn, pricing);
    const actualCost = row.actualCost !== undefined ? row.actualCost : row.cost;
    addToGroup(ensureGroup(models, m.key, m.label), tokens, row.cost, actualCost);
    addToGroup(ensureGroup(workspaces, row.workspace, row.workspace), tokens, row.cost, actualCost);
    addToGroup(ensureGroup(sessions, row.sessionId, row.sessionTitle), tokens, row.cost, actualCost);
    addToGroup(
      ensureGroup(kinds, row.isSubagent ? 'child' : 'main', row.isSubagent ? '子代理' : '主会话'),
      tokens,
      row.cost,
      actualCost,
    );

    if (row.isSubagent) totals.child++;
    else totals.main++;
    totals.tokens += tokens;
    addCost(totals, row.cost, 'cost_usd');
    addCost(totals, actualCost, 'actual_cost_usd');
    totals.uncached += row.uncached ?? 0;
    totals.cached += row.cached ?? 0;
    totals.output += row.output ?? 0;
    totals.thinking += row.thinking;
    if (row.cached !== null && row.input !== null) {
      totals.cacheInput += row.input;
      totals.cacheMatched += row.cached;
    }
    if (row.latency && row.latency > 0) {
      totals.latency += row.latency;
      totals.timed++;
    }
    const list = turnsBySession.get(row.sessionId);
    if (list) list.push(row);
    else turnsBySession.set(row.sessionId, [row]);
  }

  const incidents: CacheFlipIncident[] = [];
  const paths = new Map<string, DistributionRow>();
  let waste = 0;
  const wasteCostHolder = { cost_usd: null as number | null, actual_cost_usd: null as number | null };
  const seen = new Set<CallRow>();

  for (const incident of coaching?.flip_incidents ?? coaching?.top_incidents ?? []) {
    const selected = turnsBySession.get(incident.convo_id);
    if (!selected) continue;
    const stamp = parseTs(incident.timestamp);
    const row =
      selected.find(
        (r) =>
          stamp !== null &&
          r.ms === stamp &&
          (incident.step_idx == null ||
            r.turn.step_idx == null ||
            Number(r.turn.step_idx) === Number(incident.step_idx)),
      ) ??
      (stamp === null && incident.step_idx != null
        ? selected.find((r) => Number(r.turn.step_idx) === Number(incident.step_idx))
        : undefined);
    if (!row || row.uncached == null || seen.has(row)) continue;
    seen.add(row);
    const tokens = Math.min(cleanNum(incident.wasted_tokens) ?? 0, row.uncached);
    if (!tokens) continue;
    const entry = pricingEntry(row.turn.model_id, pricing);
    const r = entry && ratesOn(entry, row.timestamp);
    const cost =
      r?.prompt_uncached != null && r?.prompt_cached != null
        ? (tokens * Math.max(0, r.prompt_uncached - r.prompt_cached)) / 1_000_000
        : null;
    incidents.push({
      ...incident,
      title: row.sessionTitle,
      workspace_name: row.workspace,
      wasted_tokens: tokens,
      wasted_cost_usd: cost,
    });
    const path = `${incident.from_model || '未知模型'} ➔ ${incident.to_model || row.model}`;
    const actualWaste = cost == null ? null : cost * quotaMultiplierOf(row.turn.model_id, pricing);
    addToGroup(ensureGroup(paths, path, path), tokens, cost, actualWaste);
    waste += tokens;
    addCost(wasteCostHolder, cost, 'cost_usd');
    addCost(wasteCostHolder, actualWaste, 'actual_cost_usd');
  }

  ensureGroup(kinds, 'main', '主会话');
  ensureGroup(kinds, 'child', '子代理');

  const sortGroups = (map: Map<string, DistributionRow>) =>
    [...map.values()].sort((a, b) => b.tokens - a.tokens || (b.calls ?? 0) - (a.calls ?? 0));

  const topSessions = sortGroups(sessions);
  if (topSessions.length > 8) {
    const other: DistributionRow = {
      key: 'other',
      label: '其他',
      tokens: 0,
      calls: 0,
      cost_usd: null,
      actual_cost_usd: null,
      breakdown: [],
    };
    for (const s of topSessions.splice(8)) {
      other.tokens += s.tokens;
      other.calls = (other.calls ?? 0) + (s.calls ?? 0);
      addCost(other, s.cost_usd, 'cost_usd');
      addCost(other, s.actual_cost_usd, 'actual_cost_usd');
    }
    topSessions.push(other);
  }

  const scopedConversations: TelemetryConversation[] = [...turnsBySession.values()].map((selected) => {
    const { convo, workspace } = selected[0];
    const input = selected.reduce((sum, r) => sum + (r.input ?? 0), 0);
    const cached = selected.reduce((sum, r) => sum + (r.cached ?? 0), 0);
    return {
      ...convo,
      workspace,
      usage_scoped: true,
      is_subagent: isSubagent(convo),
      turn_count: selected.length,
      total_input_tokens: input,
      cached_tokens: cached,
      total_output_tokens: selected.reduce((sum, r) => sum + (r.output ?? 0), 0),
      cache_hit_ratio_pct: input ? (cached * 100) / input : 0,
      estimated_cost_usd: sessions.get(selected[0].sessionId)?.cost_usd ?? null,
      peak_prompt_depth: selected.reduce((peak, r) => Math.max(peak, r.input ?? 0), 0),
      last_turn_ts: selected[0].timestamp,
      turns: selected.map((r) => ({
        ...r.turn,
        estimated_cost_usd: r.cost,
        total_input_tokens: r.input,
        cache_hit_ratio_pct: r.input && r.input > 0 && r.cached !== null ? (100 * r.cached) / r.input : null,
      })),
    };
  });

  const byId = new Map(scopedConversations.map((c) => [String(c.convo_id), c]));
  const childIdsMap = new Map(
    scopedConversations.map((c) => [String(c.convo_id), new Set((c.child_ids || []).map(String))]),
  );
  for (const c of scopedConversations) {
    const pid = String(c.parent_convo_id || c.parent_id || '');
    if (pid) childIdsMap.get(pid)?.add(String(c.convo_id));
  }
  for (const [id, c] of byId) {
    let totalIn = c.total_input_tokens ?? 0;
    let totalOut = c.total_output_tokens ?? 0;
    const costAcc = { cost_usd: c.estimated_cost_usd ?? null };
    let childCount = 0;
    for (const cid of childIdsMap.get(id) ?? []) {
      const child = cid === id ? undefined : byId.get(cid);
      if (!child) continue;
      childCount++;
      totalIn += child.total_input_tokens ?? 0;
      totalOut += child.total_output_tokens ?? 0;
      addCost(costAcc, child.estimated_cost_usd ?? null, 'cost_usd');
    }
    c.tree_children_count = childCount;
    c.tree_total_input_tokens = totalIn;
    c.tree_total_output_tokens = totalOut;
    c.tree_total_cost_usd = costAcc.cost_usd;
  }

  return {
    totals,
    scopedConversations,
    incidents,
    waste,
    wasteCost: wasteCostHolder.cost_usd,
    actualWasteCost: wasteCostHolder.actual_cost_usd,
    models: sortGroups(models),
    workspaces: sortGroups(workspaces),
    kinds: sortGroups(kinds),
    sessions: topSessions,
    paths: sortGroups(paths),
  };
}

export type CallSortField = 'time' | 'model';
export type SortOrder = 'asc' | 'desc';
export interface CallSortState {
  field: CallSortField;
  order: SortOrder;
}

let lastSortedCalls: {
  rows: readonly CallRow[];
  field: CallSortField;
  order: SortOrder;
  result: CallRow[];
} | null = null;

export function sortCallRows(rows: readonly CallRow[], sort: CallSortState): CallRow[] {
  if (
    lastSortedCalls &&
    lastSortedCalls.rows === rows &&
    lastSortedCalls.field === sort.field &&
    lastSortedCalls.order === sort.order
  ) {
    return lastSortedCalls.result;
  }
  const dir = sort.order === 'asc' ? 1 : -1;
  const result = [...rows].sort((a, b) => {
    if (sort.field === 'model') {
      return dir * a.modelName.localeCompare(b.modelName, 'zh-CN') || (b.ms ?? -Infinity) - (a.ms ?? -Infinity);
    }
    return dir * ((a.ms ?? -Infinity) - (b.ms ?? -Infinity));
  });
  lastSortedCalls = { rows, field: sort.field, order: sort.order, result };
  return result;
}

export function exportCallsToCsv(rows: CallRow[]): void {
  if (!rows.length) return;
  const quote = (value: unknown) => {
    let text = String(value ?? '');
    if (/^[\s\uFEFF]*[=+@-]|^[\t\r\n]/.test(text)) text = `'${text}`;
    return `"${text.replaceAll('"', '""')}"`;
  };
  const header = [
    '时间',
    '工作区',
    '会话标题',
    '会话 ID',
    '会话层级',
    '子代理角色',
    '模型',
    '未缓存 Token',
    '缓存 Token',
    '输出 Token',
    '思考 Token',
    '缓存命中率',
    '订阅实际费用（USD）',
    '标准 API 费用（USD）',
    '首字耗时（ms）',
    '总耗时（ms）',
  ];
  const csv =
    '\uFEFF' +
    [
      header,
      ...rows.map((r) => [
        r.timestamp,
        r.workspace,
        r.sessionTitle,
        r.sessionId,
        r.isSubagent ? '子代理' : '主会话',
        r.subagentRole,
        r.model,
        r.uncached,
        r.cached,
        r.output,
        r.thinking || '',
        r.cacheHitPct != null ? `${r.cacheHitPct.toFixed(1)}%` : '—',
        r.actualCost ?? r.cost,
        r.cost,
        r.ttft,
        r.latency,
      ]),
    ]
      .map((line) => line.map(quote).join(','))
      .join('\r\n');
  const blob = new Blob([csv], { type: 'text/csv;charset=utf-8' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = 'antigravity-使用记录.csv';
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

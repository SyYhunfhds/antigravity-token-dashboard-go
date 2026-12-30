import { useEffect, useState } from 'react';
import { Clock, RotateCcw } from 'lucide-react';
import type { CurrencyMode, OverviewScope, QuotaTrack, QuotasData, TeamUsagePayload } from '../types/telemetry';
import { formatCompactNumber, formatMoneyFixed, formatShortStamp } from '../lib/format';
import { USAGE_WEEK_MS } from '../lib/usage';
import { isAndroidApp } from '../lib/androidBridge';

interface QuotaCardsProps {
  quotas?: QuotasData;
  currency: CurrencyMode;
  gbpRate: number;
  now?: number;
  scope?: OverviewScope;
  teamUsage?: TeamUsagePayload | null;
  activeGroup?: string;
  isPeeking?: boolean;
  isAllGroups?: boolean;
}

interface PaceInfo {
  idle?: boolean;
  start: number;
  end: number;
  remaining: number;
  elapsed: number;
  allowance: number;
  lastDay: boolean;
}

const MINUTES_PER_HOUR = 60;
const MINUTES_PER_DAY = 1440;
const PACE_EVEN_THRESHOLD_MIN = 4 * MINUTES_PER_HOUR;
const PACE_STRONG_THRESHOLD_MIN = 12 * MINUTES_PER_HOUR;
const DAY_MS = 24 * 60 * 60 * 1000;
const QUOTA_CLOCK_INTERVAL_MS = 60_000;

function useVisibleClock(enabled: boolean, intervalMs: number): number {
  const [clockNow, setClockNow] = useState<number>(() => Date.now());

  useEffect(() => {
    if (!enabled) return;
    const syncClock = () => {
      if (!document.hidden) setClockNow(Date.now());
    };
    const timer = setInterval(syncClock, intervalMs);
    document.addEventListener('visibilitychange', syncClock);
    return () => {
      clearInterval(timer);
      document.removeEventListener('visibilitychange', syncClock);
    };
  }, [enabled, intervalMs]);

  return clockNow;
}

function quotaRemainingText(ms: number): string {
  const minutes = Math.max(0, Math.ceil(ms / 60_000));
  const days = Math.floor(minutes / MINUTES_PER_DAY);
  const hours = Math.floor((minutes % MINUTES_PER_DAY) / MINUTES_PER_HOUR);
  if (days) return `剩余 ${days} 天 ${hours} 小时`;
  return hours ? `剩余 ${hours} 小时 ${minutes % MINUTES_PER_HOUR} 分钟` : `剩余 ${minutes} 分钟`;
}

function computeQuotaPace(quota: QuotaTrack, now: number): PaceInfo | null {
  const cycle = quota.account_cycle;
  if (cycle?.idle) {
    return { idle: true, start: 0, end: 0, remaining: 100, elapsed: 0, allowance: 100, lastDay: false };
  }
  const start = Date.parse(cycle?.start || quota.cycle_start_utc || quota.window_start || '');
  const end = Date.parse(
    cycle?.reset || quota.reset_time || quota.weekly_reset_utc || quota.cycle_end_utc || '',
  );
  const remaining =
    quota.remaining_pct ??
    (quota.used_pct != null && Number.isFinite(quota.used_pct) ? 100 - quota.used_pct : null);
  if (
    cycle?.known === false ||
    !(start <= now && now < end) ||
    remaining == null ||
    !Number.isFinite(remaining) ||
    remaining < 0 ||
    remaining > 100
  ) {
    return null;
  }
  const elapsed = (100 * (now - start)) / (end - start);
  const allowance = remaining * Math.min(1, DAY_MS / (end - now));
  return { start, end, remaining, elapsed, allowance, lastDay: end - now <= DAY_MS };
}

function computeStatusBadge(
  pace: PaceInfo | null,
  used: number | null,
  cap: number | null,
  currency: CurrencyMode,
  gbpRate: number,
): { text: string; title: string; toneClass: string } | null {
  if (!pace || pace.idle || used == null) return null;
  const delta = pace.elapsed - used;
  const points = Math.abs(delta);
  const ms = Math.round((points / 100) * (pace.end - pace.start));
  const minutes = Math.floor(ms / 60_000);
  const over = delta < 0;
  const label = over ? '超用' : '节余';
  const amount = cap ? ` · 约 ${formatMoneyFixed((cap * points) / 100, currency, gbpRate, 2)}` : '';
  const title = points < 0.005 ? '与均摊进度持平' : `${label} ${points.toFixed(2)} 个百分点${amount}`;

  if (minutes < PACE_EVEN_THRESHOLD_MIN) {
    return {
      text: '消耗正常',
      title,
      toneClass: 'bg-emerald-500/12 text-emerald-700 border-emerald-500/30 dark:text-emerald-300',
    };
  }
  const days = Math.floor(minutes / MINUTES_PER_DAY);
  const hours = Math.floor(minutes / MINUTES_PER_HOUR) % 24;
  const rest = minutes % MINUTES_PER_HOUR;
  const duration = `${days ? `${days}天` : ''}${hours ? `${hours}小时` : ''}${rest ? `${rest}分` : ''}`;
  const strong = minutes >= PACE_STRONG_THRESHOLD_MIN;
  const toneClass = over
    ? strong
      ? 'bg-rose-500/15 text-rose-700 border-rose-500/35 dark:text-rose-300'
      : 'bg-amber-500/15 text-amber-700 border-amber-500/35 dark:text-amber-300'
    : strong
      ? 'bg-emerald-500/15 text-emerald-700 border-emerald-500/35 dark:text-emerald-300'
      : 'bg-sky-500/15 text-sky-700 border-sky-500/35 dark:text-sky-300';

  return { text: `${label} ${duration}`, title, toneClass };
}

function clampPct(value: number | null | undefined): number {
  if (value == null || !Number.isFinite(value)) return 0;
  return Math.min(100, Math.max(0, value));
}

function formatCompactUpper(value: number): string {
  return formatCompactNumber(value).replace(/k$/, 'K');
}

function SingleQuotaCard({
  heading,
  headingMeta,
  logo,
  quota,
  currency,
  gbpRate,
  now,
}: {
  heading: string;
  headingMeta: string;
  logo: string;
  quota: QuotaTrack;
  currency: CurrencyMode;
  gbpRate: number;
  now: number;
}) {
  const pace = computeQuotaPace(quota, now);
  const active = Boolean(pace && !pace.idle);
  const cap = quota.capacity_usd && quota.capacity_usd > 0 ? quota.capacity_usd : null;
  const pctStr = (v: number | null | undefined) => (v != null && Number.isFinite(v) ? `${v.toFixed(1)}%` : '—');
  const pctHero = (v: number | null | undefined) => (v != null && Number.isFinite(v) ? `${v.toFixed(1)}%` : '—');
  const moneyForPct = (v: number | null | undefined) =>
    cap && v != null && Number.isFinite(v) ? formatMoneyFixed((cap * v) / 100, currency, gbpRate, 2) : '—';

  const burn = pace?.idle ? 0 : quota.quota_burn_usd;
  const mine =
    pace && cap && burn != null && Number.isFinite(burn)
      ? Math.min(100, Math.max(0, (100 * burn) / cap))
      : null;
  const used = pace ? 100 - pace.remaining : null;
  const statusBadge = computeStatusBadge(pace, used, cap, currency, gbpRate);

  const mineClamped = clampPct(mine);
  const usedClamped = clampPct(used);
  const sharedExtraPct = Math.max(0, usedClamped - mineClamped);

  const localTokens =
    quota.total_processed_tokens ??
    ((quota.total_input_tokens ?? 0) + (quota.total_output_tokens ?? 0));
  const localTokensText = localTokens > 0 ? `${formatCompactUpper(localTokens)} Token` : '';

  const hint = pace?.lastDay ? '重置前可用' : '未来 24 小时建议用量';
  const remainingTooltip =
    active && pace
      ? `${hint} ${pctStr(pace.allowance)}${cap ? ` · 约 ${moneyForPct(pace.allowance)}` : ''}`
      : '';

  const mineMoney = pace ? formatMoneyFixed(burn ?? null, currency, gbpRate, 2) : '—';
  const totalMoney = moneyForPct(used);

  return (
    <div className="dash-card flex flex-col gap-3 p-5 shadow-xs">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-x-2 gap-y-1.5">
        <div className="flex min-w-0 items-center gap-2 text-xs font-bold tracking-wider uppercase text-slate-700 dark:text-slate-200">
          <img src={`./assets/logos/${logo}.svg`} width={18} height={18} alt="" className="shrink-0" />
          <span className="whitespace-nowrap">{heading}</span>
          <span className="truncate font-normal normal-case tracking-normal text-slate-400 dark:text-slate-500">
            · {headingMeta}
          </span>
        </div>
        {statusBadge && (
          <span
            title={statusBadge.title}
            className={`inline-flex shrink-0 items-center whitespace-nowrap rounded-full border px-2.5 py-0.5 text-xs font-semibold ${statusBadge.toneClass}`}
          >
            {statusBadge.text}
          </span>
        )}
      </div>

      {/* Hero Dual-Percentage Row */}
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <div className="font-mono-num flex items-baseline gap-1.5">
          <span
            title="本机已用占比"
            className="text-3xl font-bold tracking-tight text-emerald-600 dark:text-emerald-400"
          >
            {pctHero(mine)}
          </span>
          <span className="text-xl font-medium text-slate-400 dark:text-slate-500">/</span>
          <span
            title="账号 / 全组共计已用占比"
            className="text-3xl font-bold tracking-tight text-violet-600 dark:text-violet-400"
          >
            {pctHero(used)}
          </span>
        </div>
        <div
          title={remainingTooltip}
          className="font-mono-num text-xs font-medium text-slate-500 dark:text-slate-400"
        >
          剩余 <span className="font-semibold text-slate-700 dark:text-slate-200">{pctStr(pace?.remaining)}</span>
        </div>
      </div>

      {/* Single Dual-Color Segmented Progress Bar */}
      <div
        className="relative h-2.5 w-full overflow-visible rounded-full bg-slate-200 dark:bg-slate-800"
        role="progressbar"
        aria-label={`${heading} 本机与共计已用比例`}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={used != null ? Number(used.toFixed(2)) : undefined}
      >
        <div className="flex h-full w-full overflow-hidden rounded-full">
          <div
            className="h-full bg-emerald-500 transition-all duration-300"
            style={{ width: `${mineClamped}%` }}
            title={`本机 ${pctStr(mine)}`}
          />
          <div
            className="h-full bg-violet-500 transition-all duration-300"
            style={{ width: `${sharedExtraPct}%` }}
            title={`其余共享用量 ${pctStr(sharedExtraPct)}`}
          />
        </div>
        {active && pace && (
          <span
            aria-hidden="true"
            title={`预估时间进度 ${pace.elapsed.toFixed(1)}%`}
            className="absolute -top-0.5 h-3.5 w-0.5 rounded-full bg-amber-500 shadow-xs dark:bg-amber-400"
            style={{ left: `${clampPct(pace.elapsed)}%` }}
          />
        )}
      </div>

      {/* Clean 4-Row Breakdown Below Bar */}
      <div className="mt-0.5 flex flex-col gap-1.5 text-xs text-slate-600 dark:text-slate-400">
        <div className="flex items-center gap-2">
          <Clock className="h-3.5 w-3.5 shrink-0 text-slate-400" />
          <span className="font-mono-num">
            {active && pace
              ? `起始 ${formatShortStamp(pace.start)}`
              : quota.all_groups_placeholder
                ? '—'
                : pace?.idle
                  ? '本周期尚未开始'
                  : '等待账号额度同步'}
          </span>
        </div>

        <div className="flex items-center gap-2">
          <RotateCcw className="h-3.5 w-3.5 shrink-0 text-slate-400" />
          <span className="font-mono-num">
            {active && pace
              ? `重置 ${formatShortStamp(pace.end)} • ${quotaRemainingText(pace.end - now)}`
              : '重置 —'}
          </span>
        </div>

        <div className="flex items-center gap-2">
          <span className="inline-block h-2 w-2 shrink-0 rounded-full bg-emerald-500" aria-hidden="true" />
          <span className="font-mono-num truncate">
            本机 <strong className="font-semibold text-slate-800 dark:text-slate-200">{pctStr(mine)}</strong> ·{' '}
            {mineMoney}
            {localTokensText ? ` · ${localTokensText}` : ''}
          </span>
        </div>

        <div className="flex items-center gap-2">
          <span className="inline-block h-2 w-2 shrink-0 rounded-full bg-violet-500" aria-hidden="true" />
          <span className="font-mono-num truncate">
            共计 <strong className="font-semibold text-slate-800 dark:text-slate-200">{pctStr(used)}</strong> ·{' '}
            {totalMoney}
          </span>
        </div>
      </div>
    </div>
  );
}

function buildPeekQuota(
  baseQuota: QuotaTrack | undefined,
  bucketKey: string,
  teamSnapshot: TeamUsagePayload | null | undefined,
  activeGroup: string,
  now: number,
): QuotaTrack {
  const capacity = baseQuota?.capacity_usd && baseQuota.capacity_usd > 0 ? baseQuota.capacity_usd : null;
  if (!teamSnapshot || (activeGroup && teamSnapshot.group !== activeGroup)) {
    return { capacity_usd: capacity, account_cycle: { known: false } };
  }
  const reading = teamSnapshot.account_quota?.buckets?.[bucketKey];
  if (!reading || typeof reading.remaining_fraction !== 'number') {
    return { capacity_usd: capacity, account_cycle: { known: false } };
  }
  const fraction = Math.max(0, Math.min(1, reading.remaining_fraction));
  if (fraction >= 1 && !reading.reset_time) {
    return {
      capacity_usd: capacity,
      remaining_pct: 100,
      used_pct: 0,
      quota_burn_usd: null,
      total_processed_tokens: null,
      account_cycle: { known: true, idle: true, source: 'team_shared' },
    };
  }
  const end = reading.reset_time ? Date.parse(reading.reset_time) : NaN;
  if (!Number.isFinite(end) || end <= now) {
    return { capacity_usd: capacity, account_cycle: { known: false } };
  }
  const start = end - USAGE_WEEK_MS;
  const remainingPct = fraction * 100;
  return {
    capacity_usd: capacity,
    remaining_pct: remainingPct,
    used_pct: 100 - remainingPct,
    quota_burn_usd: null,
    total_processed_tokens: null,
    account_cycle: {
      known: true,
      idle: false,
      start: new Date(start).toISOString(),
      reset: new Date(end).toISOString(),
      source: 'team_shared',
    },
  };
}

export function QuotaCards({
  quotas,
  currency,
  gbpRate,
  now,
  scope = 'personal',
  teamUsage,
  activeGroup = '',
  isPeeking = false,
  isAllGroups = false,
}: QuotaCardsProps) {
  const localNow = useVisibleClock(now === undefined, QUOTA_CLOCK_INTERVAL_MS);
  const effectiveNow = now ?? localNow;
  const baseGemini = quotas?.providers?.gemini?.weekly || quotas?.weekly_cycle || quotas?.rolling_1w || {};
  const baseClaude = quotas?.providers?.claude_gpt?.weekly || {};

  let geminiQuota: QuotaTrack = baseGemini;
  let claudeQuota: QuotaTrack = baseClaude;
  let headingMeta = '本周期';

  if (scope === 'family' && isAllGroups) {
    const empty: QuotaTrack = {
      capacity_usd: null,
      account_cycle: { known: false },
      all_groups_placeholder: true,
    };
    geminiQuota = empty;
    claudeQuota = empty;
    headingMeta = '全部';
  } else if (scope === 'family' && (isPeeking || isAndroidApp())) {
    const targetGroup = activeGroup || teamUsage?.group || '';
    const groupName = teamUsage?.groups?.find((g) => g.id === targetGroup)?.name || targetGroup;
    headingMeta = groupName ? `${groupName} · 本周期` : '本周期';
    geminiQuota = buildPeekQuota(baseGemini, 'gemini_weekly', teamUsage, targetGroup, effectiveNow);
    claudeQuota = buildPeekQuota(baseClaude, 'claude_weekly', teamUsage, targetGroup, effectiveNow);
  }

  return (
    <section aria-label="账号整体配额状态" className="grid grid-cols-1 gap-4 lg:grid-cols-2">
      <SingleQuotaCard
        heading="GEMINI"
        headingMeta={headingMeta}
        logo="gemini"
        quota={geminiQuota}
        currency={currency}
        gbpRate={gbpRate}
        now={effectiveNow}
      />
      <SingleQuotaCard
        heading="CLAUDE & GPT"
        headingMeta={headingMeta}
        logo="claude"
        quota={claudeQuota}
        currency={currency}
        gbpRate={gbpRate}
        now={effectiveNow}
      />
    </section>
  );
}

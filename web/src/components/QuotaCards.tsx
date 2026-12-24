import type { CurrencyMode, QuotaTrack, QuotasData } from '../types/telemetry';
import { formatMoneyFixed, formatShortStamp } from '../lib/format';

interface QuotaCardsProps {
  quotas?: QuotasData;
  currency: CurrencyMode;
  gbpRate: number;
  now: number;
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

function quotaRemainingText(ms: number): string {
  const minutes = Math.max(0, Math.ceil(ms / 60000));
  const days = Math.floor(minutes / 1440);
  const hours = Math.floor((minutes % 1440) / 60);
  if (days) return `剩余 ${days} 天 ${hours} 小时`;
  return hours ? `剩余 ${hours} 小时 ${minutes % 60} 分钟` : `剩余 ${minutes} 分钟`;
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
    quota.remaining_pct ?? (quota.used_pct != null && Number.isFinite(quota.used_pct) ? 100 - quota.used_pct : null);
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
  const day = 24 * 60 * 60 * 1000;
  const allowance = remaining * Math.min(1, day / (end - now));
  return { start, end, remaining, elapsed, allowance, lastDay: end - now <= day };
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
  const minutes = Math.floor(ms / 60000);
  const over = delta < 0;
  const label = over ? '超用' : '节余';
  const amount = cap ? ` · 约 ${formatMoneyFixed((cap * points) / 100, currency, gbpRate, 2)}` : '';
  const title = points < 0.005 ? '与均摊进度持平' : `${label} ${points.toFixed(2)} 个百分点${amount}`;

  if (minutes < 4 * 60) {
    return {
      text: '消耗正常',
      title,
      toneClass: 'bg-emerald-500/12 text-emerald-700 border-emerald-500/30 dark:text-emerald-300',
    };
  }
  const days = Math.floor(minutes / 1440);
  const hours = Math.floor(minutes / 60) % 24;
  const rest = minutes % 60;
  const duration = `${days ? `${days}天` : ''}${hours ? `${hours}小时` : ''}${rest ? `${rest}分` : ''}`;
  const strong = minutes >= 12 * 60;
  const toneClass = over
    ? strong
      ? 'bg-rose-500/15 text-rose-700 border-rose-500/35 dark:text-rose-300'
      : 'bg-amber-500/15 text-amber-700 border-amber-500/35 dark:text-amber-300'
    : strong
      ? 'bg-emerald-500/15 text-emerald-700 border-emerald-500/35 dark:text-emerald-300'
      : 'bg-sky-500/15 text-sky-700 border-sky-500/35 dark:text-sky-300';

  return { text: `${label} ${duration}`, title, toneClass };
}

function SingleQuotaCard({
  provider,
  logo,
  quota,
  currency,
  gbpRate,
  now,
}: {
  provider: string;
  logo: string;
  quota: QuotaTrack;
  currency: CurrencyMode;
  gbpRate: number;
  now: number;
}) {
  const pace = computeQuotaPace(quota, now);
  const active = Boolean(pace && !pace.idle);
  const cap = quota.capacity_usd && quota.capacity_usd > 0 ? quota.capacity_usd : null;
  const pctStr = (v: number | null | undefined) => (v != null && Number.isFinite(v) ? `${v.toFixed(2)}%` : '—');
  const moneyForPct = (v: number | null | undefined) =>
    cap && v != null && Number.isFinite(v) ? formatMoneyFixed((cap * v) / 100, currency, gbpRate, 2) : '—';

  const burn = pace?.idle ? 0 : quota.quota_burn_usd;
  const mine =
    pace && cap && burn != null && Number.isFinite(burn)
      ? Math.min(100, Math.max(0, (100 * burn) / cap))
      : null;
  const used = pace ? 100 - pace.remaining : null;
  const statusBadge = computeStatusBadge(pace, used, cap, currency, gbpRate);

  const hint = pace?.lastDay ? '重置前可用' : '未来 24 小时建议用量';
  const balanceTitle = active && pace
    ? `${hint} ${pctStr(pace.allowance)}${cap ? ` · 约 ${moneyForPct(pace.allowance)}` : ''}`
    : '';

  const rows = [
    {
      label: '本机',
      value: mine,
      amount: pace ? formatMoneyFixed(burn ?? null, currency, gbpRate, 2) : '—',
      fillClass: 'bg-emerald-500',
      showMarker: false,
    },
    {
      label: '共计',
      value: used,
      amount: moneyForPct(used),
      fillClass: 'bg-blue-600 dark:bg-sky-400',
      showMarker: true,
    },
    {
      label: '预估',
      value: pace?.elapsed ?? null,
      amount: moneyForPct(pace?.elapsed),
      fillClass: 'bg-slate-400 dark:bg-slate-500',
      showMarker: false,
    },
  ];

  return (
    <div className="dash-card flex flex-col gap-3.5 p-5 shadow-xs">
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2 text-sm font-semibold text-slate-900 dark:text-slate-100">
          <img src={`./assets/logos/${logo}.svg`} width={18} height={18} alt="" className="shrink-0" />
          <span>{provider}</span>
          <span className="font-normal text-slate-500 dark:text-slate-400">本周期</span>
        </div>
        {statusBadge && (
          <span
            title={statusBadge.title}
            className={`inline-flex items-center rounded-full border px-2.5 py-0.5 text-xs font-semibold ${statusBadge.toneClass}`}
          >
            {statusBadge.text}
          </span>
        )}
      </div>

      <div className="flex items-baseline gap-2" title={balanceTitle}>
        <strong className="font-mono-num text-3xl font-bold tracking-tight text-slate-900 dark:text-white">
          {pctStr(pace?.remaining)}
        </strong>
        <span className="text-sm text-slate-500 dark:text-slate-400">剩余</span>
        {cap && pace && (
          <span className="font-mono-num ml-1 text-sm font-medium text-slate-600 dark:text-slate-300">
            ≈ {moneyForPct(pace.remaining)}
          </span>
        )}
      </div>

      <div className="flex flex-col gap-2.5">
        {rows.map((row) => (
          <div key={row.label} className="flex flex-col gap-1">
            <div className="flex items-center justify-between text-xs">
              <div className="flex items-center gap-2">
                <span className="w-8 font-medium text-slate-600 dark:text-slate-400">{row.label}</span>
                <b className="font-mono-num font-semibold text-slate-800 dark:text-slate-200">{pctStr(row.value)}</b>
              </div>
              <span className="font-mono-num text-slate-500 dark:text-slate-400">{row.amount}</span>
            </div>
            <div
              className="relative h-2 w-full overflow-visible rounded-full bg-slate-200 dark:bg-slate-800"
              role="progressbar"
              aria-label={`${provider} ${row.label}已用比例`}
              aria-valuemin={0}
              aria-valuemax={100}
              aria-valuenow={row.value != null ? Number(row.value.toFixed(2)) : undefined}
            >
              <div
                className={`h-full rounded-full transition-all duration-300 ${row.fillClass}`}
                style={{ width: `${Math.min(100, Math.max(0, row.value ?? 0))}%` }}
              />
              {row.showMarker && active && pace && (
                <span
                  aria-hidden="true"
                  title={`当前周期时间进度 ${pace.elapsed.toFixed(1)}%`}
                  className="absolute -top-0.5 h-3 w-0.5 rounded-full bg-amber-500 dark:bg-amber-400"
                  style={{ left: `${Math.min(100, Math.max(0, pace.elapsed))}%` }}
                />
              )}
            </div>
          </div>
        ))}
      </div>

      <div className="mt-0.5 flex flex-wrap items-center justify-between gap-2 border-t border-slate-200 pt-2.5 text-xs text-slate-500 dark:border-slate-800 dark:text-slate-400">
        <span className="font-mono-num">
          {active && pace
            ? `${formatShortStamp(pace.start)} → ${formatShortStamp(pace.end)}`
            : pace?.idle
              ? '本周期尚未开始'
              : '等待账号额度同步'}
        </span>
        <span className="font-medium text-slate-700 dark:text-slate-300">
          {active && pace ? quotaRemainingText(pace.end - now) : ''}
        </span>
      </div>
    </div>
  );
}

export function QuotaCards({ quotas, currency, gbpRate, now }: QuotaCardsProps) {
  const geminiQuota = quotas?.providers?.gemini?.weekly || quotas?.weekly_cycle || quotas?.rolling_1w || {};
  const claudeQuota = quotas?.providers?.claude_gpt?.weekly || {};

  return (
    <section aria-label="账号整体配额状态" className="grid grid-cols-1 gap-4 lg:grid-cols-2">
      <SingleQuotaCard
        provider="Gemini"
        logo="gemini"
        quota={geminiQuota}
        currency={currency}
        gbpRate={gbpRate}
        now={now}
      />
      <SingleQuotaCard
        provider="Claude & GPT"
        logo="claude"
        quota={claudeQuota}
        currency={currency}
        gbpRate={gbpRate}
        now={now}
      />
    </section>
  );
}

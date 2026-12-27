import { Activity, Clock, Coins, Layers, ShieldAlert } from 'lucide-react';
import type { CurrencyMode } from '../types/telemetry';
import type { UsageSummaryResult } from '../lib/usage';
import { formatCompactNumber, formatDurationZh, formatMoneyFixed, formatNumber } from '../lib/format';

interface UsageKpiCardsProps {
  summary: UsageSummaryResult;
  windowLabelText: string;
  unavailable?: string;
  currency: CurrencyMode;
  gbpRate: number;
  onDiagnosticsClick?: () => void;
}

export function UsageKpiCards({
  summary,
  windowLabelText,
  unavailable,
  currency,
  gbpRate,
  onDiagnosticsClick,
}: UsageKpiCardsProps) {
  const { totals, incidents, waste, wasteCost, actualWasteCost } = summary;
  const cacheHitRatio =
    totals.cacheInput > 0 ? `${((100 * totals.cacheMatched) / totals.cacheInput).toFixed(1)}%` : '—';
  const avgLatency = formatDurationZh(totals.timed > 0 ? totals.latency / totals.timed : null);
  const actualCost = totals.actual_cost_usd ?? totals.cost_usd;
  const stdCost = totals.cost_usd;
  const hasDiffCost = actualCost != null && stdCost != null && Math.abs(actualCost - stdCost) > 1e-6;
  const costSubtext = hasDiffCost
    ? `标准 API ${formatMoneyFixed(stdCost, currency, gbpRate, 2)}`
    : windowLabelText || '已按订阅倍率折算';
  const effectiveWasteCost = actualWasteCost ?? wasteCost;

  const cards = [
    {
      id: 'requests',
      title: '总调用次数',
      value: unavailable ? '—' : formatNumber(totals.main + totals.child),
      subtext: unavailable || `主会话 ${formatNumber(totals.main)} · 子代理 ${formatNumber(totals.child)}`,
      icon: Activity,
      badgeCls: 'bg-blue-500/15 text-blue-600 dark:text-blue-400',
      valCls: 'text-slate-900 dark:text-white',
      clickable: false,
    },
    {
      id: 'tokens',
      title: '总 Token（含 Thinking）',
      value: unavailable ? '—' : formatCompactNumber(totals.tokens),
      subtext:
        unavailable ||
        `未缓存 ${formatCompactNumber(totals.uncached)} · 输出 ${formatCompactNumber(totals.output)}${
          totals.thinking > 0 ? `（思考 ${formatCompactNumber(totals.thinking)}）` : ''
        } · 缓存 ${formatCompactNumber(totals.cached)}（命中率 ${cacheHitRatio}）`,
      icon: Layers,
      badgeCls: 'bg-amber-500/15 text-amber-600 dark:text-amber-400',
      valCls: 'text-amber-600 dark:text-amber-400',
      clickable: false,
    },
    {
      id: 'cost',
      title: '订阅实际消耗',
      value: unavailable ? '—' : formatMoneyFixed(actualCost, currency, gbpRate, 2),
      subtext: unavailable || costSubtext,
      icon: Coins,
      badgeCls: 'bg-emerald-500/15 text-emerald-600 dark:text-emerald-400',
      valCls: 'text-emerald-600 dark:text-emerald-400',
      clickable: false,
    },
    {
      id: 'diagnostics',
      title: incidents.length > 0 ? '缓存损耗' : '平均耗时',
      value: unavailable
        ? '—'
        : incidents.length > 0
          ? formatMoneyFixed(effectiveWasteCost, currency, gbpRate, 2)
          : avgLatency,
      subtext:
        unavailable ||
        (incidents.length > 0
          ? `${formatNumber(incidents.length)} 次失效 · ${formatCompactNumber(waste)} Token · 平均耗时 ${avgLatency}`
          : '未检测到模型切换缓存失效'),
      icon: incidents.length > 0 ? ShieldAlert : Clock,
      badgeCls:
        incidents.length > 0
          ? 'bg-rose-500/15 text-rose-600 dark:text-rose-400'
          : 'bg-purple-500/15 text-purple-600 dark:text-purple-400',
      valCls: incidents.length > 0 ? 'text-rose-600 dark:text-rose-400' : 'text-slate-900 dark:text-white',
      clickable: Boolean(onDiagnosticsClick),
    },
  ];

  return (
    <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
      {cards.map((card) => {
        const IconComp = card.icon;
        const inner = (
          <>
            <div className={`flex h-10 w-10 shrink-0 items-center justify-center rounded-xl ${card.badgeCls}`}>
              <IconComp className="h-5 w-5" />
            </div>
            <div className="min-w-0 flex-1">
              <div className="truncate text-xs font-medium text-slate-500 dark:text-slate-400">{card.title}</div>
              <div className={`font-mono-num mt-1 text-xl font-bold leading-tight tracking-tight ${card.valCls}`}>
                {card.value}
              </div>
              <div className="mt-1 break-words text-xs leading-snug text-slate-500 dark:text-slate-400" title={card.subtext}>
                {card.subtext}
              </div>
            </div>
          </>
        );
        if (card.clickable) {
          return (
            <button
              key={card.id}
              type="button"
              onClick={onDiagnosticsClick}
              className="dash-card flex min-w-0 cursor-pointer items-start gap-3.5 p-4 text-left transition-colors hover:border-blue-400/70 dark:hover:border-sky-500/60"
            >
              {inner}
            </button>
          );
        }
        return (
          <div key={card.id} className="dash-card flex min-w-0 items-start gap-3.5 p-4 text-left">
            {inner}
          </div>
        );
      })}
    </div>
  );
}

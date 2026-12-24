import { useMemo } from 'react';
import { Doughnut } from 'react-chartjs-2';
import type { ChartOptions } from 'chart.js';
import type { CurrencyMode, DistributionRow } from '../types/telemetry';
import { formatMoney, formatTokens, resolveSeriesColors } from '../lib/format';
import { isOneOf, PREF_PREFIX, usePersistedState } from '../lib/storage';
import '../lib/chartSetup';

const isDonutMetric = isOneOf(['tokens', 'cost'] as const);

export interface DonutPanelSpec {
  id: string;
  title: string;
  itemLabel: string;
  items: DistributionRow[];
  emptyText?: string;
  metricToggle?: boolean;
  showCalls?: boolean;
  showCost?: boolean;
}

interface UsageDonutPairProps {
  panels: DonutPanelSpec[];
  currency: CurrencyMode;
  gbpRate: number;
}

function SingleDonutPanel({
  panel,
  currency,
  gbpRate,
}: {
  panel: DonutPanelSpec;
  currency: CurrencyMode;
  gbpRate: number;
}) {
  const [metric, setMetric] = usePersistedState<'tokens' | 'cost'>(
    `${PREF_PREFIX}donut_metric_${panel.id}`,
    'tokens',
    isDonutMetric,
  );
  const items = panel.items || [];

  const actualCostOf = (item: DistributionRow) =>
    item.actual_cost_usd !== undefined ? item.actual_cost_usd : item.cost_usd;

  const canToggle =
    panel.metricToggle !== false && items.some((i) => {
      const v = actualCostOf(i);
      return v != null && v > 0;
    });
  const activeMetric = canToggle ? metric : 'tokens';

  const showCalls =
    typeof panel.showCalls === 'boolean' ? panel.showCalls : items.some((i) => i.calls != null);
  const showCost =
    typeof panel.showCost === 'boolean'
      ? panel.showCost
      : items.some((i) => i.cost_usd != null || i.actual_cost_usd != null);

  const colors = useMemo(() => resolveSeriesColors(items), [items]);

  const chartData = useMemo(
    () => ({
      labels: items.map((i) => i.label),
      datasets: [
        {
          data: items.map((i) =>
            activeMetric === 'cost' ? Number(actualCostOf(i) || 0) : Number(i.tokens || 0),
          ),
          backgroundColor: colors,
          borderWidth: 0,
        },
      ],
    }),
    [items, colors, activeMetric],
  );

  const options: ChartOptions<'doughnut'> = useMemo(
    () => ({
      responsive: true,
      maintainAspectRatio: false,
      cutout: '58%',
      plugins: {
        legend: { display: false },
        tooltip: {
          callbacks: {
            label: (ctx) => {
              const value = Number(ctx.raw || 0);
              const total = (ctx.dataset.data as number[]).reduce((a, b) => a + b, 0);
              const pct = total > 0 ? ((value / total) * 100).toFixed(1) : '0.0';
              const formatted =
                activeMetric === 'cost' ? formatMoney(value, currency, gbpRate) : formatTokens(value);
              return `${ctx.label}: ${formatted} (${pct}%)`;
            },
          },
        },
      },
    }),
    [activeMetric, currency, gbpRate],
  );

  return (
    <div className="dash-card min-w-0 p-4">
      <div className="mb-4 flex items-center justify-between gap-3">
        <h3 className="truncate text-sm font-semibold text-slate-900 dark:text-white">{panel.title}</h3>
        {canToggle && (
          <div className="inline-flex shrink-0 rounded-lg bg-slate-100 p-0.5 dark:bg-slate-800">
            {(
              [
                { value: 'tokens', label: '按 Token' },
                { value: 'cost', label: '按费用' },
              ] as const
            ).map((opt) => (
              <button
                key={opt.value}
                type="button"
                aria-pressed={activeMetric === opt.value}
                onClick={() => setMetric(opt.value)}
                className={`cursor-pointer rounded-md px-2.5 py-1 text-xs font-medium transition-colors ${
                  activeMetric === opt.value
                    ? 'bg-white text-slate-900 shadow-xs dark:bg-slate-700 dark:text-white'
                    : 'text-slate-500 hover:text-slate-700 dark:text-slate-400 dark:hover:text-slate-200'
                }`}
              >
                {opt.label}
              </button>
            ))}
          </div>
        )}
      </div>

      {items.length > 0 ? (
        <div className="flex flex-col items-center gap-4 xl:flex-row xl:items-center xl:gap-4">
          <div className="h-36 w-36 shrink-0">
            <Doughnut data={chartData} options={options} />
          </div>
          <div className="max-h-52 w-full min-w-0 flex-1 overflow-auto">
            <table className="w-full text-xs">
              <thead>
                <tr className="text-slate-500 dark:text-slate-400">
                  <th className="whitespace-nowrap pb-2 text-left font-semibold">{panel.itemLabel}</th>
                  {showCalls && <th className="whitespace-nowrap pb-2 pl-2 text-right font-semibold">请求</th>}
                  <th className="whitespace-nowrap pb-2 pl-2 text-right font-semibold">Token</th>
                  {showCost && <th className="whitespace-nowrap pb-2 pl-2 text-right font-semibold">实际</th>}
                  {showCost && <th className="whitespace-nowrap pb-2 pl-2 text-right font-semibold">标准</th>}
                </tr>
              </thead>
              <tbody>
                {items.map((item, idx) => {
                  const act = actualCostOf(item);
                  return (
                    <tr
                      key={item.key || item.label || idx}
                      className="border-t border-slate-100 hover:bg-slate-50 dark:border-slate-800 dark:hover:bg-slate-800/50"
                    >
                      <td className="max-w-[130px] truncate py-1.5 font-medium text-slate-900 dark:text-slate-100" title={item.label}>
                        <span className="inline-flex max-w-full items-center gap-1.5">
                          <span
                            className="inline-block h-2.5 w-2.5 shrink-0 rounded-xs"
                            style={{ backgroundColor: colors[idx] }}
                          />
                          <span className="truncate">{item.label}</span>
                        </span>
                      </td>
                      {showCalls && (
                        <td className="font-mono-num whitespace-nowrap py-1.5 pl-2 text-right text-slate-600 dark:text-slate-300">
                          {item.calls == null ? '—' : item.calls.toLocaleString()}
                        </td>
                      )}
                      <td className="font-mono-num whitespace-nowrap py-1.5 pl-2 text-right text-slate-600 dark:text-slate-300">
                        {formatTokens(item.tokens)}
                      </td>
                      {showCost && (
                        <td className="font-mono-num whitespace-nowrap py-1.5 pl-2 text-right font-medium text-emerald-600 dark:text-emerald-400">
                          {act == null ? '—' : formatMoney(act, currency, gbpRate)}
                        </td>
                      )}
                      {showCost && (
                        <td className="font-mono-num whitespace-nowrap py-1.5 pl-2 text-right text-slate-500 dark:text-slate-400">
                          {item.cost_usd == null ? '—' : formatMoney(item.cost_usd, currency, gbpRate)}
                        </td>
                      )}
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        </div>
      ) : (
        <div className="flex h-44 items-center justify-center text-sm text-slate-500 dark:text-slate-400">
          {panel.emptyText || '暂无数据'}
        </div>
      )}
    </div>
  );
}

export function UsageDonutPair({ panels, currency, gbpRate }: UsageDonutPairProps) {
  return (
    <div className="grid grid-cols-1 gap-5 lg:grid-cols-2">
      {panels.map((p) => (
        <SingleDonutPanel key={p.id} panel={p} currency={currency} gbpRate={gbpRate} />
      ))}
    </div>
  );
}

import { Fragment, useMemo, useState } from 'react';
import { Doughnut } from 'react-chartjs-2';
import { ChevronRight } from 'lucide-react';
import type { ChartOptions } from 'chart.js';
import type { CurrencyMode, DistributionRow } from '../types/telemetry';
import { formatMoney, formatTokens, resolveSeriesColors } from '../lib/format';
import { isOneOf, PREF_PREFIX, usePersistedState } from '../lib/storage';
import '../lib/chartSetup';

const isDistView = isOneOf(['model_distribution', 'group_ranking'] as const);

interface ModelDistributionChartProps {
  modelStats: DistributionRow[];
  groupStats: DistributionRow[];
  family: boolean;
  currency: CurrencyMode;
  gbpRate: number;
}

export function ModelDistributionChart({
  modelStats,
  groupStats,
  family,
  currency,
  gbpRate,
}: ModelDistributionChartProps) {
  const [activeView, setActiveView] = usePersistedState<'model_distribution' | 'group_ranking'>(
    `${PREF_PREFIX}model_dist_view`,
    'model_distribution',
    isDistView,
  );
  const [expandedKey, setExpandedKey] = useState<string | null>(null);

  const groupLabel = family ? '成员' : '工作区';
  const rankingLabel = `${groupLabel}排行`;
  const itemLabel = activeView === 'model_distribution' ? '模型' : groupLabel;
  const displayStats = activeView === 'model_distribution' ? modelStats : groupStats;

  const showCalls = useMemo(
    () =>
      !family ||
      displayStats.some((row) => row.calls != null || row.breakdown.some((b) => b.calls != null)),
    [family, displayStats],
  );

  const actualCostOf = (entry: { cost_usd: number | null; actual_cost_usd?: number | null }) =>
    entry.actual_cost_usd !== undefined ? entry.actual_cost_usd : entry.cost_usd;

  const showCost = useMemo(
    () =>
      displayStats.some(
        (row) =>
          row.cost_usd != null ||
          row.actual_cost_usd != null ||
          row.breakdown.some((b) => b.cost_usd != null || b.actual_cost_usd != null),
      ),
    [displayStats],
  );

  const sliceColors = useMemo(() => resolveSeriesColors(displayStats), [displayStats]);
  const memberColorMap = useMemo(() => {
    const resolved = resolveSeriesColors(groupStats);
    return new Map(groupStats.map((g, i) => [g.key, resolved[i]]));
  }, [groupStats]);
  const hideSwatches = family && activeView === 'group_ranking';

  const rowLabel = (item: DistributionRow, index: number) =>
    activeView === 'model_distribution' ? item.label : `#${index + 1} ${item.label}`;

  const chartData = useMemo(
    () => ({
      labels: displayStats.map(rowLabel),
      datasets: [
        {
          data: displayStats.map((r) => r.tokens),
          backgroundColor: sliceColors,
          borderWidth: 0,
        },
      ],
    }),
    [displayStats, sliceColors, activeView],
  );

  const options: ChartOptions<'doughnut'> = useMemo(
    () => ({
      responsive: true,
      maintainAspectRatio: false,
      cutout: '56%',
      plugins: {
        legend: { display: false },
        tooltip: {
          callbacks: {
            label: (ctx) => {
              const value = Number(ctx.raw || 0);
              const total = (ctx.dataset.data as number[]).reduce((a, b) => a + b, 0);
              const pct = total > 0 ? ((value / total) * 100).toFixed(1) : '0.0';
              return `${ctx.label}: ${formatTokens(value)} (${pct}%)`;
            },
          },
        },
      },
    }),
    [],
  );

  const colCount = 2 + (showCalls ? 1 : 0) + (showCost ? 2 : 0);

  return (
    <div className="dash-card min-w-0 p-4">
      <div className="mb-4 flex min-h-8 items-center justify-between gap-3">
        <h3 className="text-sm font-semibold text-slate-900 dark:text-white">
          {activeView === 'model_distribution' ? '模型分布' : rankingLabel}
        </h3>
        <div className="inline-flex rounded-lg bg-slate-100 p-1 dark:bg-slate-800">
          {(
            [
              { key: 'model_distribution', label: '模型分布' },
              { key: 'group_ranking', label: rankingLabel },
            ] as const
          ).map((v) => (
            <button
              key={v.key}
              type="button"
              aria-pressed={activeView === v.key}
              onClick={() => {
                setActiveView(v.key);
                setExpandedKey(null);
              }}
              className={`cursor-pointer rounded-md px-2.5 py-1 text-xs font-medium transition-colors ${
                activeView === v.key
                  ? 'bg-white text-slate-900 shadow-xs dark:bg-slate-700 dark:text-white'
                  : 'text-slate-500 hover:text-slate-700 dark:text-slate-400 dark:hover:text-slate-200'
              }`}
            >
              {v.label}
            </button>
          ))}
        </div>
      </div>

      {displayStats.length > 0 ? (
        <div className="flex min-h-[216px] flex-col items-center gap-4 sm:flex-row sm:items-center sm:gap-5 xl:gap-6">
          <div className="h-40 w-40 shrink-0 sm:h-48 sm:w-48 lg:h-52 lg:w-52">
            <Doughnut data={chartData} options={options} />
          </div>
          <div className="max-h-[216px] w-full min-w-0 flex-1 overflow-auto">
            <table className="w-full text-xs">
              <thead>
                <tr className="text-slate-500 dark:text-slate-400">
                  <th className="whitespace-nowrap pb-2 text-left font-semibold">{itemLabel}</th>
                  {showCalls && <th className="whitespace-nowrap pb-2 pl-2 text-right font-semibold">请求</th>}
                  <th className="whitespace-nowrap pb-2 pl-2 text-right font-semibold">Token</th>
                  {showCost && <th className="whitespace-nowrap pb-2 pl-2 text-right font-semibold">实际</th>}
                  {showCost && (
                    <th className="hidden whitespace-nowrap pb-2 pl-2 text-right font-semibold sm:table-cell">标准</th>
                  )}
                </tr>
              </thead>
              <tbody>
                {displayStats.map((item, idx) => {
                  const isExpanded = expandedKey === item.key;
                  const act = actualCostOf(item);
                  return (
                    <Fragment key={item.key}>
                      <tr
                        onClick={() =>
                          item.breakdown.length > 0 && setExpandedKey(isExpanded ? null : item.key)
                        }
                        className={`border-t border-slate-100 transition-colors hover:bg-slate-50 dark:border-slate-800 dark:hover:bg-slate-800/50 ${
                          item.breakdown.length > 0 ? 'cursor-pointer' : ''
                        }`}
                      >
                        <td className="max-w-[130px] truncate py-1.5 font-medium" title={item.label}>
                          <div className="inline-flex max-w-full items-center gap-1.5">
                            {item.breakdown.length > 0 && (
                              <ChevronRight
                                className={`h-3.5 w-3.5 shrink-0 text-blue-600 transition-transform dark:text-blue-400 ${
                                  isExpanded ? 'rotate-90' : ''
                                }`}
                              />
                            )}
                            {!hideSwatches && (
                              <span
                                className="inline-block h-2.5 w-2.5 shrink-0 rounded-xs"
                                style={{ backgroundColor: sliceColors[idx] }}
                              />
                            )}
                            <span
                              style={hideSwatches ? { color: sliceColors[idx] } : undefined}
                              className={`truncate ${
                                hideSwatches
                                  ? 'font-semibold'
                                  : item.breakdown.length > 0
                                    ? 'text-blue-600 dark:text-blue-400'
                                    : 'text-slate-900 dark:text-slate-100'
                              }`}
                            >
                              {rowLabel(item, idx)}
                            </span>
                          </div>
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
                          <td
                            className={`font-mono-num whitespace-nowrap py-1.5 pl-2 text-right font-medium ${
                              act == null ? 'text-slate-400' : 'text-emerald-600 dark:text-emerald-400'
                            }`}
                          >
                            {act == null ? '—' : formatMoney(act, currency, gbpRate)}
                          </td>
                        )}
                        {showCost && (
                          <td className="font-mono-num hidden whitespace-nowrap py-1.5 pl-2 text-right text-slate-500 sm:table-cell dark:text-slate-400">
                            {item.cost_usd == null ? '—' : formatMoney(item.cost_usd, currency, gbpRate)}
                          </td>
                        )}
                      </tr>
                      {isExpanded && item.breakdown.length > 0 && (
                        <tr className="bg-slate-50/80 dark:bg-slate-900/60">
                          <td colSpan={colCount} className="p-0">
                            <table className="w-full text-xs">
                              <tbody>
                                {item.breakdown.map((entry) => {
                                  const eAct = actualCostOf(entry);
                                  return (
                                    <tr
                                      key={entry.key}
                                      className="border-t border-slate-100/80 dark:border-slate-800/70"
                                    >
                                      <td
                                        style={
                                          family && activeView === 'model_distribution'
                                            ? { color: memberColorMap.get(entry.key) }
                                            : undefined
                                        }
                                        className={`max-w-[170px] truncate py-1.5 pl-7 pr-2 ${
                                          family && activeView === 'model_distribution'
                                            ? 'font-medium'
                                            : 'text-slate-700 dark:text-slate-300'
                                        }`}
                                        title={entry.label}
                                      >
                                        {entry.label}
                                      </td>
                                      {showCalls && (
                                        <td className="font-mono-num whitespace-nowrap py-1.5 pl-2 text-right text-slate-600 dark:text-slate-400">
                                          {entry.calls == null ? '—' : entry.calls.toLocaleString()}
                                        </td>
                                      )}
                                      <td className="font-mono-num whitespace-nowrap py-1.5 pl-2 text-right text-slate-600 dark:text-slate-400">
                                        {formatTokens(entry.tokens)}
                                      </td>
                                      {showCost && (
                                        <td className="font-mono-num whitespace-nowrap py-1.5 pl-2 text-right font-medium text-emerald-600 dark:text-emerald-400">
                                          {eAct == null ? '—' : formatMoney(eAct, currency, gbpRate)}
                                        </td>
                                      )}
                                      {showCost && (
                                        <td className="font-mono-num hidden whitespace-nowrap py-1.5 pl-2 pr-1 text-right text-slate-500 sm:table-cell dark:text-slate-400">
                                          {entry.cost_usd == null
                                            ? '—'
                                            : formatMoney(entry.cost_usd, currency, gbpRate)}
                                        </td>
                                      )}
                                    </tr>
                                  );
                                })}
                              </tbody>
                            </table>
                          </td>
                        </tr>
                      )}
                    </Fragment>
                  );
                })}
              </tbody>
            </table>
          </div>
        </div>
      ) : (
        <div className="flex h-[216px] items-center justify-center text-sm text-slate-500 dark:text-slate-400">
          暂无数据
        </div>
      )}
    </div>
  );
}

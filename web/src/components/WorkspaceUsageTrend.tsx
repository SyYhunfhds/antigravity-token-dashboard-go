import { useEffect, useMemo, useRef } from 'react';
import { Line } from 'react-chartjs-2';
import type { Chart as ChartJS, ChartOptions } from 'chart.js';
import type { ChartZoomRange, CurrencyMode, DistributionRow, OverviewBucket } from '../types/telemetry';
import { currencySymbol, formatMoney, formatTokens, resolveSeriesColors } from '../lib/format';
import { formatZoomSpan, useChartZoom } from '../lib/useChartZoom';
import { isOneOf, PREF_PREFIX, usePersistedState } from '../lib/storage';
import '../lib/chartSetup';

const isMetricMode = isOneOf(['tokens', 'cost'] as const);

interface WorkspaceUsageTrendProps {
  buckets: OverviewBucket[];
  groups: DistributionRow[];
  family: boolean;
  status?: string;
  dark: boolean;
  currency: CurrencyMode;
  gbpRate: number;
  canEditProfile?: boolean;
  onEditProfile?: () => void;
  zoomRange?: ChartZoomRange | null;
  onZoomChange?: (next: ChartZoomRange | null) => void;
}

export function WorkspaceUsageTrend({
  buckets,
  groups,
  family,
  status,
  dark,
  currency,
  gbpRate,
  canEditProfile,
  onEditProfile,
  zoomRange = null,
  onZoomChange,
}: WorkspaceUsageTrendProps) {
  const [metric, setMetric] = usePersistedState<'tokens' | 'cost'>(
    `${PREF_PREFIX}workspace_metric`,
    'tokens',
    isMetricMode,
  );

  const chartRef = useRef<ChartJS<'line'> | null>(null);
  const { containerRef, brush, currentRange, isZoomed, isPanning, onMouseDown, onDoubleClick } = useChartZoom({
    total: buckets.length,
    zoomRange,
    onZoomChange: onZoomChange ?? (() => undefined),
    chartRef,
  });

  const visibleBuckets = useMemo(
    () => (currentRange ? buckets.slice(currentRange.start, currentRange.end + 1) : buckets),
    [buckets, currentRange],
  );
  const zoomSpanText = useMemo(() => formatZoomSpan(buckets, currentRange), [buckets, currentRange]);

  const hasCostData = useMemo(
    () => buckets.some((b) => b.groupCosts && b.groupCosts.size > 0),
    [buckets],
  );

  useEffect(() => {
    if (!hasCostData && metric === 'cost') setMetric('tokens');
  }, [hasCostData, metric]);

  const visibleGroups = useMemo(() => (family ? groups : groups.slice(0, 12)), [family, groups]);

  const colors = useMemo(
    () => ({
      text: dark ? '#e2e8f0' : '#334155',
      grid: dark ? 'rgba(71, 85, 105, 0.35)' : '#e2e8f0',
    }),
    [dark],
  );

  const chartData = useMemo(() => {
    const resolved = resolveSeriesColors(visibleGroups);
    return {
      labels: visibleBuckets.map((b) => b.date),
      datasets: visibleGroups.map((group, idx) => {
        const color = resolved[idx];
        const fill = color.startsWith('#') ? `${color}20` : color.replace(')', ' / 0.15)');
        return {
          label: group.label,
          data: visibleBuckets.map((b) =>
            metric === 'cost'
              ? b.groupCosts?.get(group.key) ?? 0
              : b.groups?.get(group.key) ?? 0,
          ),
          borderColor: color,
          backgroundColor: fill,
          fill: false,
          tension: 0.3,
          cubicInterpolationMode: 'monotone' as const,
          borderWidth: 2,
          pointRadius: 2.5,
          pointHoverRadius: 4.5,
        };
      }),
    };
  }, [visibleBuckets, visibleGroups, metric]);

  useEffect(() => {
    chartRef.current?.update('none');
  }, [visibleBuckets, visibleGroups, metric]);

  const options: ChartOptions<'line'> = useMemo(
    () => ({
      responsive: true,
      maintainAspectRatio: false,
      animation: isZoomed ? false : undefined,
      interaction: { intersect: false, mode: 'index' },
      plugins: {
        legend: {
          position: 'top',
          labels: {
            color: colors.text,
            usePointStyle: true,
            pointStyle: 'circle',
            padding: 14,
            font: { size: 11 },
          },
        },
        tooltip: {
          itemSort: (a, b) => (Number(b.raw) || 0) - (Number(a.raw) || 0),
          callbacks: {
            label: (ctx) => {
              const val = Number(ctx.raw) || 0;
              return `${ctx.dataset.label}: ${
                metric === 'cost' ? formatMoney(val, currency, gbpRate) : formatTokens(val)
              }`;
            },
          },
        },
      },
      scales: {
        x: {
          grid: { color: colors.grid },
          ticks: {
            color: colors.text,
            maxRotation: 0,
            minRotation: 0,
            autoSkip: true,
            autoSkipPadding: 18,
            font: { size: 10 },
            callback(_val, idx) {
              const raw = visibleBuckets[idx]?.date ?? '';
              return raw.length > 10 ? raw.slice(5) : raw;
            },
          },
        },
        y: {
          min: 0,
          beginAtZero: true,
          grid: { color: colors.grid },
          ticks: {
            color: colors.text,
            font: { size: 10 },
            callback: (v) =>
              metric === 'cost'
                ? Number(v) === 0
                  ? `${currencySymbol(currency)}0`
                  : formatMoney(Number(v), currency, gbpRate)
                : formatTokens(Number(v)),
          },
        },
      },
    }),
    [colors, visibleBuckets, metric, currency, gbpRate, isZoomed],
  );

  return (
    <div className="dash-card min-w-0 p-4">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <h3 className="text-sm font-semibold text-slate-900 dark:text-white">
            {family ? '家庭组成员用量' : '工作区用量 (Top 12)'}
          </h3>
          {isZoomed && (
            <>
              {zoomSpanText && (
                <span className="font-mono-num rounded bg-slate-100 px-2 py-0.5 text-[11px] text-slate-600 dark:bg-slate-800 dark:text-slate-300">
                  {zoomSpanText}
                </span>
              )}
              <button
                type="button"
                onClick={() => onZoomChange?.(null)}
                className="cursor-pointer rounded-md border border-slate-200 bg-white px-2 py-0.5 text-xs font-medium text-slate-600 transition-colors hover:bg-slate-50 hover:text-slate-900 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-300 dark:hover:bg-slate-700"
              >
                重置缩放
              </button>
            </>
          )}
        </div>
        <div className="flex items-center gap-2">
          {family && canEditProfile && (
            <button
              type="button"
              onClick={onEditProfile}
              className="cursor-pointer rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
            >
              改名/改色
            </button>
          )}
          <div className="inline-flex rounded-lg bg-slate-100 p-1 dark:bg-slate-800" role="group" aria-label="统计指标">
            <button
              type="button"
              aria-pressed={metric === 'tokens'}
              onClick={() => setMetric('tokens')}
              className={`cursor-pointer rounded-md px-2.5 py-1 text-xs font-medium transition-colors ${
                metric === 'tokens'
                  ? 'bg-blue-600 text-white shadow-xs'
                  : 'text-slate-500 hover:text-slate-700 dark:text-slate-400 dark:hover:text-slate-200'
              }`}
            >
              Token
            </button>
            <button
              type="button"
              aria-pressed={metric === 'cost'}
              disabled={!hasCostData}
              onClick={() => hasCostData && setMetric('cost')}
              title={
                hasCostData
                  ? `切换为按 API 折算消费 (${currencySymbol(currency)}) 显示`
                  : family
                    ? '家庭组同步暂仅包含 Token，不含费用数据'
                    : '当前范围缺少完整计价数据'
              }
              className={`rounded-md px-2.5 py-1 text-xs font-medium transition-colors ${
                metric === 'cost'
                  ? 'bg-blue-600 text-white shadow-xs'
                  : hasCostData
                    ? 'cursor-pointer text-slate-500 hover:text-slate-700 dark:text-slate-400 dark:hover:text-slate-200'
                    : 'cursor-not-allowed text-slate-400 opacity-50'
              }`}
            >
              实际消费 ({currencySymbol(currency)})
            </button>
          </div>
        </div>
      </div>
      {status && (
        <p className="mb-2 text-xs text-slate-500 dark:text-slate-400" role="status">
          {status}
        </p>
      )}
      <div
        ref={containerRef}
        onMouseDown={onMouseDown}
        onDoubleClick={onDoubleClick}
        title="滚轮缩放时间轴 · 框选放大 · 缩放后拖拽平移 · 双击重置"
        className={`relative h-64 select-none ${
          visibleGroups.length > 0 && visibleBuckets.length > 0
            ? isPanning
              ? 'cursor-grabbing'
              : isZoomed
                ? 'cursor-grab'
                : 'cursor-crosshair'
            : ''
        }`}
      >
        {visibleGroups.length > 0 && visibleBuckets.length > 0 ? (
          <>
            <Line ref={chartRef} data={chartData} options={options} />
            {brush && brush.widthPx >= 4 && (
              <div
                className="pointer-events-none absolute border border-blue-500/80 bg-blue-500/15 dark:border-sky-400/80 dark:bg-sky-400/20"
                style={{
                  left: `${brush.leftPx}px`,
                  width: `${brush.widthPx}px`,
                  top: `${brush.topPx}px`,
                  height: `${brush.heightPx}px`,
                }}
              />
            )}
          </>
        ) : (
          <div className="flex h-full items-center justify-center text-sm text-slate-500 dark:text-slate-400">
            {family ? '这段时间未收到成员用量。' : '暂无工作区记录'}
          </div>
        )}
      </div>
    </div>
  );
}

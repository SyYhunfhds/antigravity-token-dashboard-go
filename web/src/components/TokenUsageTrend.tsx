import { useMemo, useRef } from 'react';
import { Line } from 'react-chartjs-2';
import type { Chart as ChartJS, ChartOptions } from 'chart.js';
import type { ChartZoomRange, CurrencyMode, OverviewBucket } from '../types/telemetry';
import { formatMoney, formatTokens } from '../lib/format';
import { formatZoomSpan, useChartZoom } from '../lib/useChartZoom';
import '../lib/chartSetup';

interface TokenUsageTrendProps {
  trendData: OverviewBucket[];
  dark: boolean;
  family: boolean;
  currency: CurrencyMode;
  gbpRate: number;
  zoomRange?: ChartZoomRange | null;
  onZoomChange?: (next: ChartZoomRange | null) => void;
}

export function TokenUsageTrend({
  trendData,
  dark,
  family,
  currency,
  gbpRate,
  zoomRange = null,
  onZoomChange,
}: TokenUsageTrendProps) {
  const chartRef = useRef<ChartJS<'line'> | null>(null);
  const { containerRef, brush, currentRange, isZoomed, isPanning, onMouseDown, onDoubleClick } = useChartZoom({
    total: trendData.length,
    zoomRange,
    onZoomChange: onZoomChange ?? (() => undefined),
    chartRef,
  });

  const visibleData = useMemo(
    () => (currentRange ? trendData.slice(currentRange.start, currentRange.end + 1) : trendData),
    [trendData, currentRange],
  );

  const zoomSpanText = useMemo(() => formatZoomSpan(trendData, currentRange), [trendData, currentRange]);

  const useDetailed = useMemo(
    () => !family || trendData.some((d) => Boolean(d.has_breakdown)),
    [family, trendData],
  );

  const colors = useMemo(
    () => ({
      text: dark ? '#e2e8f0' : '#334155',
      grid: dark ? 'rgba(71, 85, 105, 0.35)' : '#e2e8f0',
      input: '#3b82f6',
      output: '#10b981',
      cacheRead: '#06b6d4',
      cacheHitRate: '#8b5cf6',
    }),
    [dark],
  );

  const chartData = useMemo(() => {
    if (!visibleData.length) return null;
    const labels = visibleData.map((d) => d.date);
    if (!useDetailed) {
      return {
        labels,
        datasets: [
          {
            label: 'Token',
            data: visibleData.map((d) => d.total_tokens ?? 0),
            borderColor: colors.input,
            backgroundColor: `${colors.input}20`,
            fill: true,
            tension: 0.3,
            cubicInterpolationMode: 'monotone' as const,
            borderWidth: 2,
            pointRadius: 2.5,
            pointHoverRadius: 4.5,
          },
        ],
      };
    }

    return {
      labels,
      datasets: [
        {
          label: 'Input',
          data: visibleData.map((d) => d.input_tokens ?? 0),
          borderColor: colors.input,
          backgroundColor: `${colors.input}20`,
          fill: true,
          tension: 0.3,
          cubicInterpolationMode: 'monotone' as const,
          borderWidth: 2,
          pointRadius: 2.5,
          pointHoverRadius: 4.5,
        },
        {
          label: 'Output',
          data: visibleData.map((d) => d.output_tokens ?? 0),
          borderColor: colors.output,
          backgroundColor: `${colors.output}20`,
          fill: true,
          tension: 0.3,
          cubicInterpolationMode: 'monotone' as const,
          borderWidth: 2,
          pointRadius: 2.5,
          pointHoverRadius: 4.5,
        },
        {
          label: 'Cache Read',
          data: visibleData.map((d) => d.cache_read_tokens ?? 0),
          borderColor: colors.cacheRead,
          backgroundColor: `${colors.cacheRead}20`,
          fill: true,
          tension: 0.3,
          cubicInterpolationMode: 'monotone' as const,
          borderWidth: 2,
          pointRadius: 2.5,
          pointHoverRadius: 4.5,
        },
        {
          label: 'Cache Hit Rate',
          data: visibleData.map((d) => {
            const totalPrompt = (d.input_tokens ?? 0) + (d.cache_read_tokens ?? 0);
            return totalPrompt > 0 ? ((d.cache_read_tokens ?? 0) / totalPrompt) * 100 : null;
          }),
          borderColor: colors.cacheHitRate,
          backgroundColor: `${colors.cacheHitRate}20`,
          borderDash: [5, 5],
          spanGaps: true,
          fill: false,
          tension: 0.3,
          cubicInterpolationMode: 'monotone' as const,
          borderWidth: 2,
          pointRadius: 2.5,
          pointHoverRadius: 4.5,
          yAxisID: 'yPercent',
        },
      ],
    };
  }, [visibleData, useDetailed, colors]);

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
          callbacks: {
            label: (ctx) => {
              if (ctx.raw == null) return `${ctx.dataset.label}: —`;
              if (ctx.dataset.yAxisID === 'yPercent') {
                return `${ctx.dataset.label}: ${Number(ctx.raw).toFixed(1)}%`;
              }
              return `${ctx.dataset.label}: ${formatTokens(Number(ctx.raw))}`;
            },
            footer: (items) => {
              const bucket = visibleData[items[0]?.dataIndex ?? -1];
              if (!bucket) return '';
              const std = bucket.cost_usd;
              const actual = bucket.actual_cost_usd !== undefined ? bucket.actual_cost_usd : std;
              if (actual == null && std == null) return '';
              if (actual != null && std != null) {
                return `实际 ${formatMoney(actual, currency, gbpRate)} · 标准 ${formatMoney(std, currency, gbpRate)}`;
              }
              return `实际 ${formatMoney(actual ?? std, currency, gbpRate)}`;
            },
          },
        },
      },
      scales: {
        x: {
          grid: { color: colors.grid },
          ticks: {
            color: colors.text,
            font: { size: 10 },
            maxRotation: 0,
            autoSkipPadding: 20,
            callback(_val, idx) {
              const raw = visibleData[idx]?.date ?? '';
              return /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}$/.test(raw) ? raw.slice(5) : raw;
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
            callback: (v) => formatTokens(Number(v)),
          },
        },
        yPercent: {
          display: useDetailed,
          position: 'right',
          min: 0,
          max: 100,
          grid: { drawOnChartArea: false },
          ticks: {
            color: colors.cacheHitRate,
            font: { size: 10 },
            callback: (v) => `${v}%`,
          },
        },
      },
    }),
    [colors, visibleData, useDetailed, currency, gbpRate, isZoomed],
  );

  return (
    <div className="dash-card min-w-0 p-4">
      <div className="mb-4 flex min-h-8 flex-wrap items-center justify-between gap-2 sm:h-8 sm:flex-nowrap">
        <h3 className="text-sm font-semibold text-slate-900 dark:text-white">Token 使用趋势</h3>
        {isZoomed && (
          <div className="flex shrink-0 items-center gap-2">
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
          </div>
        )}
      </div>
      {chartData ? (
        <div
          ref={containerRef}
          onMouseDown={onMouseDown}
          onDoubleClick={onDoubleClick}
          title="滚轮缩放时间轴 · 框选放大 · 缩放后拖拽平移 · 双击重置"
          className={`relative h-[216px] select-none ${
            isPanning ? 'cursor-grabbing' : isZoomed ? 'cursor-grab' : 'cursor-crosshair'
          }`}
        >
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
        </div>
      ) : (
        <div className="flex h-[216px] items-center justify-center text-sm text-slate-500 dark:text-slate-400">
          暂无数据
        </div>
      )}
    </div>
  );
}

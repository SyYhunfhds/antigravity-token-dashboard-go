import { useMemo } from 'react';
import { Line } from 'react-chartjs-2';
import type { ChartOptions } from 'chart.js';
import type { CurrencyMode, OverviewBucket } from '../types/telemetry';
import { formatMoney, formatTokens } from '../lib/format';
import '../lib/chartSetup';

interface TokenUsageTrendProps {
  trendData: OverviewBucket[];
  dark: boolean;
  family: boolean;
  currency: CurrencyMode;
  gbpRate: number;
}

export function TokenUsageTrend({
  trendData,
  dark,
  family,
  currency,
  gbpRate,
}: TokenUsageTrendProps) {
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
    if (!trendData.length) return null;
    const labels = trendData.map((d) => d.date);
    if (!useDetailed) {
      return {
        labels,
        datasets: [
          {
            label: 'Token',
            data: trendData.map((d) => d.total_tokens ?? 0),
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
          data: trendData.map((d) => d.input_tokens ?? 0),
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
          data: trendData.map((d) => d.output_tokens ?? 0),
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
          data: trendData.map((d) => d.cache_read_tokens ?? 0),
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
          data: trendData.map((d) => {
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
  }, [trendData, useDetailed, colors]);

  const options: ChartOptions<'line'> = useMemo(
    () => ({
      responsive: true,
      maintainAspectRatio: false,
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
              const bucket = trendData[items[0]?.dataIndex ?? -1];
              if (!bucket) return '';
              const std = bucket.cost_usd;
              const actual = bucket.actual_cost_usd !== undefined ? bucket.actual_cost_usd : std;
              if (actual == null && std == null) return '';
              if (actual != null && std != null && Math.abs(actual - std) > 1e-6) {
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
          ticks: { color: colors.text, font: { size: 10 }, maxRotation: 0, autoSkipPadding: 14 },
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
    [colors, trendData, useDetailed, currency, gbpRate],
  );

  return (
    <div className="dash-card min-w-0 p-4">
      <h3 className="mb-4 text-sm font-semibold text-slate-900 dark:text-white">Token 使用趋势</h3>
      {chartData ? (
        <div className="h-52">
          <Line data={chartData} options={options} />
        </div>
      ) : (
        <div className="flex h-52 items-center justify-center text-sm text-slate-500 dark:text-slate-400">
          暂无数据
        </div>
      )}
    </div>
  );
}

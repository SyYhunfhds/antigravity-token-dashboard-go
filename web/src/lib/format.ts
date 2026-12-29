import type { CurrencyMode } from '../types/telemetry';

export const CHART_COLORS = [
  '#3b82f6', '#10b981', '#f59e0b', '#ef4444', '#8b5cf6', '#ec4899',
  '#14b8a6', '#f97316', '#6366f1', '#84cc16', '#06b6d4', '#a855f7',
];

export const TEAM_COLOR_PRESETS = [
  '#3b82f6', '#10b981', '#f59e0b', '#ef4444', '#8b5cf6', '#ec4899', '#14b8a6', '#f97316',
  '#6366f1', '#84cc16', '#06b6d4', '#f43f5e', '#a855f7', '#22c55e', '#eab308', '#0ea5e9',
  '#d946ef', '#fb7185', '#2dd4bf', '#fb923c', '#818cf8', '#4ade80', '#facc15', '#38bdf8',
];

const HEX_COLOR = /^#[0-9a-f]{6}$/i;

export function normalizeHexColor(value: unknown): string | null {
  return typeof value === 'string' && HEX_COLOR.test(value) ? value.toLowerCase() : null;
}

export function resolveSeriesColors(items: { color?: string | null }[]): string[] {
  const claimed = new Set<string>();
  for (const item of items) {
    if (typeof item?.color === 'string' && HEX_COLOR.test(item.color)) {
      claimed.add(item.color.toLowerCase());
    }
  }
  const available = CHART_COLORS.filter((c) => !claimed.has(c.toLowerCase()));
  let cursor = 0;
  return items.map((item, idx) => {
    if (typeof item?.color === 'string' && HEX_COLOR.test(item.color)) {
      return item.color.toLowerCase();
    }
    if (cursor < available.length) {
      return available[cursor++];
    }
    return `hsl(${Math.round(idx * 137.508) % 360} 65% 55%)`;
  });
}

export function formatNumber(num: number | null | undefined): string {
  if (num == null || !Number.isFinite(num)) return '0';
  return Math.round(num).toLocaleString();
}

export function formatTokens(value: number | null | undefined): string {
  if (value == null || !Number.isFinite(value)) return '0';
  const abs = Math.abs(value);
  if (abs >= 1_000_000_000) return `${(value / 1_000_000_000).toFixed(2)}B`;
  if (abs >= 1_000_000) return `${(value / 1_000_000).toFixed(2)}M`;
  if (abs >= 1_000) return `${(value / 1_000).toFixed(2)}K`;
  return Math.round(value).toLocaleString();
}

export function formatCompactNumber(num: number | null | undefined): string {
  if (num == null || !Number.isFinite(num)) return '0';
  const abs = Math.abs(num);
  if (abs >= 1_000_000_000) return `${(num / 1_000_000_000).toFixed(1)}B`;
  if (abs >= 1_000_000) return `${(num / 1_000_000).toFixed(1)}M`;
  if (abs >= 1_000) return `${(num / 1_000).toFixed(1)}k`;
  return String(Math.round(num));
}

export function currencySymbol(currency: CurrencyMode): string {
  return currency === 'GBP' ? '£' : '$';
}

export function convertCurrency(usdVal: number, currency: CurrencyMode, gbpRate = 0.79): number {
  return currency === 'GBP' ? usdVal * gbpRate : usdVal;
}

export function formatMoney(
  usdVal: number | null | undefined,
  currency: CurrencyMode = 'USD',
  gbpRate = 0.79,
  decimals?: number,
): string {
  if (usdVal == null || !Number.isFinite(usdVal)) return '—';
  const val = convertCurrency(usdVal, currency, gbpRate);
  const sym = currencySymbol(currency);
  if (decimals !== undefined) {
    return `${sym}${val.toFixed(decimals)}`;
  }
  if (val === 0) return `${sym}0.00`;
  if (Math.abs(val) >= 1000) return `${sym}${(val / 1000).toFixed(2)}K`;
  if (Math.abs(val) >= 1) return `${sym}${val.toFixed(2)}`;
  return `${sym}${val.toFixed(Math.abs(val) >= 0.01 ? 3 : 4)}`;
}

export function formatMoneyFixed(
  usdVal: number | null | undefined,
  currency: CurrencyMode = 'USD',
  gbpRate = 0.79,
  decimals = 2,
): string {
  if (usdVal == null || !Number.isFinite(usdVal)) return '—';
  const val = convertCurrency(usdVal, currency, gbpRate);
  return `${currencySymbol(currency)}${val.toFixed(decimals)}`;
}

export function formatRatePrice(
  usdVal: number | null | undefined,
  currency: CurrencyMode = 'USD',
  gbpRate = 0.79,
): string {
  if (usdVal === null || usdVal === undefined || !Number.isFinite(usdVal)) return '—';
  const val = convertCurrency(usdVal, currency, gbpRate);
  const sym = currencySymbol(currency);
  if (val <= 0) return `${sym}0`;
  const formatted = val >= 1 ? Number(val.toFixed(2)) : Number(val.toFixed(4));
  return `${sym}${formatted}`;
}

export function formatLocalDate(timestamp: number): string {
  const date = new Date(timestamp);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

export function formatShortStamp(timestamp: number): string {
  const d = new Date(timestamp);
  if (Number.isNaN(d.getTime())) return '';
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getMonth() + 1}/${d.getDate()} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function formatFullTimestamp(timestamp: string | undefined | null): string {
  if (!timestamp) return '—';
  const ms = Date.parse(timestamp);
  if (Number.isNaN(ms)) return '—';
  const at = new Date(ms);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${at.getFullYear()}/${pad(at.getMonth() + 1)}/${pad(at.getDate())} ${pad(at.getHours())}:${pad(at.getMinutes())}:${pad(at.getSeconds())}`;
}

export function formatDurationCompact(ms: number | null | undefined): string | null {
  if (ms == null || !(ms > 0)) return null;
  const seconds = ms / 1000;
  const rounded = Math.round(seconds);
  if (rounded < 60) return `${seconds.toFixed(2)}s`;
  return `${Math.floor(rounded / 60)}m ${rounded % 60}s`;
}

export function formatDurationZh(ms: number | null | undefined): string {
  if (ms == null || !(ms > 0)) return '—';
  return ms >= 1000 ? `${(ms / 1000).toFixed(1)} 秒` : `${Math.round(ms)} 毫秒`;
}

export function formatTps(output: number | null | undefined, latency: number | null | undefined): string | null {
  if (output && latency && output > 0 && latency > 0) {
    return `${(output / (latency / 1000)).toFixed(1)} tok/s`;
  }
  return null;
}

export function formatBytes(bytes: number | null | undefined): string {
  if (bytes == null || !Number.isFinite(bytes) || bytes <= 0) return '';
  if (bytes >= 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`;
  if (bytes >= 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  if (bytes >= 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${Math.round(bytes)} B`;
}

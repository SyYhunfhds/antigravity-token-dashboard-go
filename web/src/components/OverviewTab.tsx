import { useMemo } from 'react';
import { RefreshCw } from 'lucide-react';
import type {
  CurrencyMode,
  OverviewGrain,
  OverviewRangePreset,
  OverviewScope,
  TeamUsagePayload,
  TelemetryData,
  TurnsStore,
} from '../types/telemetry';
import {
  OVERVIEW_HOUR_MS,
  USAGE_CYCLE_SLACK_MS,
  aggregateFamilyOverview,
  aggregatePersonalOverview,
  overviewWindowBounds,
  windowLabel,
} from '../lib/usage';
import { formatLocalDate, formatNumber } from '../lib/format';
import { isOneOf, PREF_PREFIX, usePersistedState } from '../lib/storage';
import { QuotaCards } from './QuotaCards';
import { DateRangePicker } from './DateRangePicker';
import { ModelDistributionChart } from './ModelDistributionChart';
import { TokenUsageTrend } from './TokenUsageTrend';
import { WorkspaceUsageTrend } from './WorkspaceUsageTrend';

interface OverviewTabProps {
  data: TelemetryData | null;
  turnsStore: TurnsStore | null;
  turnsLoading: boolean;
  turnsError: boolean;
  teamUsage: TeamUsagePayload | null;
  teamEnabled: boolean;
  scope: OverviewScope;
  onScopeChange: (scope: OverviewScope) => void;
  dark: boolean;
  currency: CurrencyMode;
  gbpRate: number;
  stopped: boolean;
  syncing: boolean;
  now: number;
  onRefresh: () => void;
  onOpenProfile?: () => void;
}

const VALID_RANGES = [
  'today',
  'yesterday',
  'last24Hours',
  '7days',
  '14days',
  '30days',
  'thisMonth',
  'lastMonth',
  'cycle',
  'custom',
] as const;

const isOverviewRange = isOneOf(VALID_RANGES);
const isOverviewGrain = isOneOf(['hour', 'day'] as const);
const isCustomDatePair = (v: unknown): v is { start: string; end: string } =>
  typeof v === 'object' &&
  v !== null &&
  typeof (v as { start?: unknown }).start === 'string' &&
  typeof (v as { end?: unknown }).end === 'string';

export function OverviewTab({
  data,
  turnsStore,
  turnsLoading,
  turnsError,
  teamUsage,
  teamEnabled,
  scope,
  onScopeChange,
  dark,
  currency,
  gbpRate,
  stopped,
  syncing,
  now,
  onRefresh,
  onOpenProfile,
}: OverviewTabProps) {
  const [range, setRange] = usePersistedState<OverviewRangePreset>(
    `${PREF_PREFIX}overview_range`,
    'last24Hours',
    isOverviewRange,
  );
  const [customDates, setCustomDates] = usePersistedState<{ start: string; end: string }>(
    `${PREF_PREFIX}overview_custom_dates`,
    () => ({
      start: formatLocalDate(now - 86_400_000),
      end: formatLocalDate(now),
    }),
    isCustomDatePair,
  );
  const [grain, setGrain] = usePersistedState<OverviewGrain>(
    `${PREF_PREFIX}overview_grain`,
    'hour',
    isOverviewGrain,
  );

  const computed = useMemo(() => {
    const win = overviewWindowBounds(range, now, data, customDates);
    const tracks = win.tracks ? Object.values(win.tracks).filter((t) => t.confirmed) : null;
    const family = scope === 'family';
    const cycleSlack = family ? 0 : USAGE_CYCLE_SLACK_MS;
    const start =
      tracks && tracks.length > 0
        ? Math.min(...tracks.map((t) => t.start)) - cycleSlack
        : win.start ?? now - 86_400_000;
    const end = tracks ? now : Math.min(now, win.end ?? now);
    if (!tracks) win.end = end;

    const longRange = end - start > 14 * 24 * OVERVIEW_HOUR_MS;
    const hourDisabled = longRange && !family;
    const effectiveGrain: OverviewGrain = hourDisabled ? 'day' : grain;

    const startDateStr = range === 'custom' ? customDates.start : formatLocalDate(start);
    const endDateStr = range === 'custom' ? customDates.end : formatLocalDate(end);
    const cycleDescription = tracks ? windowLabel(win) : '';

    if (tracks && !tracks.length) {
      return {
        startDateStr,
        endDateStr,
        hourDisabled,
        effectiveGrain,
        cycleDescription,
        message: '未读到有效的账号周期。可选择近 24 小时等范围查看已读取的记录。',
        status: '',
        buckets: [],
        models: [],
        groups: [],
      };
    }

    if (family) {
      const fam = aggregateFamilyOverview(teamUsage, teamEnabled, data, start, end, effectiveGrain, now, win);
      return {
        startDateStr,
        endDateStr,
        hourDisabled,
        effectiveGrain,
        cycleDescription,
        message: '',
        ...fam,
      };
    }

    if (start > end) {
      return {
        startDateStr,
        endDateStr,
        hourDisabled,
        effectiveGrain,
        cycleDescription,
        message: '所选日期还未到。',
        status: '',
        buckets: [],
        models: [],
        groups: [],
      };
    }

    if (!data?.conversations) {
      return {
        startDateStr,
        endDateStr,
        hourDisabled,
        effectiveGrain,
        cycleDescription,
        message: '还没有本地用量数据。打开 Antigravity 后等待看板同步。',
        status: '',
        buckets: [],
        models: [],
        groups: [],
      };
    }

    if (data.turns_revision && !turnsStore) {
      return {
        startDateStr,
        endDateStr,
        hourDisabled,
        effectiveGrain,
        cycleDescription,
        message: turnsError ? '调用记录读取失败，等待下次同步。' : turnsLoading ? '正在读取调用记录…' : '正在准备调用记录…',
        status: '',
        buckets: [],
        models: [],
        groups: [],
      };
    }

    const agg = aggregatePersonalOverview(data, turnsStore, win, effectiveGrain, start, end);
    const message = !agg.buckets.length
      ? agg.skipped
        ? '这段时间的调用记录缺少 Token 明细。'
        : '这段时间没有已读取的调用记录。'
      : agg.skipped
        ? `${formatNumber(agg.skipped)} 条调用缺少完整 Token 明细，未计入下方统计。`
        : '';

    return {
      startDateStr,
      endDateStr,
      hourDisabled,
      effectiveGrain,
      cycleDescription,
      message,
      status: '',
      ...agg,
    };
  }, [range, customDates, grain, scope, now, data, turnsStore, turnsLoading, turnsError, teamUsage, teamEnabled]);

  const family = scope === 'family';

  return (
    <div className="space-y-5">
      <QuotaCards quotas={data?.quotas} currency={currency} gbpRate={gbpRate} now={now} />

      <div className="dash-card p-4">
        <div className="flex flex-wrap items-center gap-3">
          <div className="flex items-center gap-2">
            <span className="text-xs font-medium text-slate-600 dark:text-slate-300">时间范围:</span>
            <DateRangePicker
              startDate={computed.startDateStr}
              endDate={computed.endDateStr}
              preset={range}
              onChange={({ startDate, endDate, preset }) => {
                setRange(preset);
                setCustomDates({ start: startDate, end: endDate });
                const days = (Date.parse(endDate) - Date.parse(startDate)) / 86_400_000;
                setGrain(preset === 'cycle' || days > 1 ? 'day' : 'hour');
              }}
            />
          </div>

          <button
            type="button"
            disabled={syncing || stopped}
            onClick={onRefresh}
            className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-50 disabled:cursor-not-allowed disabled:opacity-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${syncing ? 'animate-spin' : ''}`} />
            刷新
          </button>

          <div className="flex items-center gap-2">
            <span className="text-xs font-medium text-slate-600 dark:text-slate-300">数据范围:</span>
            <div
              role="group"
              aria-label="数据范围"
              className="inline-flex rounded-lg border border-slate-200 bg-slate-100 p-0.5 dark:border-slate-700 dark:bg-slate-900"
            >
              {(
                [
                  { value: 'personal', label: '个人' },
                  { value: 'family', label: '家庭组' },
                ] as const
              ).map((opt) => (
                <button
                  key={opt.value}
                  type="button"
                  aria-pressed={scope === opt.value}
                  onClick={() => onScopeChange(opt.value)}
                  className={`cursor-pointer rounded-md px-3 py-1 text-xs font-medium transition-colors ${
                    scope === opt.value
                      ? 'bg-white text-slate-900 shadow-xs dark:bg-slate-700 dark:text-white'
                      : 'text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
                  }`}
                >
                  {opt.label}
                </button>
              ))}
            </div>
          </div>

          <div className="ml-auto flex items-center gap-2">
            <span className="text-xs font-medium text-slate-600 dark:text-slate-300">粒度:</span>
            <div
              role="group"
              aria-label="粒度"
              className="inline-flex rounded-lg border border-slate-200 bg-slate-100 p-0.5 dark:border-slate-700 dark:bg-slate-900"
            >
              {(
                [
                  { value: 'hour', label: '按小时', disabled: computed.hourDisabled },
                  { value: 'day', label: '按天', disabled: false },
                ] as const
              ).map((opt) => (
                <button
                  key={opt.value}
                  type="button"
                  disabled={opt.disabled}
                  aria-pressed={computed.effectiveGrain === opt.value}
                  onClick={() => !opt.disabled && setGrain(opt.value)}
                  className={`rounded-md px-3 py-1 text-xs font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-45 ${
                    computed.effectiveGrain === opt.value
                      ? 'bg-white text-slate-900 shadow-xs dark:bg-slate-700 dark:text-white'
                      : 'cursor-pointer text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
                  }`}
                >
                  {opt.label}
                </button>
              ))}
            </div>
          </div>
        </div>

        {computed.cycleDescription && (
          <p className="mt-2.5 text-xs text-slate-500 dark:text-slate-400">{computed.cycleDescription}</p>
        )}
      </div>

      {computed.message && (
        <p role="status" className="text-xs font-medium text-slate-600 dark:text-slate-300">
          {computed.message}
        </p>
      )}

      {(computed.buckets.length > 0 || family) && (
        <div className="space-y-5">
          <div className="grid grid-cols-1 gap-5 lg:grid-cols-2">
            <ModelDistributionChart
              key={`model-dist-${scope}`}
              modelStats={computed.models}
              groupStats={computed.groups}
              family={family}
              currency={currency}
              gbpRate={gbpRate}
            />
            <TokenUsageTrend
              key={`token-trend-${scope}`}
              trendData={computed.buckets}
              dark={dark}
              family={family}
              currency={currency}
              gbpRate={gbpRate}
            />
          </div>
          <WorkspaceUsageTrend
            key={`workspace-trend-${scope}`}
            buckets={computed.buckets}
            groups={computed.groups}
            family={family}
            status={computed.status}
            dark={dark}
            currency={currency}
            gbpRate={gbpRate}
            canEditProfile={Boolean(onOpenProfile && teamUsage)}
            onEditProfile={onOpenProfile}
          />
        </div>
      )}
    </div>
  );
}

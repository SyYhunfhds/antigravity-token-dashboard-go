import { useMemo, useState } from 'react';
import { Eye, Home, RefreshCw, X } from 'lucide-react';
import type {
  CurrencyMode,
  OverviewGrain,
  OverviewRangePreset,
  OverviewScope,
  PinnedRangePreset,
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
import {
  DateRangePicker,
  DND_PRESET_MIME,
  DND_REORDER_MIME,
  OVERVIEW_DATE_PRESETS,
} from './DateRangePicker';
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
  peekGroup: string;
  onPeekGroupChange: (groupId: string) => void;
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

const VALID_PINNED = [
  'today',
  'yesterday',
  'last24Hours',
  '7days',
  '14days',
  '30days',
  'thisMonth',
  'lastMonth',
  'cycle',
] as const;

const DEFAULT_PINNED_RANGES: readonly PinnedRangePreset[] = ['today', 'cycle'];

const isOverviewRange = isOneOf(VALID_RANGES);
const isPinnedPreset = isOneOf(VALID_PINNED);
const isOverviewGrain = isOneOf(['hour', 'day'] as const);
const isCustomDatePair = (v: unknown): v is { start: string; end: string } =>
  typeof v === 'object' &&
  v !== null &&
  typeof (v as { start?: unknown }).start === 'string' &&
  typeof (v as { end?: unknown }).end === 'string';

const isPinnedRangeList = (v: unknown): v is PinnedRangePreset[] =>
  Array.isArray(v) && v.every((item) => isPinnedPreset(item));

export function OverviewTab({
  data,
  turnsStore,
  turnsLoading,
  turnsError,
  teamUsage,
  teamEnabled,
  scope,
  onScopeChange,
  peekGroup,
  onPeekGroupChange,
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
  const [pinnedRanges, setPinnedRanges] = usePersistedState<PinnedRangePreset[]>(
    `${PREF_PREFIX}pinned_ranges`,
    () => [...DEFAULT_PINNED_RANGES],
    isPinnedRangeList,
  );
  const [draggingPreset, setDraggingPreset] = useState<PinnedRangePreset | null>(null);
  const [dropActive, setDropActive] = useState(false);

  const togglePin = (preset: PinnedRangePreset) => {
    setPinnedRanges((prev) =>
      prev.includes(preset) ? prev.filter((item) => item !== preset) : [...prev, preset],
    );
  };

  const selectPinnedRange = (preset: PinnedRangePreset) => {
    const def = OVERVIEW_DATE_PRESETS.find((p) => p.value === preset);
    if (!def) return;
    const nextRange = def.getRange();
    setRange(preset);
    setCustomDates(nextRange);
    setGrain(def.defaultGrain);
  };

  const reorderPinned = (source: PinnedRangePreset, target: PinnedRangePreset) => {
    if (source === target) return;
    setPinnedRanges((prev) => {
      const fromIdx = prev.indexOf(source);
      const toIdx = prev.indexOf(target);
      if (fromIdx < 0 || toIdx < 0) return prev;
      const next = [...prev];
      next.splice(fromIdx, 1);
      next.splice(toIdx, 0, source);
      return next;
    });
  };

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
  const teamGroups = teamUsage?.groups ?? [];
  const ownGroup = teamUsage?.own_group || teamUsage?.group || teamGroups[0]?.id || '';
  const activeViewedGroup = peekGroup || teamUsage?.group || ownGroup;
  const isPeeking = Boolean(teamUsage?.is_peeking) || (Boolean(peekGroup) && Boolean(ownGroup) && peekGroup !== ownGroup);

  return (
    <div className="space-y-5">
      <QuotaCards quotas={data?.quotas} currency={currency} gbpRate={gbpRate} now={now} />

      <div className="dash-card p-4">
        <div className="flex flex-wrap items-center gap-3">
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-xs font-medium text-slate-600 dark:text-slate-300">时间范围:</span>
            <DateRangePicker
              startDate={computed.startDateStr}
              endDate={computed.endDateStr}
              preset={range}
              pinnedRanges={pinnedRanges}
              onTogglePin={togglePin}
              onDragPresetStart={(p) => setDraggingPreset(p)}
              onDragPresetEnd={() => {
                setDraggingPreset(null);
                setDropActive(false);
              }}
              onChange={({ startDate, endDate, preset }) => {
                setRange(preset);
                setCustomDates({ start: startDate, end: endDate });
                const days = (Date.parse(endDate) - Date.parse(startDate)) / 86_400_000;
                setGrain(preset === 'cycle' || days > 1 ? 'day' : 'hour');
              }}
            />

            {/* Pinned Quick Ranges Bar */}
            <div
              onDragOver={(e) => {
                if (e.dataTransfer.types.includes(DND_PRESET_MIME)) {
                  e.preventDefault();
                  e.dataTransfer.dropEffect = 'copy';
                  setDropActive(true);
                }
              }}
              onDragLeave={() => setDropActive(false)}
              onDrop={(e) => {
                e.preventDefault();
                setDropActive(false);
                setDraggingPreset(null);
                const raw = e.dataTransfer.getData(DND_PRESET_MIME);
                if (isPinnedPreset(raw)) {
                  setPinnedRanges((prev) => (prev.includes(raw) ? prev : [...prev, raw]));
                }
              }}
              className={`flex min-h-8 flex-wrap items-center gap-2 rounded-lg py-0 transition-all ${
                draggingPreset || dropActive
                  ? 'bg-blue-500/8 px-1.5 outline-1 outline-dashed outline-blue-500 dark:bg-sky-500/10 dark:outline-sky-400'
                  : ''
              }`}
              aria-label="收藏的时间范围快捷栏"
            >
              {pinnedRanges.map((presetKey) => {
                const def = OVERVIEW_DATE_PRESETS.find((p) => p.value === presetKey);
                if (!def) return null;
                const active = range === presetKey;
                return (
                  <div
                    key={presetKey}
                    draggable
                    onDragStart={(e) => {
                      e.dataTransfer.setData(DND_REORDER_MIME, presetKey);
                      e.dataTransfer.effectAllowed = 'move';
                    }}
                    onDragOver={(e) => {
                      if (e.dataTransfer.types.includes(DND_REORDER_MIME)) {
                        e.preventDefault();
                        e.dataTransfer.dropEffect = 'move';
                      }
                    }}
                    onDrop={(e) => {
                      const src = e.dataTransfer.getData(DND_REORDER_MIME);
                      if (isPinnedPreset(src)) {
                        e.preventDefault();
                        e.stopPropagation();
                        reorderPinned(src, presetKey);
                      }
                    }}
                    className={`group relative inline-flex h-8 items-center overflow-visible rounded-lg border text-xs font-medium transition-colors ${
                      active
                        ? 'border-blue-600 bg-blue-600 text-white shadow-2xs dark:border-sky-500 dark:bg-sky-500/25 dark:text-sky-200'
                        : 'border-slate-200 bg-slate-50 text-slate-700 hover:border-slate-300 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-800/80 dark:text-slate-300 dark:hover:bg-slate-700'
                    }`}
                  >
                    <button
                      type="button"
                      onClick={() => selectPinnedRange(presetKey)}
                      className="inline-flex h-full cursor-pointer items-center justify-center rounded-lg px-3 whitespace-nowrap"
                    >
                      {def.label}
                    </button>
                    <button
                      type="button"
                      title={`取消收藏 ${def.label}`}
                      aria-label={`取消收藏 ${def.label}`}
                      onClick={(e) => {
                        e.stopPropagation();
                        togglePin(presetKey);
                      }}
                      className="pointer-events-none absolute -top-1.5 -right-1.5 z-10 inline-flex h-4 w-4 cursor-pointer items-center justify-center rounded-full border border-slate-300 bg-white text-slate-500 opacity-0 shadow-xs transition-opacity group-hover:pointer-events-auto group-hover:opacity-100 hover:border-rose-400 hover:bg-rose-50 hover:text-rose-600 focus:pointer-events-auto focus:opacity-100 dark:border-slate-600 dark:bg-slate-800 dark:text-slate-300 dark:hover:border-rose-500/70 dark:hover:bg-rose-950 dark:hover:text-rose-300"
                    >
                      <X className="h-2.5 w-2.5" />
                    </button>
                  </div>
                );
              })}

              {(draggingPreset || dropActive) && (
                <span className="px-1.5 text-[11px] font-medium text-blue-600 dark:text-sky-300">
                  拖到此处收藏
                </span>
              )}
            </div>
          </div>

          <button
            type="button"
            disabled={syncing || stopped}
            onClick={onRefresh}
            className="inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-50 disabled:cursor-not-allowed disabled:opacity-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${syncing ? 'animate-spin' : ''}`} />
            刷新
          </button>

          <div className="flex items-center gap-2">
            <span className="text-xs font-medium text-slate-600 dark:text-slate-300">数据范围:</span>
            <div
              role="group"
              aria-label="数据范围"
              className="inline-flex h-8 items-center rounded-lg border border-slate-200 bg-slate-100 p-0.5 dark:border-slate-700 dark:bg-slate-900"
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
                  className={`inline-flex h-full cursor-pointer items-center rounded-md px-3 text-xs font-medium transition-colors ${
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
              className="inline-flex h-8 items-center rounded-lg border border-slate-200 bg-slate-100 p-0.5 dark:border-slate-700 dark:bg-slate-900"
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
                  className={`inline-flex h-full items-center rounded-md px-3 text-xs font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-45 ${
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

        {/* Family Group Read-Only Quick Peek Strip */}
        {family && teamGroups.length > 0 && (
          <div className="mt-3 flex flex-wrap items-center gap-2 border-t border-[var(--border-hairline)] pt-3">
            <span className="text-xs font-medium text-slate-600 dark:text-slate-300">查看家庭组:</span>
            <div className="flex flex-wrap items-center gap-1.5" role="group" aria-label="快捷切换家庭组">
              {teamGroups.map((g) => {
                const isOwn = g.id === ownGroup;
                const isActive = g.id === activeViewedGroup;
                return (
                  <button
                    key={g.id}
                    type="button"
                    aria-pressed={isActive}
                    onClick={() => onPeekGroupChange(isOwn ? '' : g.id)}
                    title={isOwn ? `${g.name}（我的上报归属组）` : `只读查看 ${g.name}（不改变上报归属）`}
                    className={`inline-flex cursor-pointer items-center gap-1.5 rounded-full border px-3 py-1 text-xs font-medium transition-colors ${
                      isActive
                        ? isOwn
                          ? 'border-blue-600 bg-blue-600 text-white shadow-2xs dark:border-sky-500 dark:bg-sky-500/25 dark:text-sky-200'
                          : 'border-amber-500 bg-amber-500/15 text-amber-800 shadow-2xs dark:border-amber-400/60 dark:text-amber-200'
                        : 'border-slate-200 bg-slate-50 text-slate-700 hover:border-slate-300 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-800/80 dark:text-slate-300 dark:hover:bg-slate-700'
                    }`}
                  >
                    {isOwn && <Home className="h-3 w-3 shrink-0" />}
                    <span>{g.name}</span>
                  </button>
                );
              })}
            </div>

            {isPeeking && (
              <div className="ml-auto flex flex-wrap items-center gap-2">
                <span className="inline-flex items-center gap-1 rounded-full border border-amber-500/40 bg-amber-500/12 px-2.5 py-0.5 text-xs font-semibold text-amber-800 dark:text-amber-300">
                  <Eye className="h-3.5 w-3.5" />
                  只读偷窥中 · 不上报
                </span>
                <button
                  type="button"
                  onClick={() => onPeekGroupChange('')}
                  className="cursor-pointer rounded-md border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
                >
                  回到我的组
                </button>
              </div>
            )}
          </div>
        )}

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

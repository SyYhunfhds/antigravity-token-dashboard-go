import { useEffect, useMemo, useState } from 'react';
import { Home, Link2, Settings, ShieldCheck, X } from 'lucide-react';
import type {
  ChartZoomRange,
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
  TEAM_ALL_GROUPS_ID,
  USAGE_CYCLE_SLACK_MS,
  aggregateFamilyOverview,
  aggregatePersonalOverview,
  familyCycleBounds,
  overviewWindowBounds,
} from '../lib/usage';
import { formatLocalDate, formatNumber } from '../lib/format';
import { isOneOf, PREF_PREFIX, usePersistedState, writeStored } from '../lib/storage';
import { QuotaCards } from './QuotaCards';
import {
  DateRangePicker,
  DEFAULT_PINNED_RANGES,
  DND_PRESET_MIME,
  DND_REORDER_MIME,
  OVERVIEW_DATE_PRESETS,
  PINNED_RANGES_EVENT,
  dedupePinnedRanges,
  isPinnedPreset,
  isPinnedRangeList,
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
  teamSnapshots: ReadonlyMap<string, TeamUsagePayload>;
  teamEnabled: boolean;
  teamInFlight?: boolean;
  scope: OverviewScope;
  onScopeChange: (scope: OverviewScope) => void;
  peekGroup: string;
  onPeekGroupChange: (groupId: string) => void;
  dark: boolean;
  currency: CurrencyMode;
  gbpRate: number;
  now?: number;
  androidMode?: boolean;
  onImportBundle?: (uri: string) => Promise<void>;
  onGoToSettings?: () => void;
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
  teamSnapshots,
  teamEnabled,
  teamInFlight = false,
  scope,
  onScopeChange,
  peekGroup,
  onPeekGroupChange,
  dark,
  currency,
  gbpRate,
  now,
  androidMode = false,
  onImportBundle,
  onGoToSettings,
  onOpenProfile,
}: OverviewTabProps) {
  const [onboardingUri, setOnboardingUri] = useState('');
  const [onboardingBusy, setOnboardingBusy] = useState(false);
  const [onboardingErr, setOnboardingErr] = useState('');
  const [range, setRange] = usePersistedState<OverviewRangePreset>(
    `${PREF_PREFIX}overview_range`,
    'last24Hours',
    isOverviewRange,
  );
  const [customDates, setCustomDates] = usePersistedState<{ start: string; end: string }>(
    `${PREF_PREFIX}overview_custom_dates`,
    () => {
      const initNow = now ?? Date.now();
      return {
        start: formatLocalDate(initNow - 86_400_000),
        end: formatLocalDate(initNow),
      };
    },
    isCustomDatePair,
  );
  const [visibilityTick, setVisibilityTick] = useState(0);
  useEffect(() => {
    const onVisibility = () => {
      if (!document.hidden) setVisibilityTick((t) => t + 1);
    };
    document.addEventListener('visibilitychange', onVisibility);
    return () => document.removeEventListener('visibilitychange', onVisibility);
  }, []);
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
  const [zoomRange, setZoomRange] = useState<ChartZoomRange | null>(null);

  // Sync pinned quick-ranges with UsageTimeBar
  useEffect(() => {
    const onSync = (event: Event) => {
      const detail = (event as CustomEvent<PinnedRangePreset[]>).detail;
      if (Array.isArray(detail)) {
        setPinnedRanges(dedupePinnedRanges(detail));
      }
    };
    window.addEventListener(PINNED_RANGES_EVENT, onSync);
    return () => window.removeEventListener(PINNED_RANGES_EVENT, onSync);
  }, [setPinnedRanges]);

  const updatePinnedRanges = (updater: (prev: PinnedRangePreset[]) => PinnedRangePreset[]) => {
    setPinnedRanges((prev) => {
      const cleaned = dedupePinnedRanges(updater(prev));
      writeStored(`${PREF_PREFIX}pinned_ranges`, cleaned);
      window.dispatchEvent(new CustomEvent(PINNED_RANGES_EVENT, { detail: cleaned }));
      return cleaned;
    });
  };

  const togglePin = (preset: PinnedRangePreset) => {
    updatePinnedRanges((prev) =>
      prev.includes(preset) ? prev.filter((item) => item !== preset) : [...prev, preset],
    );
  };

  // P1.7: Never overwrite grain when selecting a pinned preset
  const selectPinnedRange = (preset: PinnedRangePreset) => {
    if (preset === 'all') return;
    const def = OVERVIEW_DATE_PRESETS.find((p) => p.value === preset);
    if (!def) return;
    const nextRange = def.getRange();
    setRange(preset);
    setCustomDates(nextRange);
  };

  const reorderPinned = (source: PinnedRangePreset, target: PinnedRangePreset) => {
    if (source === target) return;
    updatePinnedRanges((prev) => {
      const fromIdx = prev.indexOf(source);
      const toIdx = prev.indexOf(target);
      if (fromIdx < 0 || toIdx < 0) return prev;
      const next = [...prev];
      next.splice(fromIdx, 1);
      next.splice(toIdx, 0, source);
      return next;
    });
  };

  const family = scope === 'family';
  const teamGroups = teamUsage?.groups ?? [];
  const ownGroup = teamUsage?.own_group || teamUsage?.group || teamGroups[0]?.id || '';
  const isAllGroups = family && peekGroup === TEAM_ALL_GROUPS_ID && teamGroups.length > 1;
  const activeViewedGroup = isAllGroups ? TEAM_ALL_GROUPS_ID : peekGroup || teamUsage?.group || ownGroup;
  const isPeeking =
    family &&
    (isAllGroups ||
      Boolean(teamUsage?.is_peeking) ||
      (Boolean(peekGroup) && Boolean(ownGroup) && peekGroup !== ownGroup));

  // Auto-reset zoom when query parameters or scope/group change (ignore background team updates in personal mode)
  const zoomGroupKey = family ? activeViewedGroup : '';
  useEffect(() => {
    setZoomRange(null);
  }, [scope, zoomGroupKey, grain, range, customDates.start, customDates.end]);

  const activeGroupSnapshot = useMemo(() => {
    if (isAllGroups) return teamUsage;
    if (activeViewedGroup && teamSnapshots.has(activeViewedGroup)) {
      return teamSnapshots.get(activeViewedGroup) ?? teamUsage;
    }
    return teamUsage;
  }, [isAllGroups, activeViewedGroup, teamSnapshots, teamUsage]);

  const effectiveNow = useMemo(
    () => now ?? Date.now(),
    [now, data, teamUsage, teamSnapshots, range, grain, scope, customDates.start, customDates.end, visibilityTick],
  );

  const computed = useMemo(() => {
    const win =
      range === 'cycle' && family && isPeeking
        ? familyCycleBounds(effectiveNow, {
            isAllGroups,
            activeGroup: activeViewedGroup,
            teamUsage,
            teamSnapshots,
          })
        : overviewWindowBounds(range, effectiveNow, data, customDates);

    const tracks = win.tracks ? Object.values(win.tracks).filter((t) => t.confirmed) : null;
    const cycleSlack = family ? 0 : USAGE_CYCLE_SLACK_MS;
    const start =
      tracks && tracks.length > 0
        ? Math.min(...tracks.map((t) => t.start)) - cycleSlack
        : win.start ?? effectiveNow - 86_400_000;
    const end = tracks ? effectiveNow : Math.min(effectiveNow, win.end ?? effectiveNow);
    if (!tracks) win.end = end;

    // P1.7: Never disable 按小时
    const effectiveGrain: OverviewGrain = grain;
    const startDateStr = range === 'custom' ? customDates.start : formatLocalDate(start);
    const endDateStr = range === 'custom' ? customDates.end : formatLocalDate(end);

    if (tracks && !tracks.length) {
      if (isAllGroups && teamInFlight && teamGroups.length > 1 && teamSnapshots.size < teamGroups.length) {
        return {
          startDateStr,
          endDateStr,
          effectiveGrain,
          message: '正在读取全部家庭组数据…',
          status: '',
          buckets: [],
          models: [],
          groups: [],
        };
      }
      if (isPeeking && !isAllGroups && activeViewedGroup && activeGroupSnapshot?.group !== activeViewedGroup) {
        const targetName = teamGroups.find((item) => item.id === activeViewedGroup)?.name || '';
        return {
          startDateStr,
          endDateStr,
          effectiveGrain,
          message: targetName ? `${targetName} · 正在读取…` : '正在读取家庭组数据…',
          status: '',
          buckets: [],
          models: [],
          groups: [],
        };
      }
      return {
        startDateStr,
        endDateStr,
        effectiveGrain,
        message: isPeeking
          ? '所选家庭组暂未同步有效的账号周期。可选择近 24 小时等范围查看已读取的记录。'
          : '未读到有效的账号周期。可选择近 24 小时等范围查看已读取的记录。',
        status: '',
        buckets: [],
        models: [],
        groups: [],
      };
    }

    if (family) {
      const fam = aggregateFamilyOverview(teamUsage, teamEnabled, data, start, end, effectiveGrain, effectiveNow, win, {
        isAllGroups,
        activeGroup: activeViewedGroup,
        teamSnapshots,
        teamInFlight,
      });
      return {
        startDateStr,
        endDateStr,
        effectiveGrain,
        message: '',
        ...fam,
      };
    }

    if (start > end) {
      return {
        startDateStr,
        endDateStr,
        effectiveGrain,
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
        effectiveGrain,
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
        effectiveGrain,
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
      effectiveGrain,
      message,
      status: '',
      ...agg,
    };
  }, [
    range,
    customDates,
    grain,
    family,
    isPeeking,
    isAllGroups,
    activeViewedGroup,
    activeGroupSnapshot,
    teamGroups,
    teamSnapshots,
    effectiveNow,
    data,
    turnsStore,
    turnsLoading,
    turnsError,
    teamUsage,
    teamEnabled,
    teamInFlight,
  ]);

  // Overview hides 'all' from its pinned pills
  const overviewPinnedRanges = useMemo(
    () => pinnedRanges.filter((presetKey) => presetKey !== 'all'),
    [pinnedRanges],
  );

  const handleOnboardingSubmit = async () => {
    if (!onImportBundle || onboardingBusy) return;
    const trimmed = onboardingUri.trim();
    if (!trimmed) {
      setOnboardingErr('请先粘贴 agteam:// 连接串。');
      return;
    }
    if (!trimmed.toLowerCase().startsWith('agteam://')) {
      setOnboardingErr('连接串必须以 agteam:// 开头。');
      return;
    }
    setOnboardingBusy(true);
    setOnboardingErr('');
    try {
      await onImportBundle(trimmed);
      setOnboardingUri('');
    } catch (err) {
      setOnboardingErr(err instanceof Error ? err.message : '导入失败，请检查连接串。');
    } finally {
      setOnboardingBusy(false);
    }
  };

  if (androidMode && !teamEnabled) {
    return (
      <div className="dash-card mx-auto max-w-lg space-y-4 border-blue-500/30 p-5 dark:border-sky-500/30">
        <div className="flex items-center gap-3">
          <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-blue-500/12 text-blue-600 dark:bg-sky-500/15 dark:text-sky-400">
            <Link2 className="h-5 w-5" />
          </div>
          <div className="min-w-0">
            <h2 className="text-base font-bold text-slate-900 dark:text-white">连接家庭组看板</h2>
            <p className="text-xs text-slate-500 dark:text-slate-400">
              粘贴桌面端导出的 <code className="font-mono-num">agteam://</code> 连接串，一键同步服务端地址与 CA 证书。
            </p>
          </div>
        </div>

        <textarea
          rows={3}
          value={onboardingUri}
          onChange={(e) => {
            setOnboardingUri(e.target.value);
            if (onboardingErr) setOnboardingErr('');
          }}
          placeholder="在此粘贴 agteam://... 连接串"
          aria-label="家庭组连接串"
          className="font-mono-num w-full rounded-xl border border-slate-200 bg-white px-3 py-2.5 text-xs text-slate-900 placeholder:text-slate-400 focus:border-blue-500 focus:outline-none focus:ring-2 focus:ring-blue-500/20 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-100"
        />

        {onboardingErr && (
          <p role="alert" className="text-xs font-medium text-rose-600 dark:text-rose-400">
            {onboardingErr}
          </p>
        )}

        <div className="flex flex-col gap-2.5 sm:flex-row">
          <button
            type="button"
            disabled={onboardingBusy || !onboardingUri.trim()}
            onClick={() => void handleOnboardingSubmit()}
            className="inline-flex flex-1 cursor-pointer items-center justify-center gap-1.5 rounded-xl bg-blue-600 px-4 py-2.5 text-xs font-semibold text-white shadow-xs transition-colors hover:bg-blue-700 disabled:cursor-not-allowed disabled:opacity-50"
          >
            <Link2 className="h-4 w-4" />
            {onboardingBusy ? '导入中…' : '一键导入并查看'}
          </button>

          {onGoToSettings && (
            <button
              type="button"
              onClick={onGoToSettings}
              className="inline-flex cursor-pointer items-center justify-center gap-1.5 rounded-xl border border-slate-200 bg-white px-4 py-2.5 text-xs font-semibold text-slate-700 transition-colors hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
            >
              <Settings className="h-4 w-4" />
              去设置手动填写
            </button>
          )}
        </div>

        <div className="flex items-start gap-2 rounded-xl bg-slate-100/80 px-3 py-2.5 text-[11px] text-slate-600 dark:bg-slate-800/60 dark:text-slate-300">
          <ShieldCheck className="mt-0.5 h-3.5 w-3.5 shrink-0 text-emerald-500" />
          <span>移动端严格只读：仅发送 GET /v1/usage 拉取家庭组汇总数据，不会上报本地记录或修改成员信息。</span>
        </div>
      </div>
    );
  }

  return (
    <div className="space-y-5">
      <QuotaCards
        quotas={data?.quotas}
        currency={currency}
        gbpRate={gbpRate}
        now={now}
        scope={scope}
        teamUsage={activeGroupSnapshot}
        activeGroup={activeViewedGroup}
        isPeeking={isPeeking}
        isAllGroups={isAllGroups}
      />

      <div className="dash-card p-4">
        <div className="flex flex-wrap items-center gap-3">
          {/* Time Range Picker + Pinned Pills */}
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
                if (preset === 'all') return;
                setRange(preset);
                setCustomDates({ start: startDate, end: endDate });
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
                if (isPinnedPreset(raw) && raw !== 'all') {
                  updatePinnedRanges((prev) => (prev.includes(raw) ? prev : [...prev, raw]));
                }
              }}
              className={`flex min-h-8 flex-wrap items-center gap-2 rounded-lg py-0 transition-all ${
                draggingPreset || dropActive
                  ? 'bg-blue-500/8 px-1.5 outline-1 outline-dashed outline-blue-500 dark:bg-sky-500/10 dark:outline-sky-400'
                  : ''
              }`}
              aria-label="收藏的时间范围快捷栏"
            >
              {overviewPinnedRanges.map((presetKey) => {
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

          {/* P0.1: Unified Scope & Family Group Switcher */}
          <div className="flex max-w-full flex-wrap items-center gap-2">
            <span className="text-xs font-medium text-slate-600 dark:text-slate-300">数据范围:</span>
            <div
              role="group"
              aria-label="数据范围"
              className="inline-flex h-8 max-w-full items-center overflow-x-auto rounded-lg border border-slate-200 bg-slate-100 p-0.5 dark:border-slate-700 dark:bg-slate-900"
            >
              {!androidMode && (
                <button
                  type="button"
                  aria-pressed={scope === 'personal'}
                  onClick={() => onScopeChange('personal')}
                  className={`inline-flex h-full cursor-pointer items-center rounded-md px-3 text-xs font-medium whitespace-nowrap transition-colors ${
                    scope === 'personal'
                      ? 'bg-white text-slate-900 shadow-xs dark:bg-slate-700 dark:text-white'
                      : 'text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
                  }`}
                >
                  个人
                </button>
              )}

              {teamGroups.length > 0 ? (
                <>
                  {teamGroups.map((g) => {
                    const isOwn = g.id === ownGroup;
                    const isActive = family && !isAllGroups && activeViewedGroup === g.id;
                    return (
                      <button
                        key={g.id}
                        type="button"
                        aria-pressed={isActive}
                        title={isOwn ? `${g.name}（我的上报归属组）` : `只读查看 ${g.name}（不改变上报归属）`}
                        onClick={() => {
                          onScopeChange('family');
                          onPeekGroupChange(isOwn ? '' : g.id);
                        }}
                        className={`inline-flex h-full cursor-pointer items-center gap-1 rounded-md px-3 text-xs font-medium whitespace-nowrap transition-colors ${
                          isActive
                            ? isOwn
                              ? 'bg-white text-slate-900 shadow-xs dark:bg-slate-700 dark:text-white'
                              : 'bg-amber-500/15 text-amber-800 shadow-xs dark:bg-amber-500/20 dark:text-amber-200'
                            : 'text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
                        }`}
                      >
                        {isOwn && <Home className="h-3 w-3 shrink-0" />}
                        <span>{g.name}</span>
                      </button>
                    );
                  })}

                  {teamGroups.length > 1 && (
                    <button
                      type="button"
                      aria-pressed={isAllGroups}
                      title="合并查看所有家庭组成员（不改变上报归属）"
                      onClick={() => {
                        onScopeChange('family');
                        onPeekGroupChange(TEAM_ALL_GROUPS_ID);
                      }}
                      className={`inline-flex h-full cursor-pointer items-center rounded-md px-3 text-xs font-medium whitespace-nowrap transition-colors ${
                        isAllGroups
                          ? 'bg-blue-500/15 text-blue-700 shadow-xs dark:bg-sky-500/20 dark:text-sky-200'
                          : 'text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
                      }`}
                    >
                      全部
                    </button>
                  )}
                </>
              ) : (
                <button
                  type="button"
                  aria-pressed={scope === 'family'}
                  onClick={() => onScopeChange('family')}
                  className={`inline-flex h-full cursor-pointer items-center rounded-md px-3 text-xs font-medium whitespace-nowrap transition-colors ${
                    scope === 'family'
                      ? 'bg-white text-slate-900 shadow-xs dark:bg-slate-700 dark:text-white'
                      : 'text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
                  }`}
                >
                  家庭组
                </button>
              )}
            </div>
          </div>

          {/* Granularity Toggle (P1.7: never disabled) */}
          <div className="ml-auto flex items-center gap-2">
            <span className="text-xs font-medium text-slate-600 dark:text-slate-300">粒度:</span>
            <div
              role="group"
              aria-label="粒度"
              className="inline-flex h-8 items-center rounded-lg border border-slate-200 bg-slate-100 p-0.5 dark:border-slate-700 dark:bg-slate-900"
            >
              {(
                [
                  { value: 'hour', label: '按小时' },
                  { value: 'day', label: '按天' },
                ] as const
              ).map((opt) => (
                <button
                  key={opt.value}
                  type="button"
                  aria-pressed={computed.effectiveGrain === opt.value}
                  onClick={() => setGrain(opt.value)}
                  className={`inline-flex h-full cursor-pointer items-center rounded-md px-3 text-xs font-medium whitespace-nowrap transition-colors ${
                    computed.effectiveGrain === opt.value
                      ? 'bg-white text-slate-900 shadow-xs dark:bg-slate-700 dark:text-white'
                      : 'text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
                  }`}
                >
                  {opt.label}
                </button>
              ))}
            </div>
          </div>
        </div>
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
              key={`model-dist-${scope}-${zoomGroupKey}`}
              modelStats={computed.models}
              groupStats={computed.groups}
              family={family}
              currency={currency}
              gbpRate={gbpRate}
            />
            <TokenUsageTrend
              key={`token-trend-${scope}-${zoomGroupKey}`}
              trendData={computed.buckets}
              dark={dark}
              family={family}
              currency={currency}
              gbpRate={gbpRate}
              zoomRange={zoomRange}
              onZoomChange={setZoomRange}
            />
          </div>
          <WorkspaceUsageTrend
            key={`workspace-trend-${scope}-${zoomGroupKey}`}
            buckets={computed.buckets}
            groups={computed.groups}
            family={family}
            status={computed.status}
            dark={dark}
            currency={currency}
            gbpRate={gbpRate}
            canEditProfile={Boolean(onOpenProfile && teamUsage && !isPeeking)}
            onEditProfile={onOpenProfile}
            zoomRange={zoomRange}
            onZoomChange={setZoomRange}
          />
        </div>
      )}
    </div>
  );
}

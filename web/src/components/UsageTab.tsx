import { Fragment, useMemo, useState } from 'react';
import { ArrowUpDown, CheckCircle2, ChevronRight, Copy, GitBranch, List, Network, ShieldAlert } from 'lucide-react';
import type {
  CallRow,
  CurrencyMode,
  TelemetryConversation,
  TelemetryData,
  UsageSubTab,
} from '../types/telemetry';
import {
  sortCallRows,
  type CallSortField,
  type CallSortState,
  type UsageFilterValues,
  type UsageSummaryResult,
} from '../lib/usage';
import { formatMoneyFixed, formatNumber } from '../lib/format';
import { isOneOf, PREF_PREFIX, usePersistedState } from '../lib/storage';
import { UsageTimeBar } from './UsageTimeBar';
import { UsageFilterBar } from './UsageFilterBar';
import { UsageKpiCards } from './UsageKpiCards';
import { UsageDonutPair, type DonutPanelSpec } from './UsageDonutPair';
import { UsageCallsTable } from './UsageCallsTable';

interface UsageTabProps {
  data: TelemetryData | null;
  filters: UsageFilterValues;
  subTab: UsageSubTab;
  onSubTabChange: (tab: UsageSubTab) => void;
  workspaceOptions: string[];
  modelOptions: string[];
  filteredRows: CallRow[];
  summary: UsageSummaryResult;
  windowLabelText: string;
  unavailable?: string;
  currency: CurrencyMode;
  gbpRate: number;
  onFilterChange: (patch: Partial<UsageFilterValues>) => void;
  onFilterReset: () => void;
  onExportCsv: (rows: CallRow[]) => void;
  onInspectSession: (convo: TelemetryConversation) => void;
  onInspectById: (sessionId: string) => void;
}

type SortKey = 'title' | 'workspace' | 'turns' | 'input' | 'cache' | 'cost';

const VALID_SORT_KEYS = ['title', 'workspace', 'turns', 'input', 'cache', 'cost'] as const;
const isViewMode = isOneOf(['tree', 'flat'] as const);
const isSessionSort = (v: unknown): v is { key: SortKey; asc: boolean } =>
  typeof v === 'object' &&
  v !== null &&
  (VALID_SORT_KEYS as readonly string[]).includes(String((v as { key?: unknown }).key)) &&
  typeof (v as { asc?: unknown }).asc === 'boolean';

const isCallSortState = (v: unknown): v is CallSortState =>
  typeof v === 'object' &&
  v !== null &&
  ((v as { field?: unknown }).field === 'time' || (v as { field?: unknown }).field === 'model') &&
  ((v as { order?: unknown }).order === 'asc' || (v as { order?: unknown }).order === 'desc');

const PAGE_SIZE = 20;

export function UsageTab({
  data,
  filters,
  subTab,
  onSubTabChange,
  workspaceOptions,
  modelOptions,
  filteredRows,
  summary,
  windowLabelText,
  unavailable,
  currency,
  gbpRate,
  onFilterChange,
  onFilterReset,
  onExportCsv,
  onInspectSession,
  onInspectById,
}: UsageTabProps) {
  const [viewMode, setViewMode] = usePersistedState<'tree' | 'flat'>(
    `${PREF_PREFIX}sessions_view`,
    'tree',
    isViewMode,
  );
  const [sortState, setSortState] = usePersistedState<{ key: SortKey; asc: boolean }>(
    `${PREF_PREFIX}sessions_sort`,
    { key: 'cost', asc: false },
    isSessionSort,
  );
  const [callsSort, setCallsSort] = usePersistedState<CallSortState>(
    `${PREF_PREFIX}calls_sort_v2`,
    { field: 'time', order: 'desc' },
    isCallSortState,
  );
  const sortKey = sortState.key;
  const sortAsc = sortState.asc;
  const [page, setPage] = useState(0);
  const [expandedIds, setExpandedIds] = useState<Set<string>>(() => new Set());
  const [copiedId, setCopiedId] = useState<string | null>(null);

  const toggleCallsSort = (field: CallSortField) => {
    setCallsSort((prev) =>
      prev.field === field
        ? { field, order: prev.order === 'asc' ? 'desc' : 'asc' }
        : { field, order: field === 'model' ? 'asc' : 'desc' },
    );
  };

  const sortedCallRows = useMemo(() => sortCallRows(filteredRows, callsSort), [filteredRows, callsSort]);

  const toggleSort = (key: SortKey) => {
    setSortState((prev) => (prev.key === key ? { key, asc: !prev.asc } : { key, asc: false }));
    setPage(0);
  };

  const toggleExpand = (id: string) => {
    setExpandedIds((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  const { rootList, childrenByParent } = useMemo(() => {
    const all = summary.scopedConversations;
    const byId = new Map(all.map((c) => [String(c.convo_id), c]));
    const childrenMap = new Map<string, TelemetryConversation[]>();
    const childIdSet = new Set<string>();

    for (const c of all) {
      const pid = String(c.parent_convo_id || c.parent_id || '').trim();
      if (pid && pid !== c.convo_id && byId.has(pid)) {
        const arr = childrenMap.get(pid) || [];
        arr.push(c);
        childrenMap.set(pid, arr);
        childIdSet.add(String(c.convo_id));
      }
    }

    const base = viewMode === 'tree' ? all.filter((c) => !childIdSet.has(String(c.convo_id))) : all;

    const sorted = [...base].sort((a, b) => {
      const dir = sortAsc ? 1 : -1;
      switch (sortKey) {
        case 'title':
          return dir * (a.title || '').localeCompare(b.title || '', 'zh-CN');
        case 'workspace':
          return dir * (a.workspace || '').localeCompare(b.workspace || '', 'zh-CN');
        case 'turns':
          return dir * ((a.turn_count ?? 0) - (b.turn_count ?? 0));
        case 'input': {
          const aIn =
            viewMode === 'tree' ? a.tree_total_input_tokens ?? a.total_input_tokens ?? 0 : a.total_input_tokens ?? 0;
          const bIn =
            viewMode === 'tree' ? b.tree_total_input_tokens ?? b.total_input_tokens ?? 0 : b.total_input_tokens ?? 0;
          return dir * (aIn - bIn);
        }
        case 'cache':
          return dir * ((a.cache_hit_ratio_pct ?? 0) - (b.cache_hit_ratio_pct ?? 0));
        case 'cost':
        default: {
          const aCost =
            viewMode === 'tree' ? a.tree_total_cost_usd ?? a.estimated_cost_usd ?? -1 : a.estimated_cost_usd ?? -1;
          const bCost =
            viewMode === 'tree' ? b.tree_total_cost_usd ?? b.estimated_cost_usd ?? -1 : b.estimated_cost_usd ?? -1;
          return dir * (aCost - bCost);
        }
      }
    });

    return { rootList: sorted, childrenByParent: childrenMap };
  }, [summary.scopedConversations, viewMode, sortKey, sortAsc]);

  const totalPages = Math.max(1, Math.ceil(rootList.length / PAGE_SIZE));
  const safePage = Math.min(page, totalPages - 1);
  const pageItems = rootList.slice(safePage * PAGE_SIZE, (safePage + 1) * PAGE_SIZE);

  // Dynamically switch donut pair based on active sub-tab
  const donutPanels: DonutPanelSpec[] = useMemo(() => {
    if (subTab === 'diagnostics') {
      return [
        {
          id: 'cache-composition',
          title: '输入缓存构成',
          itemLabel: '构成',
          items: unavailable
            ? []
            : [
                {
                  key: 'hit',
                  label: '缓存命中',
                  tokens: summary.totals.cached,
                  calls: null,
                  cost_usd: null,
                  actual_cost_usd: null,
                  color: '#10b981',
                  breakdown: [],
                },
                {
                  key: 'normal',
                  label: '正常未缓存',
                  tokens: Math.max(0, summary.totals.uncached - summary.waste),
                  calls: null,
                  cost_usd: null,
                  actual_cost_usd: null,
                  color: '#3b82f6',
                  breakdown: [],
                },
                {
                  key: 'replay',
                  label: '切换重复未缓存',
                  tokens: summary.waste,
                  calls: null,
                  cost_usd: null,
                  actual_cost_usd: null,
                  color: '#f59e0b',
                  breakdown: [],
                },
              ],
          emptyText: unavailable,
          metricToggle: false,
          showCalls: false,
          showCost: false,
        },
        {
          id: 'cache-paths',
          title: '缓存失效来源',
          itemLabel: '切换路径',
          items: unavailable ? [] : summary.paths,
          emptyText: unavailable || '暂无缓存失效记录',
        },
      ];
    }
    if (subTab === 'sessions') {
      return [
        {
          id: 'usage-kinds',
          title: '主会话 vs 子代理',
          itemLabel: '层级',
          items: unavailable ? [] : summary.kinds,
          emptyText: unavailable,
        },
        {
          id: 'usage-sessions',
          title: '会话消耗分布',
          itemLabel: '会话',
          items: unavailable ? [] : summary.sessions,
          emptyText: unavailable,
        },
      ];
    }
    return [
      {
        id: 'usage-models',
        title: '模型分布',
        itemLabel: '模型',
        items: unavailable ? [] : summary.models,
        emptyText: unavailable,
      },
      {
        id: 'usage-workspaces',
        title: '工作区分布',
        itemLabel: '工作区',
        items: unavailable ? [] : summary.workspaces,
        emptyText: unavailable,
      },
    ];
  }, [subTab, summary, unavailable]);

  const copyHandover = (convo: TelemetryConversation) => {
    const text = `我正在为工作区 ${convo.workspace_name || convo.workspace || '未知工作区'} 开启新会话。\n分支为 ${convo.git_branch || convo.branch || 'main'}。\n上一会话的任务是「${convo.title || '未命名会话'}」。\n请查看当前工作区状态，并提出下一步建议。`;
    navigator.clipboard?.writeText(text).then(() => {
      setCopiedId(convo.convo_id);
      setTimeout(() => setCopiedId((id) => (id === convo.convo_id ? null : id)), 2000);
    });
  };

  const degradedList = useMemo(() => {
    return summary.scopedConversations
      .filter((c) => (c.peak_prompt_depth ?? 0) >= 160_000)
      .sort((a, b) => (b.peak_prompt_depth ?? 0) - (a.peak_prompt_depth ?? 0));
  }, [summary.scopedConversations]);

  return (
    <div className="space-y-5">
      <UsageTimeBar
        startDate={filters.startDate}
        endDate={filters.endDate}
        preset={filters.range}
        onRangeChange={({ startDate, endDate, preset }) => {
          setPage(0);
          onFilterChange({ range: preset, startDate, endDate });
        }}
      />

      <UsageKpiCards
        summary={summary}
        windowLabelText={windowLabelText}
        unavailable={unavailable}
        currency={currency}
        gbpRate={gbpRate}
        onDiagnosticsClick={() => onSubTabChange('diagnostics')}
      />

      <UsageDonutPair panels={donutPanels} currency={currency} gbpRate={gbpRate} />

      <UsageFilterBar
        filters={filters}
        workspaceOptions={workspaceOptions}
        modelOptions={modelOptions}
        exportDisabled={!filteredRows.length}
        onChange={(patch) => {
          setPage(0);
          onFilterChange(patch);
        }}
        onReset={() => {
          setPage(0);
          onFilterReset();
        }}
        onExportCsv={() => onExportCsv(sortedCallRows)}
      />

      {/* Pill Sub-Tabs */}
      <div className="flex flex-wrap items-center gap-2" role="tablist" aria-label="使用记录子视图">
        {(
          [
            { id: 'calls', label: '调用明细', badge: filteredRows.length },
            { id: 'sessions', label: '会话与子代理', badge: undefined },
            { id: 'diagnostics', label: '缓存与异常诊断', badge: summary.incidents.length },
          ] as const
        ).map((tab) => {
          const active = subTab === tab.id;
          return (
            <button
              key={tab.id}
              type="button"
              role="tab"
              aria-selected={active}
              onClick={() => onSubTabChange(tab.id)}
              className={`inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-full border px-3.5 text-xs font-semibold transition-colors ${
                active
                  ? 'border-blue-600 bg-blue-600 text-white shadow-2xs dark:border-sky-500 dark:bg-sky-500/25 dark:text-sky-200'
                  : 'border-slate-200 bg-white text-slate-600 hover:border-slate-300 hover:text-slate-900 dark:border-slate-700 dark:bg-slate-800/80 dark:text-slate-300 dark:hover:text-white'
              }`}
            >
              <span>{tab.label}</span>
              {tab.badge !== undefined && (
                <span
                  className={`font-mono-num rounded-full px-1.5 py-0.2 text-[11px] ${
                    active
                      ? 'bg-white/20 text-white dark:bg-sky-400/20 dark:text-sky-100'
                      : 'bg-slate-100 text-slate-600 dark:bg-slate-700 dark:text-slate-300'
                  }`}
                >
                  {formatNumber(tab.badge)}
                </span>
              )}
            </button>
          );
        })}
      </div>

      {subTab === 'calls' && (
        <UsageCallsTable
          rows={sortedCallRows}
          sortState={callsSort}
          onToggleSort={toggleCallsSort}
          unavailable={unavailable}
          currency={currency}
          gbpRate={gbpRate}
          onSessionClick={onInspectById}
        />
      )}

      {subTab === 'sessions' && (
        <div className="dash-card overflow-hidden">
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-200 px-4 py-3 dark:border-slate-800">
            <div>
              <h3 className="text-sm font-semibold text-slate-900 dark:text-white">会话与子代理</h3>
              <p className="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
                点击表头排序，点击任意会话打开逐轮明细抽屉。
              </p>
            </div>
            <div className="flex items-center gap-3">
              <div className="inline-flex rounded-lg border border-slate-200 bg-slate-100 p-0.5 dark:border-slate-700 dark:bg-slate-900">
                <button
                  type="button"
                  onClick={() => {
                    setViewMode('tree');
                    setPage(0);
                  }}
                  className={`inline-flex cursor-pointer items-center gap-1 rounded-md px-2.5 py-1 text-xs font-medium ${
                    viewMode === 'tree'
                      ? 'bg-white text-slate-900 shadow-xs dark:bg-slate-700 dark:text-white'
                      : 'text-slate-500 dark:text-slate-400'
                  }`}
                >
                  <Network className="h-3.5 w-3.5" />
                  树形
                </button>
                <button
                  type="button"
                  onClick={() => {
                    setViewMode('flat');
                    setPage(0);
                  }}
                  className={`inline-flex cursor-pointer items-center gap-1 rounded-md px-2.5 py-1 text-xs font-medium ${
                    viewMode === 'flat'
                      ? 'bg-white text-slate-900 shadow-xs dark:bg-slate-700 dark:text-white'
                      : 'text-slate-500 dark:text-slate-400'
                  }`}
                >
                  <List className="h-3.5 w-3.5" />
                  平铺
                </button>
              </div>
              <span className="text-xs font-medium text-slate-500 dark:text-slate-400">
                共 {rootList.length} 条会话
              </span>
            </div>
          </div>

          <div className="overflow-x-auto">
            <table className="w-full min-w-[680px] text-left text-xs">
              <thead>
                <tr className="border-b border-slate-200 bg-slate-50/70 text-[11px] font-semibold text-slate-500 dark:border-slate-800 dark:bg-slate-900/50 dark:text-slate-400">
                  {(
                    [
                      { key: 'title', label: '会话标题', align: 'left' },
                      { key: 'workspace', label: '工作区', align: 'left' },
                      { key: 'turns', label: '轮次', align: 'right' },
                      { key: 'input', label: '总输入', align: 'right' },
                      { key: 'cache', label: '缓存命中率', align: 'right' },
                      { key: 'cost', label: '等效 API 费用', align: 'right' },
                    ] as const
                  ).map((col) => (
                    <th
                      key={col.key}
                      onClick={() => toggleSort(col.key)}
                      className={`cursor-pointer select-none whitespace-nowrap px-3 py-2.5 hover:text-slate-900 xl:px-4 dark:hover:text-white ${
                        col.align === 'right' ? 'text-right' : 'text-left'
                      }`}
                    >
                      <span className="inline-flex items-center gap-1">
                        {col.label}
                        <ArrowUpDown className="h-3 w-3 shrink-0 opacity-50" />
                      </span>
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-100 dark:divide-slate-800/70">
                {pageItems.length === 0 ? (
                  <tr>
                    <td colSpan={6} className="px-4 py-10 text-center text-sm text-slate-500 dark:text-slate-400">
                      {unavailable || '没有符合筛选条件的会话。'}
                    </td>
                  </tr>
                ) : (
                  pageItems.map((c) => {
                    const children = viewMode === 'tree' ? childrenByParent.get(String(c.convo_id)) || [] : [];
                    const hasChildren = children.length > 0;
                    const isExpanded = expandedIds.has(c.convo_id);
                    const displayInput = hasChildren
                      ? c.tree_total_input_tokens ?? c.total_input_tokens ?? 0
                      : c.total_input_tokens ?? 0;
                    const displayCost = hasChildren
                      ? c.tree_total_cost_usd ?? c.estimated_cost_usd
                      : c.estimated_cost_usd;

                    return (
                      <Fragment key={c.convo_id}>
                        <tr
                          onClick={() => onInspectSession(c)}
                          className="cursor-pointer transition-colors hover:bg-slate-50 dark:hover:bg-slate-800/50"
                        >
                          <td className="max-w-[240px] px-3 py-3 xl:max-w-[340px] xl:px-4">
                            <div className="flex items-start gap-2">
                              {viewMode === 'tree' && (
                                <button
                                  type="button"
                                  disabled={!hasChildren}
                                  onClick={(e) => {
                                    e.stopPropagation();
                                    if (hasChildren) toggleExpand(c.convo_id);
                                  }}
                                  className={`mt-0.5 flex h-5 w-5 shrink-0 items-center justify-center rounded ${
                                    hasChildren
                                      ? 'cursor-pointer text-slate-500 hover:bg-slate-200 dark:hover:bg-slate-700'
                                      : 'opacity-0'
                                  }`}
                                >
                                  <ChevronRight
                                    className={`h-3.5 w-3.5 transition-transform ${isExpanded ? 'rotate-90' : ''}`}
                                  />
                                </button>
                              )}
                              <div className="min-w-0">
                                <div className="truncate font-semibold text-slate-900 dark:text-slate-100">
                                  {c.title || '未命名会话'}
                                </div>
                                <div className="font-mono-num truncate text-[11px] text-slate-400">
                                  {c.convo_id}
                                </div>
                                <div className="mt-1 flex flex-wrap items-center gap-1.5">
                                  {c.is_subagent ? (
                                    <span className="rounded-md bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-semibold text-amber-700 dark:text-amber-300">
                                      子代理：{c.subagent_role || c.subagent_type || '执行代理'}
                                    </span>
                                  ) : (
                                    <span className="rounded-md bg-slate-100 px-1.5 py-0.5 text-[10px] font-medium text-slate-600 dark:bg-slate-800 dark:text-slate-300">
                                      主会话
                                    </span>
                                  )}
                                  {hasChildren && (
                                    <span className="rounded-md bg-blue-500/15 px-1.5 py-0.5 text-[10px] font-semibold text-blue-700 dark:text-blue-300">
                                      {children.length} 个子代理
                                    </span>
                                  )}
                                </div>
                              </div>
                            </div>
                          </td>
                          <td className="whitespace-nowrap px-3 py-3 xl:px-4">
                            <span
                              title={c.workspace || '未知工作区'}
                              className="inline-block max-w-[140px] truncate rounded-md bg-blue-500/10 px-2 py-0.5 align-middle text-[11px] font-medium text-blue-700 xl:max-w-[200px] dark:bg-blue-500/20 dark:text-blue-300"
                            >
                              {c.workspace || '未知工作区'}
                            </span>
                          </td>
                          <td className="font-mono-num whitespace-nowrap px-3 py-3 text-right text-slate-700 xl:px-4 dark:text-slate-300">
                            {formatNumber(c.turn_count)}
                          </td>
                          <td className="font-mono-num whitespace-nowrap px-3 py-3 text-right xl:px-4">
                            <div className="font-semibold text-slate-900 dark:text-slate-100">
                              {formatNumber(displayInput)}
                            </div>
                            <div className="text-[11px] text-slate-400">
                              {formatNumber(c.cached_tokens)} 已缓存
                            </div>
                          </td>
                          <td className="font-mono-num whitespace-nowrap px-3 py-3 text-right font-semibold text-emerald-600 xl:px-4 dark:text-emerald-400">
                            {(c.cache_hit_ratio_pct ?? 0).toFixed(1)}%
                          </td>
                          <td className="font-mono-num whitespace-nowrap px-3 py-3 text-right font-semibold text-emerald-600 xl:px-4 dark:text-emerald-400">
                            {formatMoneyFixed(displayCost, currency, gbpRate, 2)}
                          </td>
                        </tr>
                        {isExpanded &&
                          children.map((ch) => (
                            <tr
                              key={ch.convo_id}
                              onClick={() => onInspectSession(ch)}
                              className="cursor-pointer bg-slate-50/70 transition-colors hover:bg-slate-100/80 dark:bg-slate-900/50 dark:hover:bg-slate-800/60"
                            >
                              <td className="max-w-[240px] py-2.5 pr-3 pl-10 xl:max-w-[340px] xl:pr-4 xl:pl-12">
                                <div className="flex items-start gap-2">
                                  <span className="text-slate-400">↳</span>
                                  <div className="min-w-0">
                                    <div className="flex items-center gap-1.5">
                                      <span className="truncate font-medium text-slate-800 dark:text-slate-200">
                                        {ch.title || '子代理'}
                                      </span>
                                      <span className="rounded-md bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-semibold text-amber-700 dark:text-amber-300">
                                        {ch.subagent_role || ch.subagent_type || '子代理'}
                                      </span>
                                    </div>
                                    <div className="font-mono-num truncate text-[11px] text-slate-400">
                                      {ch.convo_id}
                                    </div>
                                  </div>
                                </div>
                              </td>
                              <td className="whitespace-nowrap px-3 py-2.5 text-slate-500 xl:px-4 dark:text-slate-400">
                                <span
                                  title={ch.workspace || c.workspace || '未知工作区'}
                                  className="inline-block max-w-[140px] truncate align-middle xl:max-w-[200px]"
                                >
                                  {ch.workspace || c.workspace || '未知工作区'}
                                </span>
                              </td>
                              <td className="font-mono-num whitespace-nowrap px-3 py-2.5 text-right text-slate-600 xl:px-4 dark:text-slate-400">
                                {formatNumber(ch.turn_count)}
                              </td>
                              <td className="font-mono-num whitespace-nowrap px-3 py-2.5 text-right text-slate-700 xl:px-4 dark:text-slate-300">
                                {formatNumber(ch.total_input_tokens)}
                              </td>
                              <td className="font-mono-num whitespace-nowrap px-3 py-2.5 text-right font-medium text-emerald-600 xl:px-4 dark:text-emerald-400">
                                {(ch.cache_hit_ratio_pct ?? 0).toFixed(1)}%
                              </td>
                              <td className="font-mono-num whitespace-nowrap px-3 py-2.5 text-right font-medium text-emerald-600 xl:px-4 dark:text-emerald-400">
                                {formatMoneyFixed(ch.estimated_cost_usd, currency, gbpRate, 2)}
                              </td>
                            </tr>
                          ))}
                      </Fragment>
                    );
                  })
                )}
              </tbody>
            </table>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-3 border-t border-slate-200 px-4 py-3 text-xs text-slate-500 dark:border-slate-800 dark:text-slate-400">
            <span>
              第 {safePage + 1} / {totalPages} 页（共 {rootList.length} 条会话）
            </span>
            <div className="flex items-center gap-2">
              <button
                type="button"
                disabled={safePage === 0}
                onClick={() => setPage((p) => Math.max(0, p - 1))}
                className="cursor-pointer rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 disabled:cursor-not-allowed disabled:opacity-45 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200"
              >
                ← 上一页
              </button>
              <button
                type="button"
                disabled={safePage + 1 >= totalPages}
                onClick={() => setPage((p) => Math.min(totalPages - 1, p + 1))}
                className="cursor-pointer rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 disabled:cursor-not-allowed disabled:opacity-45 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200"
              >
                下一页 →
              </button>
            </div>
          </div>
        </div>
      )}

      {subTab === 'diagnostics' && (
        <div className="space-y-4">
          {summary.incidents.length === 0 ? (
            <div className="dash-card flex items-start gap-3 border-l-4 border-l-emerald-500 p-4">
              <CheckCircle2 className="mt-0.5 h-5 w-5 shrink-0 text-emerald-500" />
              <div>
                <div className="text-sm font-semibold text-slate-900 dark:text-white">
                  当前范围内没有模型切换导致的 KV 缓存失效
                </div>
                <p className="mt-1 text-xs leading-relaxed text-slate-500 dark:text-slate-400">
                  长会话中，Plan/Execute 双模型或手动切换模型、思考档位会导致 KV 缓存失效，重复处理的输入按未缓存全价折算。建议长会话尽早执行 /compact 或新开会话。
                </p>
              </div>
            </div>
          ) : (
            <div className="dash-card border-l-4 border-l-amber-500 p-4">
              <div className="flex flex-wrap items-center gap-2">
                <ShieldAlert className="h-5 w-5 text-amber-500" />
                <h3 className="text-sm font-bold text-slate-900 dark:text-white">模型切换与 KV 缓存失效</h3>
                <span className="rounded-full bg-amber-500/15 px-2.5 py-0.5 text-xs font-semibold text-amber-700 dark:text-amber-300">
                  检测到 {summary.incidents.length} 次失效
                </span>
              </div>
              <p className="mt-2 text-xs text-slate-600 dark:text-slate-300">
                共重复处理 <strong>{formatNumber(summary.waste)}</strong> 个未缓存 Token（订阅实际损耗{' '}
                <strong>{formatMoneyFixed(summary.actualWasteCost ?? summary.wasteCost, currency, gbpRate, 2)}</strong>）。
              </p>

              <div className="mt-3 space-y-2">
                {summary.incidents.map((inc, i) => {
                  const targetConvo = summary.scopedConversations.find((c) => c.convo_id === inc.convo_id);
                  return (
                    <div
                      key={`${inc.convo_id}-${inc.step_idx ?? i}`}
                      className="dash-card-subtle flex flex-wrap items-center justify-between gap-2 px-3.5 py-2.5"
                    >
                      <div>
                        <div className="flex flex-wrap items-center gap-2 text-xs font-semibold text-slate-900 dark:text-slate-100">
                          <span>{inc.title || '未命名会话'}</span>
                          <span className="rounded bg-amber-500/15 px-1.5 py-0.5 text-[11px] text-amber-700 dark:text-amber-300">
                            {inc.from_model || '切换前'} ➔ {inc.to_model || '切换后'}
                          </span>
                        </div>
                        <div className="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
                          {inc.workspace_name ? `${inc.workspace_name} · ` : ''}第 {inc.step_idx ?? '—'} 轮 · 额外处理{' '}
                          <strong className="font-mono-num">{formatNumber(inc.wasted_tokens)}</strong> Token（
                          {formatMoneyFixed(inc.wasted_cost_usd, currency, gbpRate, 2)}）
                        </div>
                      </div>
                      {targetConvo && (
                        <button
                          type="button"
                          onClick={() => onInspectSession(targetConvo)}
                          className="cursor-pointer rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200"
                        >
                          查看会话 →
                        </button>
                      )}
                    </div>
                  );
                })}
              </div>
            </div>
          )}

          {(degradedList.length > 0 || data?.current_session) && (
            <div className="dash-card p-4">
              <div className="flex items-center gap-2">
                <GitBranch className="h-4 w-4 text-slate-500" />
                <h3 className="text-sm font-semibold text-slate-900 dark:text-white">
                  上下文深度检查（{degradedList.length} 条高深度会话）
                </h3>
              </div>
              {degradedList.length === 0 ? (
                <p className="mt-2 text-xs text-slate-500 dark:text-slate-400">
                  当前筛选范围内没有接近或超过上下文截断阈值（160K+ Token）的会话。
                </p>
              ) : (
                <div className="mt-3 space-y-2">
                  {degradedList.map((s) => (
                    <div
                      key={s.convo_id}
                      className="dash-card-subtle flex flex-wrap items-center justify-between gap-2 px-3.5 py-2.5"
                    >
                      <div className="min-w-0">
                        <div className="truncate text-xs font-semibold text-slate-900 dark:text-slate-100">
                          {s.title || '未命名会话'}
                        </div>
                        <div className="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
                          {s.workspace || '未知工作区'} · 分支 {s.git_branch || s.branch || 'main'}
                        </div>
                      </div>
                      <div className="flex items-center gap-3">
                        <span className="font-mono-num text-xs font-bold text-amber-600 dark:text-amber-400">
                          {formatNumber(s.peak_prompt_depth)} Token
                        </span>
                        <button
                          type="button"
                          onClick={() => copyHandover(s)}
                          className="inline-flex cursor-pointer items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200"
                        >
                          <Copy className="h-3 w-3" />
                          {copiedId === s.convo_id ? '已复制' : '交接摘要'}
                        </button>
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </div>
          )}
        </div>
      )}
    </div>
  );
}

import { Download, RotateCcw, Search } from 'lucide-react';
import type { HierarchyFilter, UsageRangePreset } from '../types/telemetry';
import type { UsageFilterValues } from '../lib/usage';

interface UsageFilterBarProps {
  filters: UsageFilterValues;
  workspaceOptions: string[];
  modelOptions: string[];
  rangeHint?: string;
  exportDisabled?: boolean;
  onChange: (patch: Partial<UsageFilterValues>) => void;
  onReset: () => void;
  onExportCsv?: () => void;
}

const RANGE_OPTIONS: { value: UsageRangePreset; label: string }[] = [
  { value: 'all', label: '全部时间' },
  { value: 'cycle', label: '本周期' },
  { value: '24h', label: '近 24 小时' },
  { value: 'today', label: '今天' },
  { value: '7d', label: '近 7 天' },
  { value: 'custom', label: '自定义…' },
];

const HIERARCHY_OPTIONS: { value: HierarchyFilter; label: string }[] = [
  { value: 'all', label: '全部（含子代理）' },
  { value: 'main_only', label: '仅主会话' },
  { value: 'subagents_only', label: '仅子代理' },
];

export function UsageFilterBar({
  filters,
  workspaceOptions,
  modelOptions,
  rangeHint,
  exportDisabled,
  onChange,
  onReset,
  onExportCsv,
}: UsageFilterBarProps) {
  const selectCls =
    'h-9 w-full rounded-lg border border-slate-200 bg-white px-2.5 text-xs text-slate-900 shadow-2xs focus:border-blue-500 focus:outline-none focus:ring-2 focus:ring-blue-500/20 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-100';

  return (
    <div className="dash-card p-4">
      <div className="flex flex-wrap items-end gap-3">
        <div className="w-36">
          <label className="mb-1 block text-xs font-medium text-slate-500 dark:text-slate-400">时间范围</label>
          <select
            aria-label="时间范围"
            value={filters.range}
            onChange={(e) => onChange({ range: e.target.value as UsageRangePreset })}
            className={selectCls}
          >
            {RANGE_OPTIONS.map((opt) => (
              <option key={opt.value} value={opt.value}>
                {opt.label}
              </option>
            ))}
          </select>
        </div>

        {filters.range === 'custom' && (
          <div className="flex items-end gap-1.5">
            <div>
              <label className="mb-1 block text-xs font-medium text-slate-500 dark:text-slate-400">开始日期</label>
              <input
                type="date"
                aria-label="开始日期"
                value={filters.startDate}
                onChange={(e) => onChange({ startDate: e.target.value })}
                className="h-9 rounded-lg border border-slate-200 bg-white px-2 text-xs text-slate-900 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-100"
              />
            </div>
            <span className="pb-2 text-xs text-slate-400">~</span>
            <div>
              <label className="mb-1 block text-xs font-medium text-slate-500 dark:text-slate-400">结束日期</label>
              <input
                type="date"
                aria-label="结束日期"
                value={filters.endDate}
                onChange={(e) => onChange({ endDate: e.target.value })}
                className="h-9 rounded-lg border border-slate-200 bg-white px-2 text-xs text-slate-900 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-100"
              />
            </div>
          </div>
        )}

        <div className="w-44">
          <label className="mb-1 block text-xs font-medium text-slate-500 dark:text-slate-400">工作区</label>
          <select
            aria-label="工作区"
            value={filters.workspace}
            onChange={(e) => onChange({ workspace: e.target.value })}
            className={selectCls}
          >
            <option value="all">全部工作区</option>
            {workspaceOptions.map((ws) => (
              <option key={ws} value={ws}>
                {ws}
              </option>
            ))}
          </select>
        </div>

        <div className="w-48">
          <label className="mb-1 block text-xs font-medium text-slate-500 dark:text-slate-400">模型</label>
          <select
            aria-label="模型"
            value={filters.model}
            onChange={(e) => onChange({ model: e.target.value })}
            className={selectCls}
          >
            <option value="all">全部模型</option>
            {modelOptions.map((m) => (
              <option key={m} value={m}>
                {m}
              </option>
            ))}
          </select>
        </div>

        <div className="w-36">
          <label className="mb-1 block text-xs font-medium text-slate-500 dark:text-slate-400">会话层级</label>
          <select
            aria-label="会话层级"
            value={filters.hierarchy}
            onChange={(e) => onChange({ hierarchy: e.target.value as HierarchyFilter })}
            className={selectCls}
          >
            {HIERARCHY_OPTIONS.map((opt) => (
              <option key={opt.value} value={opt.value}>
                {opt.label}
              </option>
            ))}
          </select>
        </div>

        <div className="min-w-[180px] flex-1">
          <label className="mb-1 block text-xs font-medium text-slate-500 dark:text-slate-400">搜索</label>
          <div className="relative">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
            <input
              type="text"
              value={filters.search}
              onChange={(e) => onChange({ search: e.target.value })}
              placeholder="搜索标题、ID、工作区或模型…"
              className="h-9 w-full rounded-lg border border-slate-200 bg-white pr-3 pl-8 text-xs text-slate-900 placeholder:text-slate-400 focus:border-blue-500 focus:outline-none focus:ring-2 focus:ring-blue-500/20 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-100"
            />
          </div>
        </div>

        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={onReset}
            className="inline-flex h-9 cursor-pointer items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
          >
            <RotateCcw className="h-3.5 w-3.5" />
            重置
          </button>
          {onExportCsv && (
            <button
              type="button"
              disabled={exportDisabled}
              onClick={onExportCsv}
              className="inline-flex h-9 cursor-pointer items-center gap-1.5 rounded-lg bg-emerald-600 px-3 text-xs font-semibold text-white transition-colors hover:bg-emerald-700 disabled:cursor-not-allowed disabled:opacity-45"
            >
              <Download className="h-3.5 w-3.5" />
              导出 CSV
            </button>
          )}
        </div>
      </div>

      {rangeHint && (
        <p className="mt-2.5 text-xs text-slate-500 dark:text-slate-400">{rangeHint}</p>
      )}
    </div>
  );
}

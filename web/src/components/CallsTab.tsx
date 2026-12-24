import { useMemo, useState } from 'react';
import { ArrowUpDown, Database } from 'lucide-react';
import type { CallRow, CurrencyMode } from '../types/telemetry';
import type { UsageFilterValues } from '../lib/usage';
import {
  formatDurationCompact,
  formatFullTimestamp,
  formatMoneyFixed,
  formatNumber,
  formatTokens,
  formatTps,
} from '../lib/format';
import { PREF_PREFIX, usePersistedState } from '../lib/storage';
import { UsageFilterBar } from './UsageFilterBar';

interface CallsTabProps {
  filters: UsageFilterValues;
  workspaceOptions: string[];
  modelOptions: string[];
  rows: CallRow[];
  windowLabelText: string;
  unavailable?: string;
  currency: CurrencyMode;
  gbpRate: number;
  onFilterChange: (patch: Partial<UsageFilterValues>) => void;
  onFilterReset: () => void;
  onExportCsv: () => void;
  onSessionClick: (sessionId: string) => void;
}

type CallSortKey = 'time' | 'workspace' | 'model' | 'input' | 'cached' | 'cachePct' | 'output' | 'latency' | 'cost';

const VALID_CALL_SORT_KEYS = [
  'time',
  'workspace',
  'model',
  'input',
  'cached',
  'cachePct',
  'output',
  'latency',
  'cost',
] as const;

const isCallSort = (v: unknown): v is { key: CallSortKey; asc: boolean } =>
  typeof v === 'object' &&
  v !== null &&
  (VALID_CALL_SORT_KEYS as readonly string[]).includes(String((v as { key?: unknown }).key)) &&
  typeof (v as { asc?: unknown }).asc === 'boolean';

const isPageSize = (v: unknown): v is number => v === 25 || v === 50 || v === 100;

export function CallsTab({
  filters,
  workspaceOptions,
  modelOptions,
  rows,
  windowLabelText,
  unavailable,
  currency,
  gbpRate,
  onFilterChange,
  onFilterReset,
  onExportCsv,
  onSessionClick,
}: CallsTabProps) {
  const [sortState, setSortState] = usePersistedState<{ key: CallSortKey; asc: boolean }>(
    `${PREF_PREFIX}calls_sort`,
    { key: 'time', asc: false },
    isCallSort,
  );
  const sortKey = sortState.key;
  const sortAsc = sortState.asc;
  const [pageIndex, setPageIndex] = useState(0);
  const [pageSize, setPageSize] = usePersistedState<number>(
    `${PREF_PREFIX}calls_page_size`,
    50,
    isPageSize,
  );

  const toggleSort = (key: CallSortKey) => {
    setSortState((prev) => (prev.key === key ? { key, asc: !prev.asc } : { key, asc: false }));
    setPageIndex(0);
  };

  const sortedRows = useMemo(() => {
    const dir = sortAsc ? 1 : -1;
    return [...rows].sort((a, b) => {
      switch (sortKey) {
        case 'workspace':
          return dir * a.workspace.localeCompare(b.workspace, 'zh-CN');
        case 'model':
          return dir * a.model.localeCompare(b.model, 'zh-CN');
        case 'input':
          return dir * ((a.uncached ?? -1) - (b.uncached ?? -1));
        case 'cached':
          return dir * ((a.cached ?? -1) - (b.cached ?? -1));
        case 'cachePct':
          return dir * ((a.cacheHitPct ?? -1) - (b.cacheHitPct ?? -1));
        case 'output':
          return dir * ((a.output ?? -1) - (b.output ?? -1));
        case 'latency':
          return dir * ((a.latency ?? -1) - (b.latency ?? -1));
        case 'cost':
          return dir * ((a.cost ?? -1) - (b.cost ?? -1));
        case 'time':
        default:
          return dir * ((a.ms ?? -Infinity) - (b.ms ?? -Infinity));
      }
    });
  }, [rows, sortKey, sortAsc]);

  const total = sortedRows.length;
  const pageCount = Math.max(1, Math.ceil(total / pageSize));
  const safePage = Math.min(pageIndex, pageCount - 1);
  const start = safePage * pageSize;
  const pageRows = sortedRows.slice(start, start + pageSize);

  return (
    <div className="space-y-5">
      <UsageFilterBar
        filters={filters}
        workspaceOptions={workspaceOptions}
        modelOptions={modelOptions}
        rangeHint={unavailable || windowLabelText}
        exportDisabled={total === 0}
        onChange={(patch) => {
          setPageIndex(0);
          onFilterChange(patch);
        }}
        onReset={() => {
          setPageIndex(0);
          onFilterReset();
        }}
        onExportCsv={onExportCsv}
      />

      <div className="dash-card overflow-hidden">
        <div className="flex items-center justify-between gap-3 border-b border-slate-200 px-4 py-3 dark:border-slate-800">
          <div>
            <h3 className="text-sm font-semibold text-slate-900 dark:text-white">调用记录明细</h3>
            <p className="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
              跨会话逐条调用记录，点击表头排序，点击会话标题查看轮次详情。
            </p>
          </div>
          <span className="font-mono-num rounded-full bg-slate-100 px-2.5 py-1 text-xs font-medium text-slate-600 dark:bg-slate-800 dark:text-slate-300">
            {total.toLocaleString()} 条
          </span>
        </div>

        <div className="overflow-x-auto">
          <table className="w-full min-w-[960px] text-left text-xs">
            <thead>
              <tr className="border-b border-slate-200 bg-slate-50/70 text-[11px] font-semibold text-slate-500 dark:border-slate-800 dark:bg-slate-900/50 dark:text-slate-400">
                <th onClick={() => toggleSort('time')} className="cursor-pointer select-none px-4 py-2.5">
                  <span className="inline-flex items-center gap-1">
                    时间 <ArrowUpDown className="h-3 w-3 opacity-50" />
                  </span>
                </th>
                <th onClick={() => toggleSort('workspace')} className="cursor-pointer select-none px-3 py-2.5">
                  <span className="inline-flex items-center gap-1">
                    工作区 / 会话 <ArrowUpDown className="h-3 w-3 opacity-50" />
                  </span>
                </th>
                <th onClick={() => toggleSort('model')} className="cursor-pointer select-none px-3 py-2.5">
                  <span className="inline-flex items-center gap-1">
                    模型 <ArrowUpDown className="h-3 w-3 opacity-50" />
                  </span>
                </th>
                <th onClick={() => toggleSort('input')} className="cursor-pointer select-none px-3 py-2.5 text-right">
                  <span className="inline-flex items-center gap-1">
                    未缓存 <ArrowUpDown className="h-3 w-3 opacity-50" />
                  </span>
                </th>
                <th onClick={() => toggleSort('cached')} className="cursor-pointer select-none px-3 py-2.5 text-right">
                  <span className="inline-flex items-center gap-1">
                    缓存 / 命中% <ArrowUpDown className="h-3 w-3 opacity-50" />
                  </span>
                </th>
                <th onClick={() => toggleSort('output')} className="cursor-pointer select-none px-3 py-2.5 text-right">
                  <span className="inline-flex items-center gap-1">
                    输出 / 思考 <ArrowUpDown className="h-3 w-3 opacity-50" />
                  </span>
                </th>
                <th onClick={() => toggleSort('latency')} className="cursor-pointer select-none px-3 py-2.5">
                  <span className="inline-flex items-center gap-1">
                    首字 / 总耗时 <ArrowUpDown className="h-3 w-3 opacity-50" />
                  </span>
                </th>
                <th onClick={() => toggleSort('cost')} className="cursor-pointer select-none px-4 py-2.5 text-right">
                  <span className="inline-flex items-center gap-1">
                    费用 <ArrowUpDown className="h-3 w-3 opacity-50" />
                  </span>
                </th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100 dark:divide-slate-800/70">
              {pageRows.length === 0 ? (
                <tr>
                  <td colSpan={8} className="px-4 py-10 text-center text-sm text-slate-500 dark:text-slate-400">
                    {unavailable || '当前筛选条件下暂无调用记录。'}
                  </td>
                </tr>
              ) : (
                pageRows.map((row) => {
                  const ttft = formatDurationCompact(row.ttft);
                  const latency = formatDurationCompact(row.latency);
                  const tps = formatTps(row.output, row.latency);
                  return (
                    <tr
                      key={row.id}
                      className="transition-colors hover:bg-slate-50 dark:hover:bg-slate-800/40"
                    >
                      <td className="font-mono-num whitespace-nowrap px-4 py-2.5 text-slate-500 dark:text-slate-400">
                        {formatFullTimestamp(row.timestamp)}
                      </td>
                      <td className="max-w-[230px] px-3 py-2.5">
                        <div className="flex items-center gap-1.5">
                          <span className="max-w-[120px] truncate rounded bg-blue-500/12 px-1.5 py-0.5 text-[11px] font-medium text-blue-700 dark:bg-blue-500/20 dark:text-blue-300">
                            {row.workspace}
                          </span>
                          {row.isSubagent && (
                            <span
                              title={row.subagentRole || '子代理'}
                              className="rounded bg-purple-500/15 px-1.5 py-0.5 text-[10px] font-medium text-purple-700 dark:text-purple-300"
                            >
                              子代理
                            </span>
                          )}
                        </div>
                        {row.sessionId ? (
                          <button
                            type="button"
                            onClick={() => onSessionClick(row.sessionId)}
                            title={row.sessionTitle}
                            className="mt-0.5 block max-w-full cursor-pointer truncate text-left font-medium text-slate-900 hover:text-blue-600 dark:text-slate-100 dark:hover:text-sky-400"
                          >
                            {row.sessionTitle}
                          </button>
                        ) : (
                          <span className="mt-0.5 block truncate text-slate-700 dark:text-slate-300">
                            {row.sessionTitle}
                          </span>
                        )}
                      </td>
                      <td className="whitespace-nowrap px-3 py-2.5">
                        <div className="font-medium text-slate-900 dark:text-slate-100">{row.modelName}</div>
                        {row.effort && (
                          <span className="mt-0.5 inline-block rounded bg-slate-100 px-1.5 py-0.5 text-[10px] font-medium text-slate-600 dark:bg-slate-800 dark:text-slate-300">
                            {row.effort}
                          </span>
                        )}
                      </td>
                      <td className="font-mono-num whitespace-nowrap px-3 py-2.5 text-right text-emerald-600 dark:text-emerald-400">
                        {row.uncached == null ? '—' : formatNumber(row.uncached)}
                      </td>
                      <td className="font-mono-num whitespace-nowrap px-3 py-2.5 text-right">
                        <div className="inline-flex items-center gap-1 text-sky-600 dark:text-sky-400">
                          <Database className="h-3 w-3" />
                          <span>{row.cached == null ? '—' : formatTokens(row.cached)}</span>
                        </div>
                        <div className="text-[11px] text-slate-400">
                          {row.cacheHitPct != null ? `${row.cacheHitPct.toFixed(1)}%` : '—'}
                        </div>
                      </td>
                      <td className="font-mono-num whitespace-nowrap px-3 py-2.5 text-right">
                        <div className="text-purple-600 dark:text-purple-400">
                          {row.output == null ? '—' : formatNumber(row.output)}
                        </div>
                        {row.thinking > 0 && (
                          <div className="text-[11px] text-slate-400">思考 {formatNumber(row.thinking)}</div>
                        )}
                      </td>
                      <td className="font-mono-num whitespace-nowrap px-3 py-2.5 text-[11px]">
                        <div className="flex items-center gap-1.5">
                          <span className="rounded bg-emerald-500/15 px-1 text-[10px] text-emerald-700 dark:text-emerald-300">
                            首字
                          </span>
                          <span className="text-slate-700 dark:text-slate-200">{ttft || '—'}</span>
                        </div>
                        <div className="mt-0.5 text-slate-500 dark:text-slate-400">
                          总 {latency || '—'}
                          {tps ? ` · ${tps}` : ''}
                        </div>
                      </td>
                      <td className="font-mono-num whitespace-nowrap px-4 py-2.5 text-right font-semibold text-emerald-600 dark:text-emerald-400">
                        {row.cost == null
                          ? '—'
                          : formatMoneyFixed(row.cost, currency, gbpRate, row.cost < 1 ? 4 : 2)}
                      </td>
                    </tr>
                  );
                })
              )}
            </tbody>
          </table>
        </div>

        <div className="flex flex-wrap items-center justify-between gap-3 border-t border-slate-200 px-4 py-3 text-xs text-slate-500 dark:border-slate-800 dark:text-slate-400">
          <span>
            第 {total ? formatNumber(start + 1) : 0}–{formatNumber(Math.min(start + pageSize, total))} 条，共{' '}
            {formatNumber(total)} 条
          </span>
          <div className="flex items-center gap-2">
            <label htmlFor="calls-page-size">每页</label>
            <select
              id="calls-page-size"
              value={pageSize}
              onChange={(e) => {
                setPageSize(Number(e.target.value));
                setPageIndex(0);
              }}
              className="rounded-lg border border-slate-200 bg-white px-2 py-1 text-xs text-slate-700 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200"
            >
              <option value={25}>25</option>
              <option value={50}>50</option>
              <option value={100}>100</option>
            </select>
            <button
              type="button"
              disabled={safePage <= 0}
              onClick={() => setPageIndex((p) => Math.max(0, p - 1))}
              className="cursor-pointer rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 disabled:cursor-not-allowed disabled:opacity-45 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200"
            >
              ← 上一页
            </button>
            <button
              type="button"
              disabled={safePage + 1 >= pageCount}
              onClick={() => setPageIndex((p) => Math.min(pageCount - 1, p + 1))}
              className="cursor-pointer rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 disabled:cursor-not-allowed disabled:opacity-45 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200"
            >
              下一页 →
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}

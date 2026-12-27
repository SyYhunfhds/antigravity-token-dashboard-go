import { useMemo, useState } from 'react';
import { Database, Info } from 'lucide-react';
import type { CallRow, CurrencyMode } from '../types/telemetry';
import {
  formatDurationCompact,
  formatFullTimestamp,
  formatMoneyFixed,
  formatNumber,
  formatTokens,
  formatTps,
} from '../lib/format';
import { PREF_PREFIX, usePersistedState } from '../lib/storage';

interface UsageCallsTableProps {
  rows: CallRow[];
  unavailable?: string;
  currency: CurrencyMode;
  gbpRate: number;
  onSessionClick: (sessionId: string) => void;
}

type CallSortField = 'time' | 'model';
type SortOrder = 'asc' | 'desc';

const isCallSortState = (v: unknown): v is { field: CallSortField; order: SortOrder } =>
  typeof v === 'object' &&
  v !== null &&
  ((v as { field?: unknown }).field === 'time' || (v as { field?: unknown }).field === 'model') &&
  ((v as { order?: unknown }).order === 'asc' || (v as { order?: unknown }).order === 'desc');

const isPageSize = (v: unknown): v is number => v === 25 || v === 50 || v === 100;

export function UsageCallsTable({
  rows,
  unavailable,
  currency,
  gbpRate,
  onSessionClick,
}: UsageCallsTableProps) {
  const [sortState, setSortState] = usePersistedState<{ field: CallSortField; order: SortOrder }>(
    `${PREF_PREFIX}calls_sort_v2`,
    { field: 'time', order: 'desc' },
    isCallSortState,
  );
  const [pageIndex, setPageIndex] = useState(0);
  const [pageSize, setPageSize] = usePersistedState<number>(
    `${PREF_PREFIX}calls_page_size`,
    50,
    isPageSize,
  );

  const toggleSort = (field: CallSortField) => {
    setSortState((prev) =>
      prev.field === field
        ? { field, order: prev.order === 'asc' ? 'desc' : 'asc' }
        : { field, order: field === 'model' ? 'asc' : 'desc' },
    );
    setPageIndex(0);
  };

  const sortedRows = useMemo(() => {
    const dir = sortState.order === 'asc' ? 1 : -1;
    return [...rows].sort((a, b) => {
      if (sortState.field === 'model') {
        return dir * a.modelName.localeCompare(b.modelName, 'zh-CN') || (b.ms ?? -Infinity) - (a.ms ?? -Infinity);
      }
      return dir * ((a.ms ?? -Infinity) - (b.ms ?? -Infinity));
    });
  }, [rows, sortState]);

  const total = sortedRows.length;
  const pageCount = Math.max(1, Math.ceil(total / pageSize));
  const safePage = Math.min(pageIndex, pageCount - 1);
  const start = safePage * pageSize;
  const pageRows = sortedRows.slice(start, start + pageSize);

  const fmtCost = (val: number | null | undefined) => {
    if (val == null || !Number.isFinite(val)) return '—';
    return formatMoneyFixed(val, currency, gbpRate, val < 1 ? 6 : 4);
  };

  return (
    <div className="dash-card overflow-hidden">
      <div className="overflow-x-auto" role="region" tabIndex={0} aria-label="逐条调用明细表">
        <table className="w-full min-w-[960px] text-left">
          <thead>
            <tr className="border-b border-slate-200 bg-slate-50/90 text-xs font-medium tracking-wide text-slate-500 dark:border-slate-800 dark:bg-slate-900/70 dark:text-slate-400">
              <th scope="col" className="whitespace-nowrap px-4 py-3">工作区</th>
              <th scope="col" className="whitespace-nowrap px-3.5 py-3">会话</th>
              <th scope="col" className="whitespace-nowrap px-3.5 py-3">类型</th>
              <th scope="col" className="whitespace-nowrap px-3.5 py-3">
                <button
                  type="button"
                  onClick={() => toggleSort('model')}
                  className="inline-flex cursor-pointer items-center gap-1 font-medium text-inherit transition-colors hover:text-slate-900 dark:hover:text-slate-100"
                >
                  <span>模型</span>
                  <span className="inline-flex flex-col leading-none text-[8px]">
                    <span className={sortState.field === 'model' && sortState.order === 'asc' ? 'text-emerald-500' : 'opacity-40'}>
                      ▲
                    </span>
                    <span className={sortState.field === 'model' && sortState.order === 'desc' ? 'text-emerald-500' : 'opacity-40'}>
                      ▼
                    </span>
                  </span>
                </button>
              </th>
              <th scope="col" className="whitespace-nowrap px-3.5 py-3">推理强度</th>
              <th scope="col" className="whitespace-nowrap px-3.5 py-3">TOKEN</th>
              <th scope="col" className="whitespace-nowrap px-3.5 py-3">费用</th>
              <th scope="col" className="whitespace-nowrap px-3.5 py-3">延迟</th>
              <th scope="col" className="whitespace-nowrap px-4 py-3">
                <button
                  type="button"
                  onClick={() => toggleSort('time')}
                  className="inline-flex cursor-pointer items-center gap-1 font-medium text-inherit transition-colors hover:text-slate-900 dark:hover:text-slate-100"
                >
                  <span>时间</span>
                  <span className="inline-flex flex-col leading-none text-[8px]">
                    <span className={sortState.field === 'time' && sortState.order === 'asc' ? 'text-emerald-500' : 'opacity-40'}>
                      ▲
                    </span>
                    <span className={sortState.field === 'time' && sortState.order === 'desc' ? 'text-emerald-500' : 'opacity-40'}>
                      ▼
                    </span>
                  </span>
                </button>
              </th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-100 text-[13px] dark:divide-slate-800/70">
            {pageRows.length === 0 ? (
              <tr>
                <td colSpan={9} className="px-5 py-12 text-center text-sm text-slate-500 dark:text-slate-400">
                  {unavailable || '当前筛选条件下暂无调用记录。'}
                </td>
              </tr>
            ) : (
              pageRows.map((row, idx) => {
                const ttftText = formatDurationCompact(row.ttft);
                const latencyText = formatDurationCompact(row.latency);
                const tpsText = formatTps(row.output, row.latency);
                const displayCost = row.actualCost ?? row.cost;
                const popPos = idx < 2 ? 'top-full mt-1.5' : 'bottom-full mb-1.5';

                return (
                  <tr
                    key={row.id}
                    className="transition-colors hover:bg-slate-50/90 dark:hover:bg-slate-800/50"
                  >
                    {/* 1. 工作区 */}
                    <td className="whitespace-nowrap px-4 py-3 align-middle">
                      <span
                        title={row.workspace}
                        className="block max-w-[200px] truncate font-semibold text-slate-900 dark:text-white"
                      >
                        {row.workspace || '—'}
                      </span>
                    </td>

                    {/* 2. 会话 */}
                    <td className="w-full max-w-[260px] px-3.5 py-3 align-middle">
                      {row.sessionId ? (
                        <button
                          type="button"
                          onClick={() => onSessionClick(row.sessionId)}
                          title={row.sessionTitle}
                          className="block max-w-full cursor-pointer truncate text-left text-slate-700 transition-colors hover:text-blue-600 dark:text-slate-200 dark:hover:text-sky-400"
                        >
                          {row.sessionTitle || '未命名会话'}
                        </button>
                      ) : (
                        <span className="block truncate text-slate-700 dark:text-slate-200">
                          {row.sessionTitle || '—'}
                        </span>
                      )}
                    </td>

                    {/* 3. 类型 */}
                    <td className="whitespace-nowrap px-3.5 py-3 align-middle">
                      <span
                        title={row.isSubagent ? row.subagentRole || '子代理' : '主会话'}
                        className={`inline-flex items-center rounded-md px-2 py-0.5 text-xs font-medium ${
                          row.isSubagent
                            ? 'bg-indigo-500/20 text-indigo-700 dark:bg-indigo-500/25 dark:text-indigo-300'
                            : 'bg-blue-500/15 text-blue-700 dark:bg-blue-500/20 dark:text-blue-300'
                        }`}
                      >
                        {row.isSubagent ? '子代理' : '主会话'}
                      </span>
                    </td>

                    {/* 4. 模型 */}
                    <td className="whitespace-nowrap px-3.5 py-3 align-middle font-medium text-slate-900 dark:text-slate-100">
                      {row.modelName || '—'}
                    </td>

                    {/* 5. 推理强度 */}
                    <td className="whitespace-nowrap px-3.5 py-3 align-middle font-medium text-slate-800 dark:text-slate-100">
                      {row.effort || '—'}
                    </td>

                    {/* 6. TOKEN */}
                    <td className="whitespace-nowrap px-3.5 py-2.5 align-middle">
                      <div className="inline-flex items-center gap-2">
                        <div className="font-mono-num text-[13px]">
                          <div className="flex items-center gap-2.5 leading-5">
                            <span className="inline-flex items-center gap-0.5">
                              <span className="text-emerald-500 dark:text-emerald-400">↓</span>
                              <span className="text-slate-900 dark:text-white">
                                {row.uncached == null ? '—' : formatNumber(row.uncached)}
                              </span>
                            </span>
                            <span className="inline-flex items-center gap-0.5">
                              <span className="text-violet-500 dark:text-violet-400">↑</span>
                              <span className="text-slate-900 dark:text-white">
                                {row.output == null ? '—' : formatNumber(row.output)}
                              </span>
                            </span>
                          </div>
                          <div className="flex items-center gap-1.5 leading-5 text-sky-600 dark:text-sky-400">
                            <Database className="h-3.5 w-3.5 shrink-0" />
                            <span>{row.cached == null ? '—' : formatTokens(row.cached)}</span>
                          </div>
                        </div>

                        <div className="group relative inline-flex">
                          <button
                            type="button"
                            aria-label="查看 Token 详情"
                            className="inline-flex h-4 w-4 cursor-pointer items-center justify-center rounded-full text-slate-400 transition-colors hover:text-slate-700 focus:outline-none dark:text-slate-500 dark:hover:text-slate-200"
                          >
                            <Info className="h-3.5 w-3.5" />
                          </button>
                          <div
                            className={`pointer-events-none invisible absolute left-1/2 z-50 w-52 -translate-x-1/2 rounded-lg border border-slate-200 bg-white p-2.5 text-xs text-slate-700 opacity-0 shadow-lg transition-opacity group-hover:visible group-hover:opacity-100 group-focus-within:visible group-focus-within:opacity-100 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200 ${popPos}`}
                          >
                            <div className="flex justify-between gap-3 py-0.5">
                              <span className="text-slate-400">未缓存输入</span>
                              <span className="font-mono-num">
                                {row.uncached == null ? '—' : formatNumber(row.uncached)}
                              </span>
                            </div>
                            <div className="flex justify-between gap-3 py-0.5">
                              <span className="text-slate-400">缓存读取</span>
                              <span className="font-mono-num text-sky-600 dark:text-sky-400">
                                {row.cached == null ? '—' : formatNumber(row.cached)}
                              </span>
                            </div>
                            {row.cacheHitPct != null && (
                              <div className="flex justify-between gap-3 py-0.5">
                                <span className="text-slate-400">缓存命中率</span>
                                <span className="font-mono-num">{row.cacheHitPct.toFixed(1)}%</span>
                              </div>
                            )}
                            <div className="flex justify-between gap-3 py-0.5">
                              <span className="text-slate-400">总输出</span>
                              <span className="font-mono-num">
                                {row.output == null ? '—' : formatNumber(row.output)}
                              </span>
                            </div>
                            {row.thinking > 0 && (
                              <div className="flex justify-between gap-3 py-0.5">
                                <span className="text-slate-400">思考 / 回复</span>
                                <span className="font-mono-num">
                                  {formatNumber(row.thinking)} /{' '}
                                  {row.answer == null ? '—' : formatNumber(row.answer)}
                                </span>
                              </div>
                            )}
                          </div>
                        </div>
                      </div>
                    </td>

                    {/* 7. 费用 */}
                    <td className="whitespace-nowrap px-3.5 py-3 align-middle">
                      <div className="inline-flex items-center gap-1.5">
                        <span className="font-mono-num text-[13px] font-medium text-emerald-600 dark:text-emerald-400">
                          {fmtCost(displayCost)}
                        </span>
                        {displayCost != null && (
                          <div className="group relative inline-flex">
                            <button
                              type="button"
                              aria-label="查看费用详情"
                              className="inline-flex h-4 w-4 cursor-pointer items-center justify-center rounded-full text-slate-400 transition-colors hover:text-slate-700 focus:outline-none dark:text-slate-500 dark:hover:text-slate-200"
                            >
                              <Info className="h-3.5 w-3.5" />
                            </button>
                            <div
                              className={`pointer-events-none invisible absolute left-1/2 z-50 w-44 -translate-x-1/2 rounded-lg border border-slate-200 bg-white p-2.5 text-xs text-slate-700 opacity-0 shadow-lg transition-opacity group-hover:visible group-hover:opacity-100 group-focus-within:visible group-focus-within:opacity-100 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200 ${popPos}`}
                            >
                              <div className="flex justify-between gap-3 py-0.5">
                                <span className="text-slate-400">订阅实际</span>
                                <span className="font-mono-num text-emerald-600 dark:text-emerald-400">
                                  {fmtCost(displayCost)}
                                </span>
                              </div>
                              <div className="flex justify-between gap-3 py-0.5">
                                <span className="text-slate-400">标准 API</span>
                                <span className="font-mono-num">{fmtCost(row.cost)}</span>
                              </div>
                              <div className="flex justify-between gap-3 py-0.5">
                                <span className="text-slate-400">订阅倍率</span>
                                <span className="font-mono-num">{row.multiplier || 1}×</span>
                              </div>
                            </div>
                          </div>
                        )}
                      </div>
                    </td>

                    {/* 8. 延迟 */}
                    <td className="whitespace-nowrap px-3.5 py-2.5 align-middle text-xs">
                      <div className="inline-grid grid-cols-[auto_auto] gap-x-3 gap-y-0.5 border-l-2 border-emerald-500 pl-2.5 leading-5">
                        {ttftText && ttftText !== latencyText && (
                          <>
                            <span className="text-slate-500 dark:text-slate-400">首字</span>
                            <span className="font-mono-num text-emerald-600 dark:text-emerald-400">{ttftText}</span>
                          </>
                        )}
                        <span className="text-slate-500 dark:text-slate-400">总耗时</span>
                        <span className="font-mono-num text-teal-600 dark:text-teal-400">{latencyText || '—'}</span>
                        {tpsText && (
                          <>
                            <span className="text-slate-500 dark:text-slate-400">输出 TPS</span>
                            <span className="font-mono-num text-slate-900 dark:text-white">{tpsText}</span>
                          </>
                        )}
                      </div>
                    </td>

                    {/* 9. 时间 */}
                    <td className="font-mono-num whitespace-nowrap px-4 py-3 align-middle text-[13px] text-slate-600 dark:text-slate-300">
                      {formatFullTimestamp(row.timestamp)}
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
          <label htmlFor="sub2api-calls-page-size">每页</label>
          <select
            id="sub2api-calls-page-size"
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
  );
}

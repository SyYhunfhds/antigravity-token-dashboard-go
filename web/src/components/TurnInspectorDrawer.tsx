import { useEffect, useMemo, useState } from 'react';
import { ArrowUpDown, X, Zap } from 'lucide-react';
import type { CurrencyMode, PricingModel, TelemetryConversation, TelemetryTurn } from '../types/telemetry';
import { modelNameOf } from '../lib/usage';
import {
  formatCompactNumber,
  formatDurationCompact,
  formatFullTimestamp,
  formatMoneyFixed,
  formatNumber,
} from '../lib/format';

interface TurnInspectorDrawerProps {
  convo: TelemetryConversation | null;
  turns: TelemetryTurn[];
  pricing: Record<string, PricingModel>;
  currency: CurrencyMode;
  gbpRate: number;
  onClose: () => void;
}

function findKvCacheWipeSteps(turns: TelemetryTurn[]): Set<number> {
  const wipeSet = new Set<number>();
  if (turns.length < 2) return wipeSet;
  const chrono = [...turns].sort((a, b) => {
    const tsA = a.timestamp || '';
    const tsB = b.timestamp || '';
    if (tsA && tsB) return tsA.localeCompare(tsB);
    return (a.step_idx || 0) - (b.step_idx || 0);
  });
  for (let i = 1; i < chrono.length; i++) {
    const prev = chrono[i - 1];
    const curr = chrono[i];
    const prevM = prev.model_name || prev.model_id;
    const currM = curr.model_name || curr.model_id;
    const totalIn =
      curr.total_input_tokens ?? (curr.prompt_tokens_uncached ?? 0) + (curr.cached_tokens ?? 0);
    const cached = curr.cached_tokens ?? 0;
    if (prevM && currM && prevM !== currM && totalIn >= 40_000 && cached === 0 && curr.step_idx != null) {
      wipeSet.add(curr.step_idx);
    }
  }
  return wipeSet;
}

export function TurnInspectorDrawer({
  convo,
  turns,
  pricing,
  currency,
  gbpRate,
  onClose,
}: TurnInspectorDrawerProps) {
  const [sortOrder, setSortOrder] = useState<'desc' | 'asc'>('desc');

  useEffect(() => {
    if (!convo) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [convo, onClose]);

  const wipeSteps = useMemo(() => findKvCacheWipeSteps(turns), [turns]);

  const sortedTurns = useMemo(() => {
    return [...turns].sort((a, b) => {
      const tsA = a.timestamp || '';
      const tsB = b.timestamp || '';
      if (tsA && tsB) return sortOrder === 'desc' ? tsB.localeCompare(tsA) : tsA.localeCompare(tsB);
      const idxA = a.step_idx ?? 0;
      const idxB = b.step_idx ?? 0;
      return sortOrder === 'desc' ? idxB - idxA : idxA - idxB;
    });
  }, [turns, sortOrder]);

  if (!convo) return null;

  const totalInput = convo.total_input_tokens ?? 0;
  const cachedTokens = convo.cached_tokens ?? 0;
  const cacheHitPct = convo.cache_hit_ratio_pct ?? (totalInput > 0 ? (cachedTokens * 100) / totalInput : 0);

  return (
    <div className="fixed inset-0 z-50 flex justify-end">
      <div
        className="fixed inset-0 bg-slate-950/50 backdrop-blur-[1px]"
        onClick={onClose}
        aria-hidden="true"
      />
      <aside
        role="dialog"
        aria-modal="true"
        aria-label="会话轮次详情"
        className="relative z-10 flex h-full w-full max-w-4xl flex-col border-l border-slate-200 bg-white shadow-2xl dark:border-slate-800 dark:bg-slate-950"
      >
        <div className="flex items-start justify-between gap-4 border-b border-slate-200 px-5 py-4 dark:border-slate-800">
          <div className="min-w-0">
            <h2 className="truncate text-base font-bold text-slate-900 dark:text-white">
              {convo.title || '未命名会话'}
            </h2>
            <p className="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
              {convo.workspace_name || convo.workspace || '未知工作区'} · {turns.length} 轮 · 等效 API 费用{' '}
              {formatMoneyFixed(convo.estimated_cost_usd, currency, gbpRate, 2)}
            </p>
          </div>
          <button
            type="button"
            onClick={onClose}
            title="关闭 (Esc)"
            className="cursor-pointer rounded-lg border border-slate-200 p-1.5 text-slate-500 transition-colors hover:bg-slate-100 hover:text-slate-900 dark:border-slate-700 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-white"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="flex-1 overflow-y-auto p-5">
          <div className="mb-4 grid grid-cols-3 gap-3 rounded-xl border border-slate-200 bg-slate-50 p-3.5 dark:border-slate-800 dark:bg-slate-900">
            <div>
              <div className="text-xs font-medium text-slate-500 dark:text-slate-400">输入 Token</div>
              <div className="font-mono-num mt-0.5 text-base font-bold text-slate-900 dark:text-white">
                {formatNumber(totalInput)}
              </div>
            </div>
            <div>
              <div className="text-xs font-medium text-slate-500 dark:text-slate-400">缓存命中率</div>
              <div className="font-mono-num mt-0.5 text-base font-bold text-emerald-600 dark:text-emerald-400">
                {cacheHitPct.toFixed(1)}%
              </div>
              <div className="font-mono-num text-[11px] text-slate-500 dark:text-slate-400">
                {formatCompactNumber(cachedTokens)} 已缓存
              </div>
            </div>
            <div>
              <div className="text-xs font-medium text-slate-500 dark:text-slate-400">等效 API 费用</div>
              <div className="font-mono-num mt-0.5 text-base font-bold text-emerald-600 dark:text-emerald-400">
                {formatMoneyFixed(convo.estimated_cost_usd, currency, gbpRate, 2)}
              </div>
            </div>
          </div>

          <div className="mb-3 flex items-center justify-between">
            <span className="text-xs font-semibold text-slate-700 dark:text-slate-300">
              共 {turns.length} 轮调用
            </span>
            <button
              type="button"
              onClick={() => setSortOrder((s) => (s === 'desc' ? 'asc' : 'desc'))}
              className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200"
            >
              <ArrowUpDown className="h-3.5 w-3.5" />
              {sortOrder === 'desc' ? '最新在前' : '最早在前'}
            </button>
          </div>

          {sortedTurns.length === 0 ? (
            <div className="py-12 text-center text-sm text-slate-500 dark:text-slate-400">
              此会话暂无轮次记录。
            </div>
          ) : (
            <div className="overflow-x-auto rounded-xl border border-slate-200 dark:border-slate-800">
              <table className="w-full min-w-[720px] text-left text-xs">
                <thead>
                  <tr className="border-b border-slate-200 bg-slate-50 text-[11px] font-semibold text-slate-500 dark:border-slate-800 dark:bg-slate-900 dark:text-slate-400">
                    <th className="px-3 py-2">#</th>
                    <th className="px-3 py-2">时间</th>
                    <th className="px-3 py-2">模型</th>
                    <th className="px-3 py-2 text-right">未缓存</th>
                    <th className="px-3 py-2 text-right">缓存 / 命中率</th>
                    <th className="px-3 py-2 text-right">输出 / 思考</th>
                    <th className="px-3 py-2">首字 / 总耗时</th>
                    <th className="px-3 py-2 text-right">费用</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800/70">
                  {sortedTurns.map((t, idx) => {
                    const uncached = t.prompt_tokens_uncached ?? 0;
                    const cached = t.cached_tokens ?? 0;
                    const totalIn = t.total_input_tokens ?? uncached + cached;
                    const hitPct = t.cache_hit_ratio_pct ?? (totalIn > 0 ? (cached * 100) / totalIn : 0);
                    const output = t.output_tokens_total ?? 0;
                    const thinking = t.thinking_tokens ?? 0;
                    const ttft = formatDurationCompact(t.ttft_ms);
                    const lat = formatDurationCompact(t.latency_ms);
                    const isWipe = t.step_idx != null && wipeSteps.has(t.step_idx);
                    return (
                      <tr key={`${t.step_idx ?? idx}-${idx}`} className="hover:bg-slate-50 dark:hover:bg-slate-900/50">
                        <td className="font-mono-num px-3 py-2.5 font-semibold text-slate-700 dark:text-slate-200">
                          #{t.step_idx ?? idx + 1}
                        </td>
                        <td className="font-mono-num whitespace-nowrap px-3 py-2.5 text-slate-500 dark:text-slate-400">
                          {formatFullTimestamp(t.timestamp)}
                        </td>
                        <td className="px-3 py-2.5">
                          <div className="flex flex-wrap items-center gap-1.5">
                            <span className="rounded-md bg-slate-100 px-2 py-0.5 font-medium text-slate-800 dark:bg-slate-800 dark:text-slate-200">
                              {modelNameOf(t, pricing)}
                            </span>
                            {isWipe && (
                              <span
                                title="输入达到 4 万 Token 后切换模型，KV 缓存命中率降至 0%"
                                className="inline-flex items-center gap-0.5 rounded-md border border-amber-500/35 bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-semibold text-amber-700 dark:text-amber-300"
                              >
                                <Zap className="h-3 w-3" />
                                KV 失效
                              </span>
                            )}
                          </div>
                        </td>
                        <td className="font-mono-num whitespace-nowrap px-3 py-2.5 text-right text-slate-700 dark:text-slate-300">
                          {formatNumber(uncached)}
                        </td>
                        <td className="font-mono-num whitespace-nowrap px-3 py-2.5 text-right">
                          <div className="text-sky-600 dark:text-sky-400">{formatCompactNumber(cached)}</div>
                          <div className="text-[11px] font-semibold text-emerald-600 dark:text-emerald-400">
                            {hitPct.toFixed(1)}%
                          </div>
                        </td>
                        <td className="font-mono-num whitespace-nowrap px-3 py-2.5 text-right">
                          <div className="text-slate-800 dark:text-slate-200">{formatNumber(output)}</div>
                          {thinking > 0 && (
                            <div className="text-[11px] text-purple-600 dark:text-purple-400">
                              思考 {formatNumber(thinking)}
                            </div>
                          )}
                        </td>
                        <td className="font-mono-num whitespace-nowrap px-3 py-2.5 text-slate-600 dark:text-slate-300">
                          {ttft || lat ? (
                            <span>
                              {ttft ? `首字 ${ttft}` : ''}
                              {ttft && lat ? ' · ' : ''}
                              {lat || ''}
                            </span>
                          ) : (
                            '—'
                          )}
                        </td>
                        <td className="font-mono-num whitespace-nowrap px-3 py-2.5 text-right font-semibold text-emerald-600 dark:text-emerald-400">
                          {formatMoneyFixed(t.estimated_cost_usd, currency, gbpRate, 4)}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
        </div>
      </aside>
    </div>
  );
}

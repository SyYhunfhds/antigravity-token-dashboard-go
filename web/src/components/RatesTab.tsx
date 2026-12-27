import { useMemo, useState } from 'react';
import { Search } from 'lucide-react';
import type { CurrencyMode, PricingModel } from '../types/telemetry';
import { ratesOn } from '../lib/usage';
import { formatRatePrice } from '../lib/format';
import { isBoolean, isOneOf, PREF_PREFIX, usePersistedState } from '../lib/storage';

interface RatesTabProps {
  pricingModels?: Record<string, PricingModel>;
  currency: CurrencyMode;
  gbpRate: number;
}

const FALLBACK_ORDER = [
  'Gemini Neon',
  'Gemini Carbon',
  'Gemini Helium',
  'Gemini Hydrogen',
  'Claude Opus 5.5',
  'Claude Sonnet 5.5',
];

const EFFORT_RANK: Record<string, number> = { xhigh: 4, high: 3, medium: 2, low: 1, thinking: 1 };

function splitEffort(name: string): { base: string; rank: number } {
  const m = /^(.*?)\s*\(([^()]*)\)\s*$/.exec(name);
  if (!m) return { base: name, rank: 0 };
  const label = m[2].trim().toLowerCase();
  if (EFFORT_RANK[label] === undefined) return { base: name, rank: 0 };
  return { base: m[1].trim(), rank: EFFORT_RANK[label] };
}

function modelLogo(family: string): { src: string; invert: boolean } | null {
  const f = family.toLowerCase();
  if (f.startsWith('claude')) return { src: './assets/logos/claude.svg', invert: false };
  if (f.startsWith('gpt') || f.startsWith('openai')) return { src: './assets/logos/openai.svg', invert: true };
  if (f.startsWith('gemini')) return { src: './assets/logos/gemini.svg', invert: false };
  return null;
}

function detectTrack(model: PricingModel): 'gemini' | 'claude' | 'gpt' | 'other' {
  const text = `${model.family || ''} ${model.track_id || ''} ${model.name || ''}`.toLowerCase();
  if (text.includes('claude')) return 'claude';
  if (text.includes('gpt') || text.includes('openai')) return 'gpt';
  if (text.includes('gemini') || text.includes('neon') || text.includes('carbon') || text.includes('helium') || text.includes('hydrogen')) {
    return 'gemini';
  }
  return 'other';
}

const isTrackFilter = isOneOf(['all', 'gemini', 'claude', 'gpt'] as const);

export function RatesTab({ pricingModels, currency, gbpRate }: RatesTabProps) {
  const [search, setSearch] = useState('');
  const [trackFilter, setTrackFilter] = usePersistedState<'all' | 'gemini' | 'claude' | 'gpt'>(
    `${PREF_PREFIX}rates_track`,
    'all',
    isTrackFilter,
  );
  const [showAllRaw, setShowAllRaw] = usePersistedState<boolean>(
    `${PREF_PREFIX}rates_raw`,
    false,
    isBoolean,
  );

  const rows = useMemo(() => {
    const models = pricingModels || {};
    const list: (PricingModel & { id: string; displayName: string; variants: number; track: ReturnType<typeof detectTrack> })[] = [];

    if (showAllRaw) {
      for (const [id, m] of Object.entries(models)) {
        if (!m || m.deleted || id === 'default') continue;
        const displayName = m.picker_label || m.name || id;
        list.push({ ...m, id, displayName, variants: 1, track: detectTrack(m) });
      }
      list.sort((a, b) => a.displayName.localeCompare(b.displayName));
    } else {
      const groups = new Map<string, PricingModel & { id: string; displayName: string; rank: number; variants: number; track: ReturnType<typeof detectTrack> }>();
      const live = Object.values(models).some((m) => Boolean(m?.picker_label));
      for (const [id, m] of Object.entries(models)) {
        if (!m || m.deleted || id === 'default') continue;
        const label = live ? m.picker_label : m.name;
        if (!label) continue;
        const { base, rank } = splitEffort(label);
        const key = base.replace(/^Gemini 4 /, 'Gemini ');
        if (/^Orchestrator(?:\s+Executor)?\s*\(/i.test(key)) continue;
        if (!live && !FALLBACK_ORDER.includes(key)) continue;
        const current = groups.get(key);
        if (
          !current ||
          (!current.rates_per_million && m.rates_per_million) ||
          (Boolean(current.rates_per_million) === Boolean(m.rates_per_million) && rank > current.rank)
        ) {
          groups.set(key, {
            ...m,
            id,
            displayName: key,
            rank,
            variants: (current?.variants || 0) + 1,
            track: detectTrack(m),
          });
        } else {
          current.variants += 1;
        }
      }
      const order = (name: string) => {
        const idx = FALLBACK_ORDER.indexOf(name);
        return idx >= 0 ? idx : FALLBACK_ORDER.length;
      };
      list.push(...Array.from(groups.values()).sort((a, b) => order(a.displayName) - order(b.displayName)));
    }

    const q = search.trim().toLowerCase();
    return list.filter((item) => {
      if (trackFilter !== 'all' && item.track !== trackFilter) return false;
      if (
        q &&
        ![item.displayName, item.id, item.family || '', item.status || ''].some((v) =>
          v.toLowerCase().includes(q),
        )
      ) {
        return false;
      }
      return true;
    });
  }, [pricingModels, search, trackFilter, showAllRaw]);

  const now = Date.now();

  return (
    <div className="dash-card overflow-hidden">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-200 px-5 py-4 dark:border-slate-800">
        <div>
          <h2 className="text-base font-bold text-slate-900 dark:text-white">模型价格表</h2>
          <p className="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
            已按订阅实际消耗倍率折算 · 单位：{currency === 'GBP' ? '英镑 (GBP)' : '美元 (USD)'} / 百万 Token
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2.5">
          <div className="inline-flex rounded-lg border border-slate-200 bg-slate-100 p-0.5 dark:border-slate-700 dark:bg-slate-900">
            {(
              [
                { value: 'all', label: '全部' },
                { value: 'gemini', label: 'Gemini' },
                { value: 'claude', label: 'Claude' },
                { value: 'gpt', label: 'GPT' },
              ] as const
            ).map((opt) => (
              <button
                key={opt.value}
                type="button"
                onClick={() => setTrackFilter(opt.value)}
                className={`cursor-pointer rounded-md px-2.5 py-1 text-xs font-medium transition-colors ${
                  trackFilter === opt.value
                    ? 'bg-white text-slate-900 shadow-xs dark:bg-slate-700 dark:text-white'
                    : 'text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200'
                }`}
              >
                {opt.label}
              </button>
            ))}
          </div>

          <div className="relative">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
            <input
              type="text"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="搜索模型名称或 ID…"
              className="h-8 w-48 rounded-lg border border-slate-200 bg-white pr-3 pl-8 text-xs text-slate-900 placeholder:text-slate-400 focus:border-blue-500 focus:outline-none dark:border-slate-700 dark:bg-slate-800 dark:text-slate-100"
            />
          </div>

          <label className="inline-flex cursor-pointer items-center gap-1.5 text-xs text-slate-600 dark:text-slate-300">
            <input
              type="checkbox"
              checked={showAllRaw}
              onChange={(e) => setShowAllRaw(e.target.checked)}
              className="h-3.5 w-3.5 accent-blue-600"
            />
            显示全部原始 ID
          </label>
        </div>
      </div>

      <div className="overflow-x-auto">
        <table className="w-full min-w-[760px] text-left text-xs">
          <thead>
            <tr className="border-b border-slate-200 bg-slate-50/70 text-slate-500 dark:border-slate-800 dark:bg-slate-900/50 dark:text-slate-400">
              <th className="px-5 py-3 font-semibold">模型</th>
              <th className="px-3 py-3 font-semibold">ID / 轨道</th>
              <th className="px-3 py-3 text-right font-semibold">
                <div>订阅扣费倍率</div>
                <div className="text-[11px] font-normal">相对 API 价</div>
              </th>
              <th className="px-3 py-3 text-right font-semibold">
                <div>未缓存输入</div>
                <div className="text-[11px] font-normal">/ 1M Token</div>
              </th>
              <th className="px-3 py-3 text-right font-semibold">
                <div>缓存读取</div>
                <div className="text-[11px] font-normal">/ 1M Token</div>
              </th>
              <th className="px-3 py-3 text-right font-semibold">
                <div>缓存写入</div>
                <div className="text-[11px] font-normal">/ 1M Token</div>
              </th>
              <th className="px-5 py-3 text-right font-semibold">
                <div>输出价格</div>
                <div className="text-[11px] font-normal">/ 1M Token</div>
              </th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-100 dark:divide-slate-800/70">
            {rows.length === 0 ? (
              <tr>
                <td colSpan={7} className="px-5 py-10 text-center text-sm text-slate-500 dark:text-slate-400">
                  没有匹配的模型价格记录。
                </td>
              </tr>
            ) : (
              rows.map((m) => {
                const prices = ratesOn(m, now) || {};
                const logo = modelLogo(m.family || m.track);
                const mult =
                  m.displayName === 'Gemini Neon'
                    ? 1
                    : m.quota_multiplier && Number.isSafeInteger(m.quota_multiplier) && m.quota_multiplier > 0
                      ? m.quota_multiplier
                      : 1;
                const cacheWrite = prices.prompt_cache_write ?? m.prompt_cache_write;
                const renderRateCell = (base: number | undefined, accentCls: string, extraPad = '') => {
                  const hasPositive = base != null && Number.isFinite(base) && base > 0;
                  const scaled = hasPositive && mult > 1 ? base * mult : base;
                  const primary = formatRatePrice(scaled, currency, gbpRate);
                  const apiStr = hasPositive ? formatRatePrice(base, currency, gbpRate) : '';
                  const tooltip =
                    hasPositive && mult > 1
                      ? `订阅实际 ${primary}（官方 API ${apiStr} × ${mult}）`
                      : undefined;
                  return (
                    <td
                      title={tooltip}
                      className={`font-mono-num whitespace-nowrap py-3.5 text-right ${extraPad || 'px-3'}`}
                    >
                      <div className={accentCls}>{primary}</div>
                      {hasPositive && mult > 1 && (
                        <div className="mt-0.5 text-[11px] font-normal text-slate-400 dark:text-slate-500">
                          API {apiStr}
                        </div>
                      )}
                    </td>
                  );
                };

                return (
                  <tr
                    key={`${m.id}-${m.displayName}`}
                    className="transition-colors hover:bg-slate-50 dark:hover:bg-slate-800/40"
                  >
                    <td className="px-5 py-3.5 font-semibold text-slate-900 dark:text-slate-100">
                      <div className="flex items-center gap-2">
                        {logo && (
                          <img
                            src={logo.src}
                            width={18}
                            height={18}
                            alt=""
                            className={`shrink-0 ${logo.invert ? 'logo-invert-dark' : ''}`}
                          />
                        )}
                        <span>{m.displayName}</span>
                        {m.variants > 1 && (
                          <span className="rounded bg-slate-100 px-1.5 py-0.5 text-[10px] font-normal text-slate-500 dark:bg-slate-800 dark:text-slate-400">
                            {m.variants} 档
                          </span>
                        )}
                      </div>
                    </td>
                    <td className="px-3 py-3.5">
                      <div className="flex items-center gap-1.5">
                        <span className="font-mono-num rounded bg-slate-100 px-1.5 py-0.5 text-[11px] text-slate-600 dark:bg-slate-800 dark:text-slate-300">
                          {m.id}
                        </span>
                        <span
                          className={`rounded px-1.5 py-0.5 text-[10px] font-semibold ${
                            m.track === 'gemini'
                              ? 'bg-sky-500/15 text-sky-700 dark:text-sky-300'
                              : m.track === 'claude'
                                ? 'bg-amber-500/15 text-amber-700 dark:text-amber-300'
                                : m.track === 'gpt'
                                  ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
                                  : 'bg-slate-500/15 text-slate-600 dark:text-slate-300'
                          }`}
                        >
                          {m.track === 'gemini'
                            ? 'Gemini'
                            : m.track === 'claude'
                              ? 'Claude'
                              : m.track === 'gpt'
                                ? 'GPT'
                                : m.family || '其他'}
                        </span>
                        {m.status && (
                          <span className="text-[10px] text-slate-400">{m.status}</span>
                        )}
                      </div>
                    </td>
                    <td className="font-mono-num whitespace-nowrap px-3 py-3.5 text-right">
                      <span
                        className={`inline-block min-w-[38px] rounded-full border px-2 py-0.5 text-center text-xs font-semibold ${
                          mult > 1
                            ? 'border-amber-500/35 bg-amber-500/15 text-amber-700 dark:text-amber-300'
                            : 'border-slate-200 bg-slate-100 text-slate-600 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-300'
                        }`}
                      >
                        {mult}×
                      </span>
                    </td>
                    {renderRateCell(prices.prompt_uncached, 'font-medium text-amber-700 dark:text-amber-400')}
                    {renderRateCell(prices.prompt_cached, 'font-medium text-amber-700 dark:text-amber-400')}
                    {renderRateCell(cacheWrite, 'text-slate-500 dark:text-slate-400')}
                    {renderRateCell(prices.candidate_output, 'font-medium text-amber-700 dark:text-amber-400', 'px-5')}
                  </tr>
                );
              })
            )}
          </tbody>
        </table>
      </div>
    </div>
  );
}

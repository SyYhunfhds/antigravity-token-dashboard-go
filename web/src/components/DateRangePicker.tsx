import { useEffect, useMemo, useRef, useState } from 'react';
import { ArrowRight, Calendar, ChevronDown, GripVertical, Star } from 'lucide-react';
import type { DateRangePreset, PinnedRangePreset } from '../types/telemetry';
import { formatLocalDate } from '../lib/format';
import { isOneOf } from '../lib/storage';

export const DND_PRESET_MIME = 'application/x-antigravity-preset';
export const DND_REORDER_MIME = 'application/x-antigravity-pinned-reorder';
export const PINNED_RANGES_EVENT = 'antigravity:pinned-ranges-changed';

export const VALID_PINNED_PRESETS = [
  'all',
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

export const DEFAULT_PINNED_RANGES: readonly PinnedRangePreset[] = ['today', 'cycle'];

export const isPinnedPreset = isOneOf(VALID_PINNED_PRESETS);

export function isPinnedRangeList(v: unknown): v is PinnedRangePreset[] {
  return Array.isArray(v) && v.every((item) => isPinnedPreset(item));
}

export function dedupePinnedRanges(list: readonly PinnedRangePreset[]): PinnedRangePreset[] {
  const seen = new Set<PinnedRangePreset>();
  const out: PinnedRangePreset[] = [];
  for (const item of list) {
    if (isPinnedPreset(item) && !seen.has(item)) {
      seen.add(item);
      out.push(item);
    }
  }
  return out;
}

export interface DatePresetDef {
  label: string;
  value: PinnedRangePreset;
  defaultGrain: 'hour' | 'day';
  getRange: () => { start: string; end: string };
}

const todayStr = () => formatLocalDate(Date.now());
const tomorrowStr = () => {
  const d = new Date();
  d.setDate(d.getDate() + 1);
  return formatLocalDate(d.getTime());
};

export const ALL_TIME_PRESET: DatePresetDef = {
  label: '全部时间',
  value: 'all',
  defaultGrain: 'day',
  getRange: () => ({ start: '', end: '' }),
};

export const OVERVIEW_DATE_PRESETS: readonly DatePresetDef[] = [
  {
    label: '今天',
    value: 'today',
    defaultGrain: 'hour',
    getRange: () => {
      const t = todayStr();
      return { start: t, end: t };
    },
  },
  {
    label: '昨天',
    value: 'yesterday',
    defaultGrain: 'hour',
    getRange: () => {
      const d = new Date();
      d.setDate(d.getDate() - 1);
      const y = formatLocalDate(d.getTime());
      return { start: y, end: y };
    },
  },
  {
    label: '近 24 小时',
    value: 'last24Hours',
    defaultGrain: 'hour',
    getRange: () => ({
      start: formatLocalDate(Date.now() - 86_400_000),
      end: todayStr(),
    }),
  },
  {
    label: '近 7 天',
    value: '7days',
    defaultGrain: 'day',
    getRange: () => {
      const d = new Date();
      d.setDate(d.getDate() - 6);
      return { start: formatLocalDate(d.getTime()), end: todayStr() };
    },
  },
  {
    label: '近 14 天',
    value: '14days',
    defaultGrain: 'day',
    getRange: () => {
      const d = new Date();
      d.setDate(d.getDate() - 13);
      return { start: formatLocalDate(d.getTime()), end: todayStr() };
    },
  },
  {
    label: '近 30 天',
    value: '30days',
    defaultGrain: 'day',
    getRange: () => {
      const d = new Date();
      d.setDate(d.getDate() - 29);
      return { start: formatLocalDate(d.getTime()), end: todayStr() };
    },
  },
  {
    label: '本月',
    value: 'thisMonth',
    defaultGrain: 'day',
    getRange: () => {
      const now = new Date();
      return {
        start: formatLocalDate(new Date(now.getFullYear(), now.getMonth(), 1).getTime()),
        end: todayStr(),
      };
    },
  },
  {
    label: '上月',
    value: 'lastMonth',
    defaultGrain: 'day',
    getRange: () => {
      const now = new Date();
      return {
        start: formatLocalDate(new Date(now.getFullYear(), now.getMonth() - 1, 1).getTime()),
        end: formatLocalDate(new Date(now.getFullYear(), now.getMonth(), 0).getTime()),
      };
    },
  },
  {
    label: '本周期',
    value: 'cycle',
    defaultGrain: 'day',
    getRange: () => ({ start: todayStr(), end: todayStr() }),
  },
];

interface DateRangePickerProps {
  startDate: string;
  endDate: string;
  preset: DateRangePreset;
  allowAll?: boolean;
  pinnedRanges: readonly PinnedRangePreset[];
  onTogglePin: (preset: PinnedRangePreset) => void;
  onDragPresetStart?: (preset: PinnedRangePreset) => void;
  onDragPresetEnd?: () => void;
  onChange: (next: { startDate: string; endDate: string; preset: DateRangePreset }) => void;
}

export function DateRangePicker({
  startDate,
  endDate,
  preset,
  allowAll = false,
  pinnedRanges,
  onTogglePin,
  onDragPresetStart,
  onDragPresetEnd,
  onChange,
}: DateRangePickerProps) {
  const [open, setOpen] = useState(false);
  const [draftStart, setDraftStart] = useState(startDate);
  const [draftEnd, setDraftEnd] = useState(endDate);
  const [draftPreset, setDraftPreset] = useState<DateRangePreset>(preset);
  const [error, setError] = useState('');
  const containerRef = useRef<HTMLDivElement>(null);

  const presets = useMemo(
    () => (allowAll ? [ALL_TIME_PRESET, ...OVERVIEW_DATE_PRESETS] : OVERVIEW_DATE_PRESETS),
    [allowAll],
  );

  useEffect(() => {
    if (!open) {
      setDraftStart(startDate);
      setDraftEnd(endDate);
      setDraftPreset(preset);
      setError('');
    }
  }, [open, startDate, endDate, preset]);

  useEffect(() => {
    const onDocClick = (e: MouseEvent) => {
      if (containerRef.current && !containerRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false);
    };
    document.addEventListener('click', onDocClick);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('click', onDocClick);
      document.removeEventListener('keydown', onKey);
    };
  }, []);

  const displayLabel = (() => {
    if (preset !== 'custom') {
      const found = presets.find((p) => p.value === preset);
      if (found) return found.label;
    }
    if (startDate && endDate) {
      const fmt = (s: string) =>
        new Date(`${s}T00:00:00`).toLocaleDateString('zh-CN', { month: 'short', day: 'numeric' });
      return startDate === endDate ? fmt(startDate) : `${fmt(startDate)} - ${fmt(endDate)}`;
    }
    return '选择日期范围';
  })();

  const handleApply = () => {
    if (draftPreset === 'all') {
      setError('');
      onChange({ startDate: '', endDate: '', preset: 'all' });
      setOpen(false);
      return;
    }
    if (!draftStart || !draftEnd) {
      setError('请选择起止日期');
      return;
    }
    const startMs = Date.parse(`${draftStart}T00:00:00`);
    const endMs = Date.parse(`${draftEnd}T00:00:00`);
    if (endMs < startMs) {
      setError('结束日期不能早于开始日期');
      return;
    }
    if ((endMs - startMs) / 86_400_000 >= 366) {
      setError('一次最多查看 366 天');
      return;
    }
    setError('');
    onChange({ startDate: draftStart, endDate: draftEnd, preset: draftPreset });
    setOpen(false);
  };

  return (
    <div ref={containerRef} className="relative">
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        className={`inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg border px-3 text-xs font-medium transition-colors ${
          open
            ? 'border-blue-500 ring-2 ring-blue-500/25'
            : 'border-slate-200 hover:border-slate-300 dark:border-slate-700 dark:hover:border-slate-600'
        } bg-white text-slate-700 dark:bg-slate-800 dark:text-slate-200`}
      >
        <Calendar className="h-3.5 w-3.5 shrink-0 text-slate-400" />
        <span>{displayLabel}</span>
        <ChevronDown className={`h-3.5 w-3.5 shrink-0 text-slate-400 transition-transform ${open ? 'rotate-180' : ''}`} />
      </button>

      {open && (
        <div className="absolute left-0 z-50 mt-2 w-80 max-w-[calc(100vw-2rem)] overflow-hidden rounded-xl border border-slate-200 bg-white shadow-xl dark:border-slate-700 dark:bg-slate-900">
          <div className="flex items-center justify-between border-b border-slate-100 px-3 py-1.5 text-[11px] text-slate-400 dark:border-slate-800">
            <span>常用预设</span>
            <span>点星标或拖拽置顶</span>
          </div>
          <div className="grid grid-cols-2 gap-1 p-2">
            {presets.map((p) => {
              const active = draftPreset === p.value;
              const isPinned = pinnedRanges.includes(p.value);
              return (
                <div
                  key={p.value}
                  draggable
                  onDragStart={(e) => {
                    e.dataTransfer.setData(DND_PRESET_MIME, p.value);
                    e.dataTransfer.effectAllowed = 'copy';
                    onDragPresetStart?.(p.value);
                  }}
                  onDragEnd={() => onDragPresetEnd?.()}
                  className={`group flex items-center justify-between rounded-md pr-1 text-xs font-medium transition-colors ${
                    active
                      ? 'bg-blue-50 text-blue-700 dark:bg-blue-900/40 dark:text-blue-300'
                      : 'text-slate-600 hover:bg-slate-100 dark:text-slate-300 dark:hover:bg-slate-800'
                  }`}
                >
                  <button
                    type="button"
                    aria-pressed={active}
                    onClick={() => {
                      const r = p.getRange();
                      setDraftStart(r.start);
                      setDraftEnd(r.end);
                      setDraftPreset(p.value);
                      setError('');
                    }}
                    className="flex min-w-0 flex-1 cursor-pointer items-center gap-1 py-1.5 pl-1.5 text-left"
                  >
                    <GripVertical className="h-3 w-3 shrink-0 cursor-grab text-slate-300 group-hover:text-slate-400 dark:text-slate-600 dark:group-hover:text-slate-400" />
                    <span className="truncate">{p.label}</span>
                  </button>
                  <button
                    type="button"
                    title={isPinned ? '取消收藏置顶' : '收藏到快捷栏'}
                    aria-label={isPinned ? `取消收藏 ${p.label}` : `收藏 ${p.label}`}
                    onClick={(e) => {
                      e.stopPropagation();
                      onTogglePin(p.value);
                    }}
                    className={`cursor-pointer rounded p-1 transition-colors ${
                      isPinned
                        ? 'text-amber-500 hover:bg-amber-500/10'
                        : 'text-slate-300 hover:text-amber-500 dark:text-slate-600 dark:hover:text-amber-400'
                    }`}
                  >
                    <Star className={`h-3.5 w-3.5 ${isPinned ? 'fill-current' : ''}`} />
                  </button>
                </div>
              );
            })}
          </div>

          <div className="border-t border-slate-100 dark:border-slate-800" />

          <div className="flex items-end gap-2 p-3">
            <div className="min-w-0 flex-1">
              <label className="mb-1 block text-xs font-medium text-slate-500 dark:text-slate-400">
                开始日期
              </label>
              <input
                type="date"
                value={draftStart}
                max={draftEnd || tomorrowStr()}
                onChange={(e) => {
                  setDraftStart(e.target.value);
                  setDraftPreset('custom');
                }}
                className="w-full rounded-md border border-slate-200 bg-slate-50 px-2 py-1 text-xs text-slate-900 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-100"
              />
            </div>
            <ArrowRight className="mb-1.5 h-4 w-4 shrink-0 text-slate-400" />
            <div className="min-w-0 flex-1">
              <label className="mb-1 block text-xs font-medium text-slate-500 dark:text-slate-400">
                结束日期
              </label>
              <input
                type="date"
                value={draftEnd}
                min={draftStart}
                max={tomorrowStr()}
                onChange={(e) => {
                  setDraftEnd(e.target.value);
                  setDraftPreset('custom');
                }}
                className="w-full rounded-md border border-slate-200 bg-slate-50 px-2 py-1 text-xs text-slate-900 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-100"
              />
            </div>
          </div>

          {error && <p className="px-3 pb-2 text-xs text-rose-600 dark:text-rose-400">{error}</p>}

          <div className="flex justify-end p-2 pt-0">
            <button
              type="button"
              onClick={handleApply}
              className="cursor-pointer rounded-lg bg-blue-600 px-4 py-1.5 text-xs font-semibold text-white transition-colors hover:bg-blue-700"
            >
              应用
            </button>
          </div>
        </div>
      )}
    </div>
  );
}

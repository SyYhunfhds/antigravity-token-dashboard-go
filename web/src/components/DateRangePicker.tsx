import { useEffect, useRef, useState } from 'react';
import { ArrowRight, Calendar, ChevronDown } from 'lucide-react';
import type { OverviewRangePreset } from '../types/telemetry';
import { formatLocalDate } from '../lib/format';

interface DatePresetDef {
  label: string;
  value: Exclude<OverviewRangePreset, 'custom'>;
  getRange: () => { start: string; end: string };
}

const todayStr = () => formatLocalDate(Date.now());
const tomorrowStr = () => {
  const d = new Date();
  d.setDate(d.getDate() + 1);
  return formatLocalDate(d.getTime());
};

const PRESETS: DatePresetDef[] = [
  {
    label: '今天',
    value: 'today',
    getRange: () => {
      const t = todayStr();
      return { start: t, end: t };
    },
  },
  {
    label: '昨天',
    value: 'yesterday',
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
    getRange: () => ({
      start: formatLocalDate(Date.now() - 86_400_000),
      end: todayStr(),
    }),
  },
  {
    label: '近 7 天',
    value: '7days',
    getRange: () => {
      const d = new Date();
      d.setDate(d.getDate() - 6);
      return { start: formatLocalDate(d.getTime()), end: todayStr() };
    },
  },
  {
    label: '近 14 天',
    value: '14days',
    getRange: () => {
      const d = new Date();
      d.setDate(d.getDate() - 13);
      return { start: formatLocalDate(d.getTime()), end: todayStr() };
    },
  },
  {
    label: '近 30 天',
    value: '30days',
    getRange: () => {
      const d = new Date();
      d.setDate(d.getDate() - 29);
      return { start: formatLocalDate(d.getTime()), end: todayStr() };
    },
  },
  {
    label: '本月',
    value: 'thisMonth',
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
    getRange: () => ({ start: todayStr(), end: todayStr() }),
  },
];

interface DateRangePickerProps {
  startDate: string;
  endDate: string;
  preset: OverviewRangePreset;
  onChange: (next: { startDate: string; endDate: string; preset: OverviewRangePreset }) => void;
}

export function DateRangePicker({ startDate, endDate, preset, onChange }: DateRangePickerProps) {
  const [open, setOpen] = useState(false);
  const [draftStart, setDraftStart] = useState(startDate);
  const [draftEnd, setDraftEnd] = useState(endDate);
  const [draftPreset, setDraftPreset] = useState<OverviewRangePreset>(preset);
  const [error, setError] = useState('');
  const containerRef = useRef<HTMLDivElement>(null);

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
      const found = PRESETS.find((p) => p.value === preset);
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
        className={`flex cursor-pointer items-center gap-2 rounded-lg border px-3 py-1.5 text-sm font-medium transition-colors ${
          open
            ? 'border-blue-500 ring-2 ring-blue-500/25'
            : 'border-slate-200 hover:border-slate-300 dark:border-slate-700 dark:hover:border-slate-600'
        } bg-white text-slate-700 dark:bg-slate-800 dark:text-slate-200`}
      >
        <Calendar className="h-4 w-4 text-slate-400" />
        <span>{displayLabel}</span>
        <ChevronDown className={`h-4 w-4 text-slate-400 transition-transform ${open ? 'rotate-180' : ''}`} />
      </button>

      {open && (
        <div className="absolute left-0 z-50 mt-2 w-80 max-w-[calc(100vw-2rem)] overflow-hidden rounded-xl border border-slate-200 bg-white shadow-xl dark:border-slate-700 dark:bg-slate-900">
          <div className="grid grid-cols-2 gap-1 p-2">
            {PRESETS.map((p) => {
              const active = draftPreset === p.value;
              return (
                <button
                  key={p.value}
                  type="button"
                  aria-pressed={active}
                  onClick={() => {
                    const r = p.getRange();
                    setDraftStart(r.start);
                    setDraftEnd(r.end);
                    setDraftPreset(p.value);
                    setError('');
                  }}
                  className={`cursor-pointer rounded-md px-3 py-1.5 text-left text-xs font-medium transition-colors ${
                    active
                      ? 'bg-blue-50 text-blue-700 dark:bg-blue-900/40 dark:text-blue-300'
                      : 'text-slate-600 hover:bg-slate-100 dark:text-slate-300 dark:hover:bg-slate-800'
                  }`}
                >
                  {p.label}
                </button>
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

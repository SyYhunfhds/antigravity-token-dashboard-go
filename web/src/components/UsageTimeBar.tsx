import { useEffect, useState } from 'react';
import { X } from 'lucide-react';
import type { DateRangePreset, PinnedRangePreset } from '../types/telemetry';
import { PREF_PREFIX, usePersistedState, writeStored } from '../lib/storage';
import {
  ALL_TIME_PRESET,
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

interface UsageTimeBarProps {
  startDate: string;
  endDate: string;
  preset: DateRangePreset;
  onRangeChange: (next: { startDate: string; endDate: string; preset: DateRangePreset }) => void;
}

const ALL_PRESET_DEFS = [ALL_TIME_PRESET, ...OVERVIEW_DATE_PRESETS];

export function UsageTimeBar({ startDate, endDate, preset, onRangeChange }: UsageTimeBarProps) {
  const [pinnedRanges, setPinnedRanges] = usePersistedState<PinnedRangePreset[]>(
    `${PREF_PREFIX}pinned_ranges`,
    () => [...DEFAULT_PINNED_RANGES],
    isPinnedRangeList,
  );
  const [draggingPreset, setDraggingPreset] = useState<PinnedRangePreset | null>(null);
  const [dropActive, setDropActive] = useState(false);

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

  const togglePin = (presetKey: PinnedRangePreset) => {
    updatePinnedRanges((prev) =>
      prev.includes(presetKey) ? prev.filter((item) => item !== presetKey) : [...prev, presetKey],
    );
  };

  const selectPinnedRange = (presetKey: PinnedRangePreset) => {
    const def = ALL_PRESET_DEFS.find((p) => p.value === presetKey);
    if (!def) return;
    const range = def.getRange();
    onRangeChange({ startDate: range.start, endDate: range.end, preset: presetKey });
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

  return (
    <div className="dash-card p-4">
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-xs font-medium text-slate-600 dark:text-slate-300">时间范围:</span>
        <DateRangePicker
          startDate={startDate}
          endDate={endDate}
          preset={preset}
          allowAll
          pinnedRanges={pinnedRanges}
          onTogglePin={togglePin}
          onDragPresetStart={(p) => setDraggingPreset(p)}
          onDragPresetEnd={() => {
            setDraggingPreset(null);
            setDropActive(false);
          }}
          onChange={onRangeChange}
        />

        <div
          id="usage-pinned-ranges"
          role="group"
          aria-label="收藏的时间范围快捷栏"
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
              updatePinnedRanges((prev) => (prev.includes(raw) ? prev : [...prev, raw]));
            }
          }}
          className={`flex min-h-8 flex-wrap items-center gap-2 rounded-lg py-0 transition-all ${
            draggingPreset || dropActive
              ? 'bg-blue-500/8 px-1.5 outline-1 outline-dashed outline-blue-500 dark:bg-sky-500/10 dark:outline-sky-400'
              : ''
          }`}
        >
          {pinnedRanges.map((presetKey) => {
            const def = ALL_PRESET_DEFS.find((p) => p.value === presetKey);
            if (!def) return null;
            const active = preset === presetKey;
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
    </div>
  );
}

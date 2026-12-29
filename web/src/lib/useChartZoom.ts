import { useCallback, useEffect, useMemo, useRef, useState, type MouseEvent as ReactMouseEvent, type RefObject } from 'react';
import type { Chart as ChartJS } from 'chart.js';
import type { ChartZoomRange, OverviewBucket } from '../types/telemetry';

export interface BrushBox {
  leftPx: number;
  widthPx: number;
  topPx: number;
  heightPx: number;
}

interface PlotArea {
  rect: DOMRect;
  left: number;
  right: number;
  top: number;
  bottom: number;
  width: number;
}

export function clampZoomRange(range: ChartZoomRange | null | undefined, total: number): ChartZoomRange | null {
  if (!range || !Number.isFinite(total) || total < 3) return null;
  const start = Math.max(0, Math.min(total - 2, Math.round(range.start)));
  const end = Math.max(start + 1, Math.min(total - 1, Math.round(range.end)));
  if (start <= 0 && end >= total - 1) return null;
  return { start, end };
}

export function formatZoomSpan(buckets: readonly OverviewBucket[], range: ChartZoomRange | null): string {
  if (!range || !buckets.length) return '';
  const a = buckets[range.start]?.date || '';
  const b = buckets[range.end]?.date || '';
  if (!a || !b) return '';
  return a === b ? a : `${a} ~ ${b}`;
}

interface UseChartZoomOptions {
  total: number;
  zoomRange: ChartZoomRange | null;
  onZoomChange: (next: ChartZoomRange | null) => void;
  chartRef: RefObject<ChartJS<'line'> | null | undefined>;
}

export function useChartZoom({ total, zoomRange, onZoomChange, chartRef }: UseChartZoomOptions) {
  const containerRef = useRef<HTMLDivElement>(null);
  const [brush, setBrush] = useState<BrushBox | null>(null);
  const [isPanning, setIsPanning] = useState(false);

  const currentRange = useMemo(() => clampZoomRange(zoomRange, total), [zoomRange, total]);
  const isZoomed = Boolean(currentRange);

  const stateRef = useRef({
    total,
    currentRange,
    onZoomChange,
    dragMode: null as 'pan' | 'brush' | null,
    dragStartX: 0,
    dragMoved: false,
    dragArea: null as PlotArea | null,
    dragInitialRange: null as ChartZoomRange | null,
    brush: null as BrushBox | null,
  });
  stateRef.current.total = total;
  stateRef.current.currentRange = currentRange;
  stateRef.current.onZoomChange = onZoomChange;

  const chartPlotArea = useCallback((): PlotArea | null => {
    const el = containerRef.current;
    if (!el) return null;
    const rect = el.getBoundingClientRect();
    const area = chartRef.current?.chartArea;
    if (!area || area.right <= area.left || area.bottom <= area.top) return null;
    return {
      rect,
      left: area.left,
      right: area.right,
      top: area.top,
      bottom: area.bottom,
      width: area.right - area.left,
    };
  }, [chartRef]);

  // Attach native non-passive wheel listener so preventDefault works reliably in React 19
  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;
    const handleWheel = (event: WheelEvent) => {
      const area = chartPlotArea();
      if (!area) return;
      const localX = event.clientX - area.rect.left;
      const localY = event.clientY - area.rect.top;
      if (localX < area.left - 8 || localX > area.right + 8 || localY < area.top - 8 || localY > area.bottom + 24) {
        return;
      }

      // Cursor is inside the chart plot area: always absorb wheel so zooming to bounds never scrolls the page.
      event.preventDefault();
      const st = stateRef.current;
      if (!event.deltaY || st.dragMode) return;

      const { total: count, currentRange: active, onZoomChange: emit } = st;
      if (!Number.isFinite(count) || count < 3) return;
      const zoomingIn = event.deltaY < 0;
      if (!zoomingIn && !active) return;

      const ratio = Math.max(0, Math.min(1, (localX - area.left) / area.width));
      const curStart = active ? active.start : 0;
      const curEnd = active ? active.end : count - 1;
      const curSpan = curEnd - curStart;

      let nextSpan: number;
      if (zoomingIn) {
        if (curSpan <= 1) return;
        nextSpan = Math.min(curSpan - 1, Math.max(1, Math.round(curSpan * 0.78)));
      } else {
        nextSpan = Math.max(curSpan + 1, Math.min(count - 1, Math.round(curSpan / 0.78)));
      }

      const anchor = curStart + ratio * curSpan;
      let nextStart = Math.round(anchor - ratio * nextSpan);
      let nextEnd = nextStart + nextSpan;
      if (nextStart < 0) {
        nextEnd -= nextStart;
        nextStart = 0;
      }
      if (nextEnd > count - 1) {
        nextStart -= nextEnd - (count - 1);
        nextEnd = count - 1;
      }
      nextStart = Math.max(0, nextStart);
      nextEnd = Math.min(count - 1, nextEnd);
      emit(clampZoomRange({ start: nextStart, end: nextEnd }, count));
    };

    el.addEventListener('wheel', handleWheel, { passive: false });
    return () => el.removeEventListener('wheel', handleWheel);
  }, [chartPlotArea]);

  const onWindowMouseMove = useCallback((event: MouseEvent) => {
    const st = stateRef.current;
    if (!st.dragMode || !st.dragArea) return;
    const dx = event.clientX - st.dragStartX;
    if (Math.abs(dx) > 4) st.dragMoved = true;
    if (!st.dragMoved) return;

    if (st.dragMode === 'pan' && st.dragInitialRange) {
      const span = st.dragInitialRange.end - st.dragInitialRange.start;
      const shift = Math.round((-dx / st.dragArea.width) * span);
      let start = st.dragInitialRange.start + shift;
      let end = st.dragInitialRange.end + shift;
      if (start < 0) {
        end -= start;
        start = 0;
      }
      if (end > st.total - 1) {
        start -= end - (st.total - 1);
        end = st.total - 1;
      }
      st.onZoomChange(clampZoomRange({ start, end }, st.total));
    } else if (st.dragMode === 'brush') {
      const x0 = Math.max(st.dragArea.left, Math.min(st.dragArea.right, st.dragStartX - st.dragArea.rect.left));
      const x1 = Math.max(st.dragArea.left, Math.min(st.dragArea.right, event.clientX - st.dragArea.rect.left));
      const nextBrush: BrushBox = {
        leftPx: Math.min(x0, x1),
        widthPx: Math.abs(x1 - x0),
        topPx: st.dragArea.top,
        heightPx: Math.max(0, st.dragArea.bottom - st.dragArea.top),
      };
      st.brush = nextBrush;
      setBrush(nextBrush);
    }
  }, []);

  const stopDrag = useCallback(
    (event?: Event) => {
      const st = stateRef.current;
      if (
        event?.type === 'mouseup' &&
        st.dragMode === 'brush' &&
        st.dragMoved &&
        st.brush &&
        st.brush.widthPx >= 12 &&
        st.dragArea
      ) {
        const base = st.dragInitialRange || { start: 0, end: st.total - 1 };
        const span = base.end - base.start;
        const r0 = Math.max(0, Math.min(1, (st.brush.leftPx - st.dragArea.left) / st.dragArea.width));
        const r1 = Math.max(
          0,
          Math.min(1, (st.brush.leftPx + st.brush.widthPx - st.dragArea.left) / st.dragArea.width),
        );
        const start = Math.min(base.end - 1, Math.round(base.start + r0 * span));
        const end = Math.max(start + 1, Math.round(base.start + r1 * span));
        st.onZoomChange(clampZoomRange({ start, end }, st.total));
      }
      st.dragMode = null;
      st.dragArea = null;
      st.dragInitialRange = null;
      st.dragMoved = false;
      st.brush = null;
      setIsPanning(false);
      setBrush(null);
      window.removeEventListener('mousemove', onWindowMouseMove);
      window.removeEventListener('mouseup', stopDrag);
      window.removeEventListener('blur', stopDrag);
      window.removeEventListener('resize', stopDrag);
    },
    [onWindowMouseMove],
  );

  const onMouseDown = useCallback(
    (event: ReactMouseEvent<HTMLDivElement>) => {
      if (event.button !== 0) return;
      const st = stateRef.current;
      if (!Number.isFinite(st.total) || st.total < 3) return;
      const area = chartPlotArea();
      if (!area) return;
      const localX = event.clientX - area.rect.left;
      const localY = event.clientY - area.rect.top;
      if (localX < area.left || localX > area.right || localY < area.top || localY > area.bottom) return;

      st.dragArea = area;
      st.dragStartX = event.clientX;
      st.dragMoved = false;
      st.dragInitialRange = st.currentRange ? { ...st.currentRange } : { start: 0, end: st.total - 1 };
      st.dragMode = st.currentRange && !event.shiftKey ? 'pan' : 'brush';
      setIsPanning(st.dragMode === 'pan');
      window.addEventListener('mousemove', onWindowMouseMove);
      window.addEventListener('mouseup', stopDrag);
      window.addEventListener('blur', stopDrag);
      window.addEventListener('resize', stopDrag);
    },
    [chartPlotArea, onWindowMouseMove, stopDrag],
  );

  const onDoubleClick = useCallback(() => {
    const st = stateRef.current;
    if (st.currentRange) st.onZoomChange(null);
  }, []);

  useEffect(() => {
    return () => {
      const st = stateRef.current;
      st.dragMode = null;
      st.dragArea = null;
      st.dragInitialRange = null;
      st.dragMoved = false;
      st.brush = null;
      window.removeEventListener('mousemove', onWindowMouseMove);
      window.removeEventListener('mouseup', stopDrag);
      window.removeEventListener('blur', stopDrag);
      window.removeEventListener('resize', stopDrag);
    };
  }, [onWindowMouseMove, stopDrag]);

  return {
    containerRef,
    brush,
    currentRange,
    isZoomed,
    isPanning,
    onMouseDown,
    onDoubleClick,
  };
}

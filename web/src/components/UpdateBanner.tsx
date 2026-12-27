import { useState } from 'react';
import {
  AlertTriangle,
  ArrowUpCircle,
  ChevronDown,
  ChevronUp,
  Download,
  ExternalLink,
  RefreshCw,
  Settings,
  X,
} from 'lucide-react';
import type { UpdateState, UpdateStatusPayload } from '../types/telemetry';
import { formatBytes } from '../lib/format';
import { isAndroidApp, openExternalUrl } from '../lib/androidBridge';

export const BUSY_UPDATE_STATES: ReadonlySet<UpdateState> = new Set<UpdateState>([
  'downloading',
  'verifying',
  'applying',
  'restarting',
]);

export function isUpdateBusyState(state: UpdateState | undefined): boolean {
  return state != null && BUSY_UPDATE_STATES.has(state);
}

export function updateStageLabel(state: UpdateState, progress: number): string {
  const pct = Math.min(100, Math.max(0, Math.round(progress)));
  switch (state) {
    case 'downloading':
      return `正在下载更新包 (${pct}%)…`;
    case 'verifying':
      return '正在校验 SHA-256…';
    case 'applying':
      return '正在替换程序…';
    case 'restarting':
      return '正在重启看板，即将自动刷新…';
    default:
      return '';
  }
}

export interface UpdateBannerProps {
  status: UpdateStatusPayload | null;
  dismissedVersion: string | null;
  updateAttempted: boolean;
  applying: boolean;
  onApply: () => void;
  onDismiss: (version: string) => void;
  onGoToSettings: () => void;
}

export function UpdateBanner({
  status,
  dismissedVersion,
  updateAttempted,
  applying,
  onApply,
  onDismiss,
  onGoToSettings,
}: UpdateBannerProps) {
  const [notesOpen, setNotesOpen] = useState(false);

  if (!status) return null;

  const busy = isUpdateBusyState(status.state);
  const isError = status.state === 'error';
  const showForAvailable =
    status.has_update && Boolean(status.latest_version) && dismissedVersion !== status.latest_version;
  const showForError = isError && (updateAttempted || showForAvailable);

  if (!busy && !showForAvailable && !showForError) {
    return null;
  }

  const sizeText = formatBytes(status.asset_size);
  const stageText = busy ? updateStageLabel(status.state, status.progress) : '';
  const pct =
    status.state === 'downloading'
      ? Math.min(100, Math.max(0, Math.round(status.progress)))
      : 100;
  const hasNotes = Boolean(status.release_notes?.trim());

  return (
    <section
      aria-label="软件更新通知"
      className={`mb-4 rounded-xl border px-4 py-3.5 shadow-xs transition-colors ${
        isError
          ? 'border-rose-500/40 bg-rose-500/8 dark:border-rose-500/35 dark:bg-rose-500/10'
          : 'border-blue-500/35 bg-blue-500/8 dark:border-sky-500/35 dark:bg-sky-500/10'
      }`}
    >
      <div className="flex flex-col gap-2.5 sm:flex-row sm:flex-wrap sm:items-start sm:justify-between sm:gap-3">
        <div className="flex min-w-0 flex-1 items-start gap-2.5">
          <div
            className={`mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-lg ${
              isError
                ? 'bg-rose-500/15 text-rose-600 dark:text-rose-400'
                : 'bg-blue-500/15 text-blue-600 dark:bg-sky-500/15 dark:text-sky-400'
            }`}
          >
            {busy ? (
              <RefreshCw className="h-4 w-4 animate-spin" />
            ) : isError ? (
              <AlertTriangle className="h-4 w-4" />
            ) : (
              <ArrowUpCircle className="h-4 w-4" />
            )}
          </div>

          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-sm font-bold text-slate-900 dark:text-white">
                {status.latest_version
                  ? `发现新版本 ${status.current_version} → ${status.latest_version}`
                  : `软件更新 (${status.current_version})`}
              </span>
              {sizeText && (
                <span className="font-mono-num whitespace-nowrap rounded-full bg-slate-200/80 px-2 py-0.5 text-[11px] font-medium text-slate-700 dark:bg-slate-800 dark:text-slate-300">
                  {sizeText}
                </span>
              )}
            </div>

            {busy && (
              <div className="mt-2 space-y-1.5">
                <div className="flex items-center justify-between text-xs font-medium text-blue-700 dark:text-sky-300">
                  <span>{stageText}</span>
                  {status.state === 'downloading' && (
                    <span className="font-mono-num">{pct}%</span>
                  )}
                </div>
                <div className="h-2 w-full overflow-hidden rounded-full bg-slate-200 dark:bg-slate-800">
                  <div
                    className={`h-full rounded-full bg-blue-600 transition-all duration-300 dark:bg-sky-400 ${
                      status.state !== 'downloading' ? 'animate-pulse' : ''
                    }`}
                    style={{ width: `${pct}%` }}
                  />
                </div>
              </div>
            )}

            {isError && status.error && (
              <div
                role="alert"
                className="mt-2 flex flex-wrap items-center justify-between gap-2 rounded-lg border border-rose-500/35 bg-rose-500/10 px-3 py-2 text-xs text-rose-800 dark:text-rose-200"
              >
                <span>{status.error}</span>
                {status.can_self_update && (
                  <button
                    type="button"
                    disabled={applying}
                    onClick={onApply}
                    className="inline-flex shrink-0 cursor-pointer items-center gap-1 rounded-md bg-rose-600 px-2.5 py-1 text-[11px] font-semibold text-white transition-colors hover:bg-rose-700 disabled:opacity-50"
                  >
                    <RefreshCw className="h-3 w-3" />
                    重试
                  </button>
                )}
              </div>
            )}

            {status.baked_private_warning && !busy && (
              <div className="mt-2 flex flex-wrap items-center justify-between gap-2 rounded-lg border border-amber-500/40 bg-amber-500/12 px-3 py-2 text-xs text-amber-900 dark:text-amber-200">
                <div className="flex items-center gap-1.5">
                  <AlertTriangle className="h-3.5 w-3.5 shrink-0 text-amber-600 dark:text-amber-400" />
                  <span>当前为内置私服配置的定制版，请先在「设置」中保存本地配置文件后再执行自动更新</span>
                </div>
                <button
                  type="button"
                  onClick={onGoToSettings}
                  className="inline-flex shrink-0 cursor-pointer items-center gap-1 rounded-md border border-amber-500/40 bg-white/80 px-2.5 py-1 text-[11px] font-semibold text-amber-900 transition-colors hover:bg-white dark:bg-slate-800 dark:text-amber-200 dark:hover:bg-slate-700"
                >
                  <Settings className="h-3 w-3" />
                  前往设置
                </button>
              </div>
            )}

            {status.is_dev && !busy && (
              <p className="mt-1.5 text-xs text-slate-600 dark:text-slate-300">
                当前为开发构建 (dev)，请前往发布页手动下载
              </p>
            )}
          </div>
        </div>

        {/* Action Buttons */}
        <div className="flex shrink-0 flex-wrap items-center justify-end gap-2 sm:justify-start">
          {hasNotes && (
            <button
              type="button"
              onClick={() => setNotesOpen((prev) => !prev)}
              aria-expanded={notesOpen}
              className="inline-flex cursor-pointer items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
            >
              {notesOpen ? <ChevronUp className="h-3.5 w-3.5" /> : <ChevronDown className="h-3.5 w-3.5" />}
              {notesOpen ? '收起说明' : '更新说明'}
            </button>
          )}

          {status.release_url && (
            isAndroidApp() ? (
              <button
                type="button"
                onClick={() => openExternalUrl(status.release_url)}
                className="inline-flex cursor-pointer items-center gap-1 rounded-lg bg-blue-600 px-3 py-1.5 text-xs font-semibold text-white shadow-xs transition-colors hover:bg-blue-700"
              >
                <Download className="h-3.5 w-3.5" />
                下载 APK
              </button>
            ) : (
              <a
                href={status.release_url}
                target="_blank"
                rel="noopener noreferrer"
                className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
              >
                <ExternalLink className="h-3.5 w-3.5" />
                查看发布页
              </a>
            )
          )}

          {status.can_self_update && !busy && (
            <button
              type="button"
              disabled={applying}
              onClick={onApply}
              className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg bg-blue-600 px-3 py-1.5 text-xs font-semibold text-white shadow-xs transition-colors hover:bg-blue-700 disabled:cursor-not-allowed disabled:opacity-50"
            >
              <Download className="h-3.5 w-3.5" />
              {applying ? '准备更新…' : isError ? '重试' : '立即更新'}
            </button>
          )}

          {!busy && status.latest_version && (
            <button
              type="button"
              onClick={() => onDismiss(status.latest_version)}
              aria-label="本次忽略此版本提醒"
              title="本次会话忽略"
              className="inline-flex h-7 w-7 cursor-pointer items-center justify-center rounded-lg text-slate-500 transition-colors hover:bg-slate-200/70 hover:text-slate-800 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-slate-200"
            >
              <X className="h-4 w-4" />
            </button>
          )}
        </div>
      </div>

      {notesOpen && hasNotes && (
        <div className="mt-3 max-h-56 overflow-y-auto rounded-lg border border-[var(--border-hairline)] bg-[var(--surface-card)] p-3">
          <pre className="whitespace-pre-wrap break-words font-sans text-xs leading-relaxed text-slate-700 dark:text-slate-300">
            {status.release_notes}
          </pre>
        </div>
      )}
    </section>
  );
}

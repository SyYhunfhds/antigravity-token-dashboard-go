import { useCallback, useEffect, useState } from 'react';
import {
  AlertTriangle,
  ArrowUpCircle,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  Copy,
  Download,
  ExternalLink,
  FileCode2,
  Globe,
  Link2,
  RefreshCw,
  RotateCcw,
  Save,
  ScrollText,
  Server,
  Share2,
  ShieldCheck,
  Trash2,
} from 'lucide-react';
import type { DashboardSettings, SettingsResponse, UpdateSettings, UpdateStatusPayload } from '../types/telemetry';
import { exportTeamBundle, fetchSettings, importTeamBundle, saveSettings } from '../lib/api';
import { clearAndroidCache, isAndroidApp, openExternalUrl } from '../lib/androidBridge';
import { formatBytes, formatFullTimestamp } from '../lib/format';
import { isUpdateBusyState, updateStageLabel } from './UpdateBanner';

const AGTEAM_URI_PREFIX = 'agteam://';
const COPIED_RESET_MS = 3500;

async function copyTextSafe(text: string): Promise<boolean> {
  if (navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      // Fallback below
    }
  }
  try {
    const area = document.createElement('textarea');
    area.value = text;
    area.setAttribute('readonly', 'true');
    area.style.position = 'fixed';
    area.style.opacity = '0';
    document.body.appendChild(area);
    area.select();
    const ok = document.execCommand('copy');
    document.body.removeChild(area);
    return ok;
  } catch {
    return false;
  }
}

const DEFAULT_UPDATE_SETTINGS: UpdateSettings = {
  enabled: true,
  repo: 'SyYhunfhds/antigravity-token-dashboard-go',
  check_interval_minutes: 360,
  proxy: '',
};

const GITHUB_REPO_PATTERN = /^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/;
const PROXY_URL_PATTERN = /^(https?|socks5h?):\/\/\S+$/i;

interface SettingsTabProps {
  onSettingsSaved?: (res: SettingsResponse) => void;
  updateStatus?: UpdateStatusPayload | null;
  updateChecking?: boolean;
  updateApplying?: boolean;
  onCheckUpdate?: () => void;
  onApplyUpdate?: () => void;
}

const RELOAD_LABELS: Record<string, string> = {
  logger: '日志',
  telemetry: '遥测服务',
  scheduler: '同步调度',
  server: '服务配置',
  updater: '自动更新',
};

const COMPRESS_OPTIONS = [
  { value: 0, label: '0 — 不压缩' },
  { value: 1, label: '1 — 最快压缩' },
  { value: 2, label: '2' },
  { value: 3, label: '3' },
  { value: 4, label: '4' },
  { value: 5, label: '5' },
  { value: 6, label: '6 — 标准压缩' },
  { value: 7, label: '7' },
  { value: 8, label: '8' },
  { value: 9, label: '9 — 最高压缩（默认）' },
];

function cloneSettings(s: DashboardSettings): DashboardSettings {
  return {
    server: {
      ...s.server,
      headless: Boolean(s.server?.headless),
    },
    logger: { ...s.logger },
    telemetry: { ...s.telemetry },
    update: s.update ? { ...s.update } : { ...DEFAULT_UPDATE_SETTINGS },
  };
}

export function SettingsTab({
  onSettingsSaved,
  updateStatus,
  updateChecking = false,
  updateApplying = false,
  onCheckUpdate,
  onApplyUpdate,
}: SettingsTabProps) {
  const androidMode = isAndroidApp();
  const [response, setResponse] = useState<SettingsResponse | null>(null);
  const [draft, setDraft] = useState<DashboardSettings | null>(null);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [clearingCache, setClearingCache] = useState(false);
  const [cacheNotice, setCacheNotice] = useState('');
  const [loadError, setLoadError] = useState('');
  const [saveError, setSaveError] = useState('');
  const [saveSuccess, setSaveSuccess] = useState('');
  const [restartRequired, setRestartRequired] = useState(false);

  const [bundleInput, setBundleInput] = useState('');
  const [applyBundleGroup, setApplyBundleGroup] = useState(true);
  const [bundleImporting, setBundleImporting] = useState(false);
  const [bundleExporting, setBundleExporting] = useState(false);
  const [exportedUri, setExportedUri] = useState('');
  const [bundleCopied, setBundleCopied] = useState(false);
  const [bundleError, setBundleError] = useState('');
  const [bundleSuccess, setBundleSuccess] = useState('');
  const [notesExpanded, setNotesExpanded] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    setLoadError('');
    setSaveError('');
    try {
      const res = await fetchSettings();
      setResponse(res);
      setDraft(cloneSettings(res.settings));
      setRestartRequired(Boolean(res.restart_required));
    } catch (err) {
      setLoadError(
        err instanceof Error
          ? `无法加载配置：${err.message}（请确认本地看板后台正在运行）`
          : '无法加载配置，请确认本地看板后台正在运行。',
      );
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const handleRestoreDefaults = () => {
    if (!response?.defaults) return;
    setDraft(cloneSettings(response.defaults));
    setSaveError('');
    setSaveSuccess('已填充默认值，请点击「保存配置」使更改生效。');
  };

  const handleImportBundle = async () => {
    if (bundleImporting) return;
    const trimmed = bundleInput.trim();
    if (!trimmed) {
      setBundleError('请先粘贴 agteam:// 连接串。');
      setBundleSuccess('');
      return;
    }
    if (!trimmed.toLowerCase().startsWith(AGTEAM_URI_PREFIX)) {
      setBundleError(`连接串必须以 ${AGTEAM_URI_PREFIX} 开头。`);
      setBundleSuccess('');
      return;
    }
    setBundleImporting(true);
    setBundleError('');
    setBundleSuccess('');
    try {
      const res = await importTeamBundle(trimmed, applyBundleGroup);
      setResponse(res.settings_response);
      setDraft(cloneSettings(res.settings_response.settings));
      setRestartRequired(Boolean(res.settings_response.restart_required));
      setBundleInput('');
      const parts = ['已导入服务端地址'];
      if (res.has_ca) parts.push('与 CA 证书');
      if (res.group_applied && res.group) parts.push(`并切换至家庭组「${res.group}」`);
      setBundleSuccess(`${parts.join('')}，已热重载生效！`);
      onSettingsSaved?.(res.settings_response);
    } catch (err) {
      setBundleError(err instanceof Error ? `导入失败：${err.message}` : '导入连接串失败，请检查内容是否完整。');
    } finally {
      setBundleImporting(false);
    }
  };

  const handleExportBundle = async () => {
    if (bundleExporting) return;
    setBundleExporting(true);
    setBundleError('');
    setBundleSuccess('');
    try {
      const res = await exportTeamBundle();
      setExportedUri(res.uri);
      const copied = await copyTextSafe(res.uri);
      if (copied) {
        setBundleCopied(true);
        setTimeout(() => setBundleCopied(false), COPIED_RESET_MS);
      }
      setBundleSuccess(
        copied
          ? '已生成并复制到剪贴板，请仅在群内私发。'
          : '已生成连接串，请在下方预览框中手动复制。',
      );
    } catch (err) {
      setBundleError(err instanceof Error ? `生成失败：${err.message}` : '生成分享连接串失败。');
    } finally {
      setBundleExporting(false);
    }
  };

  const handleCopyPreview = async () => {
    if (!exportedUri) return;
    const copied = await copyTextSafe(exportedUri);
    if (copied) {
      setBundleCopied(true);
      setTimeout(() => setBundleCopied(false), COPIED_RESET_MS);
    }
  };

  const handleClearAndroidCache = async () => {
    if (clearingCache) return;
    setClearingCache(true);
    setCacheNotice('');
    try {
      await clearAndroidCache();
      setCacheNotice('已清除本地缓存快照，下次返回家庭组页将重新拉取。');
      if (response) onSettingsSaved?.(response);
    } catch (err) {
      setCacheNotice(err instanceof Error ? `清除失败：${err.message}` : '清除缓存失败');
    } finally {
      setClearingCache(false);
    }
  };

  const validateDraft = (d: DashboardSettings): string | null => {
    if (!androidMode) {
      if (!Number.isInteger(d.server.port) || d.server.port < 1 || d.server.port > 65535) {
        return '本地监听端口必须是 1–65535 之间的整数。';
      }
      if (!Number.isInteger(d.server.interval_seconds) || d.server.interval_seconds < 5) {
        return '同步周期（秒）必须是不小于 5 的整数。';
      }
      if (!Number.isFinite(d.logger.rotate_size_mb) || d.logger.rotate_size_mb < 1) {
        return '日志单文件轮转大小（MB）必须不小于 1。';
      }
      if (!Number.isInteger(d.logger.rotate_expire_days) || d.logger.rotate_expire_days < 0) {
        return '日志轮转保留天数必须是不小于 0 的整数。';
      }
      if (
        !Number.isInteger(d.logger.rotate_backup_compress) ||
        d.logger.rotate_backup_compress < 0 ||
        d.logger.rotate_backup_compress > 9
      ) {
        return 'Gzip 压缩等级必须是 0–9 之间的整数。';
      }
      if (d.telemetry.team_enabled && !d.telemetry.team_url.trim()) {
        return '启用遥测与家庭组同步时，请填写遥测服务端地址。';
      }
    }
    const upd = d.update ?? DEFAULT_UPDATE_SETTINGS;
    if (!GITHUB_REPO_PATTERN.test(upd.repo.trim())) {
      return 'GitHub 仓库格式必须为 owner/repo（例如 SyYhunfhds/antigravity-token-dashboard-go）。';
    }
    if (!androidMode && (!Number.isInteger(upd.check_interval_minutes) || upd.check_interval_minutes < 15)) {
      return '自动检查更新间隔（分钟）必须是不小于 15 的整数。';
    }
    const proxyVal = (upd.proxy || '').trim();
    if (!androidMode && proxyVal && !PROXY_URL_PATTERN.test(proxyVal)) {
      return '更新代理格式无效，请使用 http://、https://、socks5:// 或 socks5h:// 地址，或留空自动跟随系统代理。';
    }
    return null;
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!draft || saving) return;
    const validationErr = validateDraft(draft);
    if (validationErr) {
      setSaveError(validationErr);
      setSaveSuccess('');
      return;
    }

    setSaving(true);
    setSaveError('');
    setSaveSuccess('');
    try {
      const prevHeadless = Boolean(response?.settings?.server?.headless);
      const nextHeadless = Boolean(draft.server.headless);
      const switchedToHeadless = !androidMode && !prevHeadless && nextHeadless;
      const payload: DashboardSettings = {
        server: {
          port: Math.trunc(draft.server.port),
          interval_seconds: Math.trunc(draft.server.interval_seconds),
          antigravity_dir: draft.server.antigravity_dir.trim(),
          headless: nextHeadless,
        },
        logger: {
          path: draft.logger.path.trim(),
          rotate_size_mb: Math.trunc(draft.logger.rotate_size_mb),
          rotate_expire_days: Math.trunc(draft.logger.rotate_expire_days),
          rotate_backup_compress: Math.trunc(draft.logger.rotate_backup_compress),
        },
        telemetry: {
          team_enabled: androidMode ? Boolean(draft.telemetry.team_url.trim()) : Boolean(draft.telemetry.team_enabled),
          team_url: draft.telemetry.team_url.trim(),
          ca_file: draft.telemetry.ca_file.trim(),
          ...(androidMode
            ? {
                ca_pem: (draft.telemetry.ca_pem || '').trim(),
                default_group: (draft.telemetry.default_group || '').trim(),
              }
            : {}),
        },
        update: {
          enabled: Boolean((draft.update ?? DEFAULT_UPDATE_SETTINGS).enabled),
          repo: (draft.update ?? DEFAULT_UPDATE_SETTINGS).repo.trim(),
          check_interval_minutes: Math.trunc(
            (draft.update ?? DEFAULT_UPDATE_SETTINGS).check_interval_minutes,
          ),
          ...(androidMode ? {} : { proxy: ((draft.update ?? DEFAULT_UPDATE_SETTINGS).proxy || '').trim() }),
        },
      };
      const updated = await saveSettings(payload);
      setResponse(updated);
      setDraft(cloneSettings(updated.settings));
      setRestartRequired(Boolean(updated.restart_required));
      const reloadedList = (updated.reloaded || []).map((k) => RELOAD_LABELS[k] || k);
      const reloadedText = reloadedList.length > 0 ? `并热重载：${reloadedList.join('、')}` : '';
      const headlessNote = switchedToHeadless
        ? '，下次启动将默认以纯遥测模式运行（当前页面保持打开）'
        : '';
      const restartNote = updated.restart_required ? '（部分改动需重启程序生效）' : '';
      setSaveSuccess(`配置已保存${reloadedText}${headlessNote}${restartNote}。`);
      onSettingsSaved?.(updated);
    } catch (err) {
      setSaveError(err instanceof Error ? `保存失败：${err.message}` : '保存配置失败，请重试。');
    } finally {
      setSaving(false);
    }
  };

  const inputCls =
    'h-9 w-full rounded-lg border border-slate-200 bg-white px-3 text-sm text-slate-900 placeholder:text-slate-400 focus:border-blue-500 focus:outline-none focus:ring-2 focus:ring-blue-500/20 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-100';

  if (loading && !draft) {
    return (
      <div className="dash-card flex items-center justify-center gap-2 p-10 text-sm text-slate-500 dark:text-slate-400">
        <RefreshCw className="h-4 w-4 animate-spin" />
        正在加载配置…
      </div>
    );
  }

  if (loadError && !draft) {
    return (
      <div className="dash-card space-y-3 border-l-4 border-l-rose-500 p-5">
        <div className="flex items-center gap-2 text-sm font-semibold text-rose-700 dark:text-rose-300">
          <AlertTriangle className="h-4 w-4" />
          加载配置失败
        </div>
        <p className="text-xs text-slate-600 dark:text-slate-300">{loadError}</p>
        <button
          type="button"
          onClick={() => void load()}
          className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200"
        >
          <RefreshCw className="h-3.5 w-3.5" />
          重试
        </button>
      </div>
    );
  }

  if (!draft || !response) return null;

  const updateDraft = draft.update ?? DEFAULT_UPDATE_SETTINGS;
  const updateBusy = isUpdateBusyState(updateStatus?.state);
  const updatePct =
    updateStatus?.state === 'downloading'
      ? Math.min(100, Math.max(0, Math.round(updateStatus.progress)))
      : 100;
  const updateSizeText = formatBytes(updateStatus?.asset_size);

  const renderUpdateBadge = () => {
    if (updateChecking || updateStatus?.state === 'checking') {
      return (
        <span className="rounded-full bg-amber-500/15 px-2.5 py-0.5 text-[11px] font-semibold text-amber-700 dark:text-amber-300">
          检查中…
        </span>
      );
    }
    if (updateBusy && updateStatus) {
      return (
        <span className="rounded-full bg-blue-500/15 px-2.5 py-0.5 text-[11px] font-semibold text-blue-700 dark:text-sky-300">
          {updateStageLabel(updateStatus.state, updateStatus.progress)}
        </span>
      );
    }
    if (updateStatus?.state === 'error') {
      return (
        <span className="rounded-full bg-rose-500/15 px-2.5 py-0.5 text-[11px] font-semibold text-rose-700 dark:text-rose-300">
          更新失败
        </span>
      );
    }
    if (updateStatus?.has_update || updateStatus?.state === 'available') {
      return (
        <span className="rounded-full bg-blue-500/15 px-2.5 py-0.5 text-[11px] font-semibold text-blue-700 dark:text-sky-300">
          发现新版本
        </span>
      );
    }
    if (updateStatus?.state === 'up_to_date') {
      return (
        <span className="rounded-full bg-emerald-500/15 px-2.5 py-0.5 text-[11px] font-semibold text-emerald-700 dark:text-emerald-300">
          已是最新
        </span>
      );
    }
    return (
      <span className="rounded-full bg-slate-200/80 px-2.5 py-0.5 text-[11px] font-semibold text-slate-600 dark:bg-slate-800 dark:text-slate-300">
        尚未检查
      </span>
    );
  };

  return (
    <form onSubmit={handleSave} className="space-y-5">
      {/* Top Status Banner (Desktop only) */}
      {!androidMode && (
      <div className="dash-card flex flex-wrap items-center justify-between gap-3 p-4">
        <div className="flex min-w-0 items-center gap-3">
          <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-blue-500/12 text-blue-600 dark:bg-sky-500/15 dark:text-sky-400">
            <FileCode2 className="h-5 w-5" />
          </div>
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-sm font-semibold text-slate-900 dark:text-white">配置文件</span>
              {response.config_exists ? (
                <span className="rounded-full bg-emerald-500/15 px-2.5 py-0.5 text-[11px] font-semibold text-emerald-700 dark:text-emerald-300">
                  已加载配置文件
                </span>
              ) : (
                <span className="rounded-full bg-amber-500/15 px-2.5 py-0.5 text-[11px] font-semibold text-amber-700 dark:text-amber-300">
                  无配置文件，当前使用内置默认值
                </span>
              )}
            </div>
            <div
              className="font-mono-num mt-0.5 truncate text-xs text-slate-500 dark:text-slate-400"
              title={response.config_path}
            >
              {response.config_path || 'config.yaml'}
            </div>
          </div>
        </div>
      </div>
      )}

      {!androidMode && restartRequired && (
        <div
          role="alert"
          className="flex items-start gap-3 rounded-xl border border-amber-500/40 bg-amber-500/12 px-4 py-3 text-xs text-amber-900 dark:text-amber-200"
        >
          <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400" />
          <div>
            <div className="font-bold">需要重启程序以生效</div>
            <p className="mt-0.5">
              检测到需要重启的配置变更（例如修改了本地监听端口）。请退出并重新启动看板程序后，新端口将开始生效。
            </p>
          </div>
        </div>
      )}

      {/* Software Update Card (GitHub Releases) */}
      <section className="dash-card p-5">
        <div className="mb-4 flex flex-wrap items-center justify-between gap-2.5 border-b border-[var(--border-hairline)] pb-3">
          <div className="flex items-center gap-2.5">
            <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-blue-500/12 text-blue-600 dark:bg-sky-500/15 dark:text-sky-400">
              <ArrowUpCircle className="h-4 w-4" />
            </div>
            <div>
              <div className="flex flex-wrap items-center gap-2">
                <h2 className="text-sm font-bold text-slate-900 dark:text-white">软件更新（GitHub Releases）</h2>
                {renderUpdateBadge()}
              </div>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                仅向 GitHub Releases 发送匿名版本检查请求，支持 SHA-256 校验与一键原地更新。
              </p>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            {onCheckUpdate && (
              <button
                type="button"
                disabled={updateChecking || updateBusy}
                onClick={onCheckUpdate}
                className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-semibold text-slate-700 transition-colors hover:bg-slate-50 disabled:cursor-not-allowed disabled:opacity-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
              >
                <RefreshCw className={`h-3.5 w-3.5 ${updateChecking ? 'animate-spin' : ''}`} />
                {updateChecking ? '检查中…' : '检查更新'}
              </button>
            )}

            {updateStatus?.has_update && updateStatus.can_self_update && onApplyUpdate && !updateBusy && (
              <button
                type="button"
                disabled={updateApplying}
                onClick={onApplyUpdate}
                className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg bg-blue-600 px-3 py-1.5 text-xs font-semibold text-white shadow-xs transition-colors hover:bg-blue-700 disabled:cursor-not-allowed disabled:opacity-50"
              >
                <Download className="h-3.5 w-3.5" />
                {updateApplying ? '准备更新…' : updateStatus.state === 'error' ? '重试更新' : '立即更新'}
              </button>
            )}

            {updateStatus?.release_url && (
              androidMode ? (
                <button
                  type="button"
                  onClick={() => openExternalUrl(updateStatus.release_url)}
                  className="inline-flex cursor-pointer items-center gap-1 rounded-lg bg-blue-600 px-3 py-1.5 text-xs font-semibold text-white shadow-xs transition-colors hover:bg-blue-700"
                >
                  <Download className="h-3.5 w-3.5" />
                  下载 APK / 发布页
                </button>
              ) : (
                <a
                  href={updateStatus.release_url}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
                >
                  <ExternalLink className="h-3.5 w-3.5" />
                  查看发布页
                </a>
              )
            )}
          </div>
        </div>

        {/* Version Info Row */}
        <div className="mb-4 grid grid-cols-1 gap-3 sm:grid-cols-3">
          <div className="rounded-lg border border-[var(--border-hairline)] bg-[var(--surface-subdock)] px-3.5 py-2.5">
            <div className="text-[11px] font-medium text-slate-500 dark:text-slate-400">当前版本</div>
            <div className="font-mono-num mt-0.5 text-sm font-bold text-slate-900 dark:text-white">
              {updateStatus?.current_version || '—'}
            </div>
          </div>

          <div className="rounded-lg border border-[var(--border-hairline)] bg-[var(--surface-subdock)] px-3.5 py-2.5">
            <div className="text-[11px] font-medium text-slate-500 dark:text-slate-400">最新版本</div>
            <div className="mt-0.5 flex flex-wrap items-baseline gap-1.5">
              <span className="font-mono-num text-sm font-bold text-slate-900 dark:text-white">
                {updateStatus?.latest_version || '—'}
              </span>
              {updateSizeText && (
                <span className="font-mono-num text-[11px] text-slate-500 dark:text-slate-400">
                  ({updateSizeText})
                </span>
              )}
            </div>
          </div>

          <div className="rounded-lg border border-[var(--border-hairline)] bg-[var(--surface-subdock)] px-3.5 py-2.5">
            <div className="text-[11px] font-medium text-slate-500 dark:text-slate-400">上次检查时间</div>
            <div className="font-mono-num mt-0.5 text-xs font-semibold text-slate-700 dark:text-slate-200">
              {formatFullTimestamp(updateStatus?.checked_at)}
            </div>
          </div>
        </div>

        {/* Live Progress Bar */}
        {updateBusy && updateStatus && (
          <div className="mb-4 space-y-1.5 rounded-xl border border-blue-500/30 bg-blue-500/8 px-4 py-3 dark:border-sky-500/30 dark:bg-sky-500/10">
            <div className="flex items-center justify-between text-xs font-semibold text-blue-700 dark:text-sky-300">
              <span>{updateStageLabel(updateStatus.state, updateStatus.progress)}</span>
              {updateStatus.state === 'downloading' && (
                <span className="font-mono-num">{updatePct}%</span>
              )}
            </div>
            <div className="h-2 w-full overflow-hidden rounded-full bg-slate-200 dark:bg-slate-800">
              <div
                className={`h-full rounded-full bg-blue-600 transition-all duration-300 dark:bg-sky-400 ${
                  updateStatus.state !== 'downloading' ? 'animate-pulse' : ''
                }`}
                style={{ width: `${updatePct}%` }}
              />
            </div>
          </div>
        )}

        {/* Error Alert */}
        {updateStatus?.state === 'error' && updateStatus.error && (
          <div
            role="alert"
            className="mb-4 flex items-start gap-2 rounded-xl border border-rose-500/40 bg-rose-500/10 px-3.5 py-2.5 text-xs text-rose-700 dark:text-rose-300"
          >
            <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
            <span>{updateStatus.error}</span>
          </div>
        )}

        {/* Baked Private Warning */}
        {updateStatus?.baked_private_warning && (
          <div className="mb-4 flex items-start gap-2 rounded-xl border border-amber-500/40 bg-amber-500/12 px-3.5 py-2.5 text-xs text-amber-900 dark:text-amber-200">
            <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400" />
            <span>
              当前为内置私服配置的定制版，请先在页面底部点击「保存配置」生成本地配置文件后再执行自动更新，以免更新后丢失私服连接配置。
            </span>
          </div>
        )}

        {/* Dev Build Notice */}
        {updateStatus?.is_dev && (
          <div className="mb-4 rounded-xl border border-slate-300/60 bg-slate-100/80 px-3.5 py-2.5 text-xs text-slate-600 dark:border-slate-700 dark:bg-slate-800/60 dark:text-slate-300">
            当前为开发构建 (dev)，不支持自动替换程序，请前往发布页手动下载正式版本。
          </div>
        )}

        {/* Expandable Release Notes */}
        {updateStatus?.release_notes?.trim() && (
          <div className="mb-4 rounded-xl border border-[var(--border-hairline)] bg-[var(--surface-subdock)]">
            <button
              type="button"
              onClick={() => setNotesExpanded((prev) => !prev)}
              aria-expanded={notesExpanded}
              className="flex w-full cursor-pointer items-center justify-between px-3.5 py-2 text-xs font-semibold text-slate-700 hover:text-slate-900 dark:text-slate-200 dark:hover:text-white"
            >
              <span>更新日志（{updateStatus.latest_version || 'Release Notes'}）</span>
              {notesExpanded ? <ChevronUp className="h-3.5 w-3.5" /> : <ChevronDown className="h-3.5 w-3.5" />}
            </button>
            {notesExpanded && (
              <div className="max-h-56 overflow-y-auto border-t border-[var(--border-hairline)] px-3.5 py-2.5">
                <pre className="whitespace-pre-wrap break-words font-sans text-xs leading-relaxed text-slate-700 dark:text-slate-300">
                  {updateStatus.release_notes}
                </pre>
              </div>
            )}
          </div>
        )}

        {/* Editable Update Settings */}
        <div className="space-y-4">
          <label className="flex cursor-pointer items-center justify-between gap-4 rounded-xl border border-[var(--border-hairline)] bg-[var(--surface-subdock)] px-4 py-3">
            <div>
              <div className="text-sm font-semibold text-slate-900 dark:text-white">启用自动检查更新</div>
              <div className="text-xs text-slate-500 dark:text-slate-400">
                开启后将按设定间隔在后台静默检查 GitHub Releases 新版本（仅提示，不自动重启）
              </div>
            </div>
            <input
              id="cfg-update-enabled"
              type="checkbox"
              checked={updateDraft.enabled}
              onChange={(e) =>
                setDraft((prev) =>
                  prev
                    ? {
                        ...prev,
                        update: { ...(prev.update ?? DEFAULT_UPDATE_SETTINGS), enabled: e.target.checked },
                      }
                    : prev,
                )
              }
              className="h-4 w-4 shrink-0 accent-blue-600"
            />
          </label>

          <div className={`grid grid-cols-1 gap-4 ${androidMode ? '' : 'md:grid-cols-2'}`}>
            <div>
              <label htmlFor="cfg-update-repo" className="mb-1.5 block text-xs font-medium text-slate-600 dark:text-slate-300">
                GitHub 仓库 (owner/repo)
              </label>
              <input
                id="cfg-update-repo"
                type="text"
                value={updateDraft.repo}
                onChange={(e) =>
                  setDraft((prev) =>
                    prev
                      ? {
                          ...prev,
                          update: { ...(prev.update ?? DEFAULT_UPDATE_SETTINGS), repo: e.target.value },
                        }
                      : prev,
                  )
                }
                placeholder="SyYhunfhds/antigravity-token-dashboard-go"
                className={`${inputCls} font-mono-num`}
              />
            </div>

            {!androidMode && (
            <div>
              <label htmlFor="cfg-update-interval" className="mb-1.5 block text-xs font-medium text-slate-600 dark:text-slate-300">
                自动检查间隔（分钟，≥ 15）
              </label>
              <input
                id="cfg-update-interval"
                type="number"
                min={15}
                step={1}
                value={updateDraft.check_interval_minutes}
                onChange={(e) =>
                  setDraft((prev) =>
                    prev
                      ? {
                          ...prev,
                          update: {
                            ...(prev.update ?? DEFAULT_UPDATE_SETTINGS),
                            check_interval_minutes: Number(e.target.value),
                          },
                        }
                      : prev,
                  )
                }
                className={`${inputCls} font-mono-num`}
              />
            </div>
            )}
          </div>

          {!androidMode && (
            <div>
              <label htmlFor="cfg-update-proxy" className="mb-1.5 block text-xs font-medium text-slate-600 dark:text-slate-300">
                更新代理（可选）
              </label>
              <input
                id="cfg-update-proxy"
                type="text"
                value={updateDraft.proxy || ''}
                onChange={(e) =>
                  setDraft((prev) =>
                    prev
                      ? {
                          ...prev,
                          update: { ...(prev.update ?? DEFAULT_UPDATE_SETTINGS), proxy: e.target.value },
                        }
                      : prev,
                  )
                }
                placeholder="留空自动跟随系统代理，如 http://127.0.0.1:10808 或 socks5://127.0.0.1:10808"
                className={`${inputCls} font-mono-num`}
              />
            </div>
          )}
        </div>
      </section>

      {/* Quick Join Card: agteam:// One-Line Import & Export */}
      <section className="dash-card border-blue-500/30 p-5 dark:border-sky-500/30">
        <div className="mb-4 flex flex-wrap items-center justify-between gap-2 border-b border-[var(--border-hairline)] pb-3">
          <div className="flex items-center gap-2.5">
            <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-blue-500/12 text-blue-600 dark:bg-sky-500/15 dark:text-sky-400">
              <Link2 className="h-4 w-4" />
            </div>
            <div>
              <h2 className="text-sm font-bold text-slate-900 dark:text-white">家庭组快速接入（一行连接串）</h2>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                通过 <code className="font-mono-num">agteam://</code> 一键同步服务端地址、CA 证书与推荐家庭组，无需手动配置。
              </p>
            </div>
          </div>
        </div>

        <div className={`grid grid-cols-1 gap-5 ${androidMode ? '' : 'lg:grid-cols-2'}`}>
          {/* Import Sub-section */}
          <div className="space-y-3">
            <div className="text-xs font-semibold text-slate-800 dark:text-slate-200">
              导入连接串（适合新用户 / 群友）
            </div>
            <textarea
              rows={2}
              value={bundleInput}
              onChange={(e) => {
                setBundleInput(e.target.value);
                if (bundleError) setBundleError('');
              }}
              placeholder="粘贴 agteam://... 连接串，自动写入服务端地址与 CA 证书"
              aria-label="家庭组连接串"
              className="font-mono-num w-full rounded-lg border border-slate-200 bg-white px-3 py-2 text-xs text-slate-900 placeholder:text-slate-400 focus:border-blue-500 focus:outline-none focus:ring-2 focus:ring-blue-500/20 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-100"
            />
            <div className="flex flex-wrap items-center justify-between gap-2">
              <label className="inline-flex cursor-pointer items-center gap-2 text-xs text-slate-600 dark:text-slate-300">
                <input
                  type="checkbox"
                  checked={applyBundleGroup}
                  onChange={(e) => setApplyBundleGroup(e.target.checked)}
                  className="h-3.5 w-3.5 accent-blue-600"
                />
                同时切换至连接串内推荐家庭组
              </label>
              <button
                type="button"
                disabled={bundleImporting || !bundleInput.trim()}
                onClick={() => void handleImportBundle()}
                className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg bg-blue-600 px-3.5 py-1.5 text-xs font-semibold text-white shadow-xs transition-colors hover:bg-blue-700 disabled:cursor-not-allowed disabled:opacity-50"
              >
                <Link2 className="h-3.5 w-3.5" />
                {bundleImporting ? '导入中…' : '一键导入并启用'}
              </button>
            </div>
          </div>

          {/* Export Sub-section (Desktop only) */}
          {!androidMode && (
          <div className="flex flex-col justify-between space-y-3 border-t border-[var(--border-hairline)] pt-4 lg:border-t-0 lg:border-l lg:pt-0 lg:pl-5">
            <div className="space-y-2.5">
              <div className="text-xs font-semibold text-slate-800 dark:text-slate-200">
                生成分享连接串（适合已配置好的管理员）
              </div>
              <div className="flex flex-wrap items-center gap-2">
                <button
                  type="button"
                  disabled={bundleExporting || !draft.telemetry.team_url.trim()}
                  onClick={() => void handleExportBundle()}
                  className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3.5 py-1.5 text-xs font-semibold text-slate-700 transition-colors hover:bg-slate-50 disabled:cursor-not-allowed disabled:opacity-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
                >
                  {bundleCopied ? (
                    <Check className="h-3.5 w-3.5 text-emerald-500" />
                  ) : (
                    <Share2 className="h-3.5 w-3.5" />
                  )}
                  {bundleExporting
                    ? '生成中…'
                    : bundleCopied
                      ? '已复制，请仅在群内私发'
                      : '生成并复制分享连接串'}
                </button>
                {!draft.telemetry.team_url.trim() && (
                  <span className="text-[11px] text-slate-400">需先配置遥测服务端地址</span>
                )}
              </div>

              {exportedUri && (
                <div className="flex items-center gap-1.5 rounded-lg border border-slate-200 bg-slate-50 p-1.5 dark:border-slate-700 dark:bg-slate-900">
                  <input
                    type="text"
                    readOnly
                    value={exportedUri}
                    aria-label="已生成的分享连接串"
                    onFocus={(e) => e.currentTarget.select()}
                    className="font-mono-num min-w-0 flex-1 bg-transparent px-1.5 text-[11px] text-slate-700 focus:outline-none dark:text-slate-300"
                  />
                  <button
                    type="button"
                    onClick={() => void handleCopyPreview()}
                    title="复制连接串"
                    className="inline-flex shrink-0 cursor-pointer items-center gap-1 rounded-md border border-slate-200 bg-white px-2 py-1 text-[11px] font-medium text-slate-600 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-300 dark:hover:bg-slate-700"
                  >
                    {bundleCopied ? <Check className="h-3 w-3 text-emerald-500" /> : <Copy className="h-3 w-3" />}
                    {bundleCopied ? '已复制' : '复制'}
                  </button>
                </div>
              )}
            </div>

            <div className="flex items-center gap-1.5 text-[11px] text-slate-500 dark:text-slate-400">
              <ShieldCheck className="h-3.5 w-3.5 shrink-0 text-amber-500" />
              <span>连接串包含服务端地址与 CA 公钥，请勿公开分享到公网。</span>
            </div>
          </div>
          )}
        </div>

        {(bundleError || bundleSuccess) && (
          <div
            role="status"
            className={`mt-4 flex items-start gap-2 rounded-lg border px-3 py-2 text-xs ${
              bundleError
                ? 'border-rose-500/40 bg-rose-500/10 text-rose-700 dark:text-rose-300'
                : 'border-emerald-500/40 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
            }`}
          >
            {bundleError ? (
              <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
            ) : (
              <CheckCircle2 className="mt-0.5 h-3.5 w-3.5 shrink-0" />
            )}
            <span>{bundleError || bundleSuccess}</span>
          </div>
        )}
      </section>

      {/* Section 1: Logger Settings (glog — Desktop only) */}
      {!androidMode && (
      <section className="dash-card p-5">
        <div className="mb-4 flex items-center gap-2.5 border-b border-[var(--border-hairline)] pb-3">
          <ScrollText className="h-4 w-4 text-blue-600 dark:text-sky-400" />
          <div>
            <h2 className="text-sm font-bold text-slate-900 dark:text-white">日志配置 (glog)</h2>
            <p className="text-xs text-slate-500 dark:text-slate-400">
              控制运行日志输出目录、轮转体积、保留周期与历史归档 Gzip 压缩等级。
            </p>
          </div>
        </div>

        <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
          <div className="md:col-span-2">
            <label htmlFor="cfg-log-path" className="mb-1.5 block text-xs font-medium text-slate-600 dark:text-slate-300">
              日志输出目录
            </label>
            <input
              id="cfg-log-path"
              type="text"
              value={draft.logger.path}
              onChange={(e) =>
                setDraft((prev) => (prev ? { ...prev, logger: { ...prev.logger, path: e.target.value } } : prev))
              }
              placeholder="留空则使用当前工作目录 (cwd)"
              className={inputCls}
            />
          </div>

          <div>
            <label htmlFor="cfg-log-size" className="mb-1.5 block text-xs font-medium text-slate-600 dark:text-slate-300">
              单文件轮转大小 (MB)
            </label>
            <input
              id="cfg-log-size"
              type="number"
              min={1}
              step={1}
              value={draft.logger.rotate_size_mb}
              onChange={(e) =>
                setDraft((prev) =>
                  prev
                    ? { ...prev, logger: { ...prev.logger, rotate_size_mb: Number(e.target.value) } }
                    : prev,
                )
              }
              className={`${inputCls} font-mono-num`}
            />
          </div>

          <div>
            <label htmlFor="cfg-log-days" className="mb-1.5 block text-xs font-medium text-slate-600 dark:text-slate-300">
              轮转保留天数
            </label>
            <input
              id="cfg-log-days"
              type="number"
              min={0}
              step={1}
              value={draft.logger.rotate_expire_days}
              onChange={(e) =>
                setDraft((prev) =>
                  prev
                    ? { ...prev, logger: { ...prev.logger, rotate_expire_days: Number(e.target.value) } }
                    : prev,
                )
              }
              className={`${inputCls} font-mono-num`}
            />
          </div>

          <div className="md:col-span-2">
            <label htmlFor="cfg-log-compress" className="mb-1.5 block text-xs font-medium text-slate-600 dark:text-slate-300">
              Gzip 压缩等级 (0–9)
            </label>
            <select
              id="cfg-log-compress"
              value={draft.logger.rotate_backup_compress}
              onChange={(e) =>
                setDraft((prev) =>
                  prev
                    ? {
                        ...prev,
                        logger: { ...prev.logger, rotate_backup_compress: Number(e.target.value) },
                      }
                    : prev,
                )
              }
              className={inputCls}
            >
              {COMPRESS_OPTIONS.map((opt) => (
                <option key={opt.value} value={opt.value}>
                  {opt.label}
                </option>
              ))}
            </select>
          </div>
        </div>
      </section>
      )}

      {/* Section 2: Telemetry & Family Sync */}
      <section className="dash-card p-5">
        <div className="mb-4 flex items-center gap-2.5 border-b border-[var(--border-hairline)] pb-3">
          <Globe className="h-4 w-4 text-emerald-600 dark:text-emerald-400" />
          <div>
            <h2 className="text-sm font-bold text-slate-900 dark:text-white">
              {androidMode ? '家庭组服务端配置（只读）' : '遥测与家庭组服务'}
            </h2>
            <p className="text-xs text-slate-500 dark:text-slate-400">
              {androidMode
                ? '配置只读拉取的服务端地址、自定义 CA 证书 PEM 与默认家庭组，仅发送 GET 请求。'
                : '配置多设备家庭组用量同步服务端及 TLS 自定义 CA 证书。'}
            </p>
          </div>
        </div>

        <div className="space-y-4">
          {!androidMode && (
          <label className="flex cursor-pointer items-center justify-between gap-4 rounded-xl border border-[var(--border-hairline)] bg-[var(--surface-subdock)] px-4 py-3">
            <div>
              <div className="text-sm font-semibold text-slate-900 dark:text-white">启用家庭组 / 遥测同步</div>
              <div className="text-xs text-slate-500 dark:text-slate-400">
                开启后将定时上报本机汇总用量并拉取家庭组成员用量数据
              </div>
            </div>
            <input
              type="checkbox"
              checked={draft.telemetry.team_enabled}
              onChange={(e) =>
                setDraft((prev) =>
                  prev
                    ? { ...prev, telemetry: { ...prev.telemetry, team_enabled: e.target.checked } }
                    : prev,
                )
              }
              className="h-4 w-4 shrink-0 accent-blue-600"
            />
          </label>
          )}

          {androidMode ? (
            <div className="space-y-4">
              <div>
                <label htmlFor="cfg-team-url" className="mb-1.5 block text-xs font-medium text-slate-600 dark:text-slate-300">
                  遥测服务端地址
                </label>
                <input
                  id="cfg-team-url"
                  type="text"
                  value={draft.telemetry.team_url}
                  onChange={(e) =>
                    setDraft((prev) =>
                      prev
                        ? { ...prev, telemetry: { ...prev.telemetry, team_url: e.target.value } }
                        : prev,
                    )
                  }
                  placeholder="https://your-team-server.example.com:8443"
                  className={`${inputCls} font-mono-num`}
                />
              </div>

              <div>
                <label htmlFor="cfg-default-group" className="mb-1.5 block text-xs font-medium text-slate-600 dark:text-slate-300">
                  默认家庭组 ID（可选，留空使用服务端默认组）
                </label>
                <input
                  id="cfg-default-group"
                  type="text"
                  value={draft.telemetry.default_group || ''}
                  onChange={(e) =>
                    setDraft((prev) =>
                      prev
                        ? { ...prev, telemetry: { ...prev.telemetry, default_group: e.target.value } }
                        : prev,
                    )
                  }
                  placeholder="例如 family-1（留空自动）"
                  className={`${inputCls} font-mono-num`}
                />
              </div>

              <div>
                <label htmlFor="cfg-ca-pem" className="mb-1.5 block text-xs font-medium text-slate-600 dark:text-slate-300">
                  自定义 CA 证书 PEM（可选，留空使用系统根证书）
                </label>
                <textarea
                  id="cfg-ca-pem"
                  rows={4}
                  value={draft.telemetry.ca_pem || ''}
                  onChange={(e) =>
                    setDraft((prev) =>
                      prev
                        ? { ...prev, telemetry: { ...prev.telemetry, ca_pem: e.target.value } }
                        : prev,
                    )
                  }
                  placeholder="-----BEGIN CERTIFICATE-----&#10;...&#10;-----END CERTIFICATE-----"
                  className="font-mono-num w-full rounded-lg border border-slate-200 bg-white px-3 py-2 text-xs text-slate-900 placeholder:text-slate-400 focus:border-blue-500 focus:outline-none focus:ring-2 focus:ring-blue-500/20 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-100"
                />
              </div>

              <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--border-hairline)] bg-[var(--surface-subdock)] px-3.5 py-2.5">
                <div className="text-xs text-slate-600 dark:text-slate-300">
                  清除已缓存的家庭组历史快照与增量游标
                </div>
                <button
                  type="button"
                  disabled={clearingCache}
                  onClick={() => void handleClearAndroidCache()}
                  className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-50 disabled:opacity-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
                >
                  <Trash2 className="h-3.5 w-3.5" />
                  {clearingCache ? '清除中…' : '清除本地缓存'}
                </button>
              </div>
              {cacheNotice && (
                <p role="status" className="text-xs text-slate-600 dark:text-slate-300">
                  {cacheNotice}
                </p>
              )}
            </div>
          ) : (
          <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
            <div>
              <label htmlFor="cfg-team-url" className="mb-1.5 block text-xs font-medium text-slate-600 dark:text-slate-300">
                遥测服务端地址
              </label>
              <input
                id="cfg-team-url"
                type="text"
                value={draft.telemetry.team_url}
                onChange={(e) =>
                  setDraft((prev) =>
                    prev
                      ? { ...prev, telemetry: { ...prev.telemetry, team_url: e.target.value } }
                      : prev,
                  )
                }
                placeholder="https://your-team-server.example.com:8443"
                className={`${inputCls} font-mono-num`}
              />
            </div>

            <div>
              <label htmlFor="cfg-ca-file" className="mb-1.5 block text-xs font-medium text-slate-600 dark:text-slate-300">
                自定义 CA 证书文件路径
              </label>
              <input
                id="cfg-ca-file"
                type="text"
                value={draft.telemetry.ca_file}
                onChange={(e) =>
                  setDraft((prev) =>
                    prev
                      ? { ...prev, telemetry: { ...prev.telemetry, ca_file: e.target.value } }
                      : prev,
                  )
                }
                placeholder="留空则使用系统默认 CA 证书"
                className={inputCls}
              />
            </div>
          </div>
          )}
        </div>
      </section>

      {/* Section 3: Server & Collector Settings (Desktop only) */}
      {!androidMode && (
      <section className="dash-card p-5">
        <div className="mb-4 flex items-center gap-2.5 border-b border-[var(--border-hairline)] pb-3">
          <Server className="h-4 w-4 text-purple-600 dark:text-purple-400" />
          <div>
            <h2 className="text-sm font-bold text-slate-900 dark:text-white">服务与采集配置</h2>
            <p className="text-xs text-slate-500 dark:text-slate-400">
              配置本地 Web 服务端口、定时采集频率以及 Antigravity 本地数据路径。
            </p>
          </div>
        </div>

        <div className="space-y-4">
          <label className="flex cursor-pointer items-center justify-between gap-4 rounded-xl border border-[var(--border-hairline)] bg-[var(--surface-subdock)] px-4 py-3">
            <div>
              <div className="text-sm font-semibold text-slate-900 dark:text-white">
                默认纯遥测模式（无头启动）
              </div>
              <div className="text-xs text-slate-500 dark:text-slate-400">
                开启后下次启动仅在后台静默采集与上报，不监听本地 HTTP 端口、不生成前端缓存、不自动打开浏览器；随时可通过系统托盘一键启停 Web 面板。
              </div>
            </div>
            <input
              id="cfg-server-headless"
              type="checkbox"
              checked={Boolean(draft.server.headless)}
              onChange={(e) =>
                setDraft((prev) =>
                  prev
                    ? { ...prev, server: { ...prev.server, headless: e.target.checked } }
                    : prev,
                )
              }
              className="h-4 w-4 shrink-0 accent-blue-600"
            />
          </label>

          <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
          <div>
            <label htmlFor="cfg-port" className="mb-1.5 block text-xs font-medium text-slate-600 dark:text-slate-300">
              本地监听端口 (1–65535)
            </label>
            <input
              id="cfg-port"
              type="number"
              min={1}
              max={65535}
              step={1}
              value={draft.server.port}
              onChange={(e) =>
                setDraft((prev) =>
                  prev ? { ...prev, server: { ...prev.server, port: Number(e.target.value) } } : prev,
                )
              }
              className={`${inputCls} font-mono-num`}
            />
            <p className="mt-1 text-[11px] text-slate-500 dark:text-slate-400">修改端口需重启程序生效</p>
          </div>

          <div>
            <label htmlFor="cfg-interval" className="mb-1.5 block text-xs font-medium text-slate-600 dark:text-slate-300">
              同步周期（秒，≥ 5）
            </label>
            <input
              id="cfg-interval"
              type="number"
              min={5}
              step={1}
              value={draft.server.interval_seconds}
              onChange={(e) =>
                setDraft((prev) =>
                  prev
                    ? { ...prev, server: { ...prev.server, interval_seconds: Number(e.target.value) } }
                    : prev,
                )
              }
              className={`${inputCls} font-mono-num`}
            />
          </div>

          <div className="md:col-span-2">
            <label htmlFor="cfg-ag-dir" className="mb-1.5 block text-xs font-medium text-slate-600 dark:text-slate-300">
              Antigravity 数据目录
            </label>
            <input
              id="cfg-ag-dir"
              type="text"
              value={draft.server.antigravity_dir}
              onChange={(e) =>
                setDraft((prev) =>
                  prev
                    ? { ...prev, server: { ...prev.server, antigravity_dir: e.target.value } }
                    : prev,
                )
              }
              placeholder="留空则自动探测 ~/.gemini/antigravity"
              className={inputCls}
            />
          </div>
          </div>
        </div>
      </section>
      )}

      {/* Feedback & Action Bar */}
      {(saveError || saveSuccess) && (
        <div
          role="status"
          className={`flex items-start gap-2.5 rounded-xl border px-4 py-3 text-xs ${
            saveError
              ? 'border-rose-500/40 bg-rose-500/10 text-rose-700 dark:text-rose-300'
              : 'border-emerald-500/40 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
          }`}
        >
          {saveError ? (
            <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
          ) : (
            <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0" />
          )}
          <span>{saveError || saveSuccess}</span>
        </div>
      )}

      <div className="flex flex-wrap items-center justify-end gap-2.5">
        <button
          type="button"
          disabled={saving || loading}
          onClick={handleRestoreDefaults}
          className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3.5 py-2 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-50 disabled:opacity-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
        >
          <RotateCcw className="h-3.5 w-3.5" />
          恢复默认
        </button>

        <button
          type="button"
          disabled={saving || loading}
          onClick={() => void load()}
          className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3.5 py-2 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-50 disabled:opacity-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
        >
          <RefreshCw className={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />
          重新加载
        </button>

        <button
          type="submit"
          disabled={saving || loading}
          className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg bg-blue-600 px-4 py-2 text-xs font-semibold text-white shadow-xs transition-colors hover:bg-blue-700 disabled:opacity-50"
        >
          <Save className="h-3.5 w-3.5" />
          {saving ? '保存中…' : '保存配置'}
        </button>
      </div>
    </form>
  );
}

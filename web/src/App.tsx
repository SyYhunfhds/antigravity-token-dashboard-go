import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Activity,
  BarChart3,
  Check,
  ChevronLeft,
  ChevronRight,
  ListFilter,
  Moon,
  MoreHorizontal,
  Power,
  RefreshCw,
  Settings,
  Sun,
  Tag,
} from 'lucide-react';
import type {
  AutostartState,
  CurrencyMode,
  OverviewScope,
  TabId,
  TeamUsagePayload,
  TelemetryConversation,
  TelemetryData,
  TelemetryMeta,
  ThemeMode,
  TurnsStore,
  UpdateState,
} from './types/telemetry';
import {
  fetchMeta,
  fetchTelemetryData,
  fetchTurnsData,
  getAutostart,
  getSyncStatus,
  getTeamUsage,
  getUpdateStatus,
  isLocalLiveHost,
  postAutostart,
  postStopDashboard,
  postTeamUsage,
  postTheme,
  triggerSync,
} from './lib/api';
import {
  collectAllCallRows,
  effectiveTeamMemberColors,
  exportCallsToCsv,
  filterCallRows,
  summarizeUsage,
  turnsOfConvo,
  usageWindowBounds,
  windowLabel,
  type UsageFilterValues,
} from './lib/usage';
import { normalizeHexColor } from './lib/format';
import { isBoolean, isOneOf, isString, PREF_PREFIX, readStored, usePersistedState, writeStored } from './lib/storage';
import { OverviewTab } from './components/OverviewTab';
import { UsageTab } from './components/UsageTab';
import { CallsTab } from './components/CallsTab';
import { RatesTab } from './components/RatesTab';
import { SettingsTab } from './components/SettingsTab';
import { TurnInspectorDrawer } from './components/TurnInspectorDrawer';
import { TeamProfileModal } from './components/TeamProfileModal';

const DEFAULT_USAGE_FILTERS: UsageFilterValues = {
  range: 'all',
  startDate: '',
  endDate: '',
  workspace: 'all',
  model: 'all',
  hierarchy: 'all',
  search: '',
};

const NAV_ITEMS: { id: TabId; domId: string; hash: string; label: string; icon: typeof Activity; badge?: string }[] = [
  { id: 'overview', domId: 'tab-now', hash: '#/now', label: '实时概览', icon: Activity, badge: '实时' },
  { id: 'usage', domId: 'tab-sessions', hash: '#/sessions', label: '用量查询', icon: BarChart3 },
  { id: 'calls', domId: 'tab-calls', hash: '#/calls', label: '调用记录', icon: ListFilter },
  { id: 'rates', domId: 'tab-rates', hash: '#/rates', label: '模型价格', icon: Tag },
  { id: 'settings', domId: 'tab-settings', hash: '#/settings', label: '设置', icon: Settings },
];

function parseTabFromHash(rawHash: string): TabId | null {
  const slug = rawHash.replace(/^#\/?/, '').split('/')[0].trim().toLowerCase();
  if (!slug) return null;
  if (slug === 'settings' || slug === 'tab-settings') return 'settings';
  if (slug === 'now' || slug === 'overview' || slug === 'tab-now') return 'overview';
  if (slug === 'sessions' || slug === 'usage' || slug === 'tab-sessions') return 'usage';
  if (slug === 'calls' || slug === 'tab-calls') return 'calls';
  if (slug === 'rates' || slug === 'tab-rates') return 'rates';
  return null;
}

function getInitialTheme(): ThemeMode {
  const attr = document.documentElement.getAttribute('data-theme');
  if (attr === 'dark' || attr === 'light') return attr;
  try {
    const saved = localStorage.getItem('antigravity_dashboard_theme');
    if (saved === 'dark' || saved === 'light') return saved;
  } catch {
    // ignore
  }
  return 'light';
}

const isTabId = isOneOf(['overview', 'usage', 'calls', 'rates', 'settings'] as const);
const isCurrencyMode = isOneOf(['USD', 'GBP'] as const);
const isOverviewScope = isOneOf(['personal', 'family'] as const);
const isUsageRange = isOneOf(['all', 'cycle', '24h', 'today', '7d', 'custom'] as const);
const isHierarchy = isOneOf(['all', 'main_only', 'subagents_only'] as const);

type PersistedUsageFilters = Omit<UsageFilterValues, 'search'>;

const isPersistedUsageFilters = (v: unknown): v is PersistedUsageFilters => {
  if (typeof v !== 'object' || v === null) return false;
  const o = v as Record<string, unknown>;
  return (
    isUsageRange(o.range) &&
    typeof o.startDate === 'string' &&
    typeof o.endDate === 'string' &&
    typeof o.workspace === 'string' &&
    typeof o.model === 'string' &&
    isHierarchy(o.hierarchy)
  );
};

function getInitialCurrency(): CurrencyMode {
  const stored = readStored<CurrencyMode | null>(`${PREF_PREFIX}currency`, null, (v): v is CurrencyMode | null =>
    isCurrencyMode(v),
  );
  if (stored) return stored;
  try {
    const legacy = localStorage.getItem('antigravity_dashboard_currency');
    if (legacy === 'GBP' || legacy === 'USD') return legacy;
  } catch {
    // ignore
  }
  return 'USD';
}

function getInitialSidebarExpanded(): boolean {
  const stored = readStored<boolean | null>(`${PREF_PREFIX}sidebar_expanded`, null, (v): v is boolean | null =>
    isBoolean(v),
  );
  return stored ?? true;
}

function getInitialTab(): TabId {
  // Always honor explicit URL hash first (e.g. #/settings from Windows tray)
  const fromHash = parseTabFromHash(window.location.hash);
  if (fromHash) return fromHash;
  const stored = readStored<TabId | null>(`${PREF_PREFIX}active_tab`, null, (v): v is TabId | null => isTabId(v));
  if (stored) return stored;
  try {
    const legacy = localStorage.getItem('antigravity_active_tab_v2');
    if (isTabId(legacy)) return legacy;
  } catch {
    // ignore
  }
  return 'overview';
}

export function App() {
  const [theme, setTheme] = useState<ThemeMode>(getInitialTheme);
  const [currency, setCurrency] = useState<CurrencyMode>(getInitialCurrency);
  const [activeTab, setActiveTab] = useState<TabId>(getInitialTab);
  const [sidebarExpanded, setSidebarExpanded] = useState<boolean>(getInitialSidebarExpanded);

  const [data, setData] = useState<TelemetryData | null>(null);
  const [meta, setMeta] = useState<TelemetryMeta | null>(null);
  const [turnsStore, setTurnsStore] = useState<TurnsStore | null>(null);
  const [turnsLoading, setTurnsLoading] = useState(false);
  const [turnsError, setTurnsError] = useState(false);

  const [overviewScope, setOverviewScope] = usePersistedState<OverviewScope>(
    `${PREF_PREFIX}overview_scope`,
    'personal',
    isOverviewScope,
  );
  const [peekGroup, setPeekGroup] = usePersistedState<string>(
    `${PREF_PREFIX}peek_group`,
    '',
    isString,
  );
  const [usageFilters, setUsageFilters] = useState<UsageFilterValues>(() => {
    const saved = readStored<PersistedUsageFilters>(
      `${PREF_PREFIX}usage_filters`,
      {
        range: DEFAULT_USAGE_FILTERS.range,
        startDate: DEFAULT_USAGE_FILTERS.startDate,
        endDate: DEFAULT_USAGE_FILTERS.endDate,
        workspace: DEFAULT_USAGE_FILTERS.workspace,
        model: DEFAULT_USAGE_FILTERS.model,
        hierarchy: DEFAULT_USAGE_FILTERS.hierarchy,
      },
      isPersistedUsageFilters,
    );
    return { ...saved, search: '' };
  });
  const [inspectedConvo, setInspectedConvo] = useState<TelemetryConversation | null>(null);

  const [syncing, setSyncing] = useState(false);
  const [stopped, setStopped] = useState(false);
  const [stopMessage, setStopMessage] = useState('');

  const [teamEnabled, setTeamEnabled] = useState<boolean>(() => isLocalLiveHost());
  const [teamUsage, setTeamUsage] = useState<TeamUsagePayload | null>(null);
  const [teamGroupSaving, setTeamGroupSaving] = useState(false);
  const [teamGroupStatus, setTeamGroupStatus] = useState('');
  const [profileModalOpen, setProfileModalOpen] = useState(false);

  const [autostart, setAutostart] = useState<AutostartState | null>(null);
  const [autostartSaving, setAutostartSaving] = useState(false);
  const [autostartStatus, setAutostartStatus] = useState('');

  const [updateInfo, setUpdateInfo] = useState<UpdateState | null>(null);
  const [overflowOpen, setOverflowOpen] = useState(false);
  const [now, setNow] = useState<number>(() => Date.now());

  const overflowRef = useRef<HTMLDivElement>(null);
  const lastShaRef = useRef<string | null>(null);
  const lastRevisionRef = useRef<string | number | null>(null);
  const teamRevRef = useRef<string | undefined>(undefined);

  const gbpRate = data?.summary?.gbp_per_usd ?? 0.79;
  const isDemo = Boolean(data?.summary?.is_demo);

  // Sync theme to DOM + localStorage + backend
  const applyTheme = useCallback((next: ThemeMode, persistBackend = true) => {
    setTheme(next);
    document.documentElement.setAttribute('data-theme', next);
    document.documentElement.classList.remove('light', 'dark');
    document.documentElement.classList.add(next);
    try {
      localStorage.setItem('antigravity_dashboard_theme', next);
    } catch {
      // ignore
    }
    if (persistBackend) {
      const localMeta = document.querySelector('meta[name="dashboard-local-theme"]')?.getAttribute('content');
      if (localMeta || isLocalLiveHost()) {
        void postTheme(next);
      }
    }
  }, []);

  useEffect(() => {
    const localMeta = document.querySelector('meta[name="dashboard-local-theme"]')?.getAttribute('content');
    if (localMeta === 'unset') {
      void postTheme(theme);
    }
  }, []);

  const applyCurrency = (next: CurrencyMode) => {
    setCurrency(next);
    writeStored(`${PREF_PREFIX}currency`, next);
  };

  const switchTab = useCallback((tab: TabId, updateHash = true) => {
    setActiveTab(tab);
    writeStored(`${PREF_PREFIX}active_tab`, tab);
    try {
      if (updateHash) {
        const nav = NAV_ITEMS.find((item) => item.id === tab);
        const nextHash = nav ? nav.hash : `#/${tab}`;
        if (window.location.hash !== nextHash) {
          window.history.replaceState(null, '', nextHash);
        }
      }
    } catch {
      // ignore
    }
  }, []);

  useEffect(() => {
    const onHashChange = () => {
      const next = parseTabFromHash(window.location.hash);
      if (next) switchTab(next, false);
    };
    window.addEventListener('hashchange', onHashChange);
    return () => window.removeEventListener('hashchange', onHashChange);
  }, [switchTab]);

  const toggleSidebar = () => {
    setSidebarExpanded((prev) => {
      const next = !prev;
      writeStored(`${PREF_PREFIX}sidebar_expanded`, next);
      return next;
    });
  };

  useEffect(() => {
    const { search: _ignored, ...persistable } = usageFilters;
    writeStored(`${PREF_PREFIX}usage_filters`, persistable);
  }, [usageFilters]);

  // Load full telemetry payload + turns
  const loadFullTelemetry = useCallback(async () => {
    const [latestMeta, latestData] = await Promise.all([fetchMeta(), fetchTelemetryData()]);
    if (latestMeta) {
      setMeta(latestMeta);
      lastShaRef.current = latestMeta.payload_sha1 ?? null;
      lastRevisionRef.current = latestMeta.revision ?? null;
    }
    if (latestData) {
      setData(latestData);
      if (latestData.turns_revision || (latestData.conversations?.length && latestData.conversations.every((c) => !c.turns?.length))) {
        setTurnsLoading(true);
        setTurnsError(false);
        const loadedTurns = await fetchTurnsData(latestData.turns_revision);
        setTurnsLoading(false);
        if (loadedTurns) setTurnsStore(loadedTurns);
        else setTurnsError(true);
      }
    }
  }, []);

  const refreshTeamUsage = useCallback(
    async (overrideGroup?: string) => {
      if (!teamEnabled || stopped) return;
      const targetGroup = overrideGroup !== undefined ? overrideGroup : peekGroup;
      try {
        const res = await getTeamUsage(teamRevRef.current, targetGroup || undefined);
        if (res.status === 304) return;
        if (res.status === 404) {
          setTeamEnabled(false);
          return;
        }
        if (res.data) {
          teamRevRef.current = res.data.revision;
          setTeamUsage((prev) => {
            const hasSnap = Array.isArray(res.data!.rows) || Array.isArray(res.data!.hourly);
            return {
              ...prev,
              ...res.data!,
              hourly: hasSnap ? res.data!.hourly : prev?.hourly,
              rows: hasSnap ? res.data!.rows : prev?.rows,
              cycle_splits: hasSnap ? res.data!.cycle_splits : prev?.cycle_splits,
              member_colors: hasSnap ? res.data!.member_colors : prev?.member_colors,
              groups: res.data!.groups ?? prev?.groups ?? null,
            };
          });
        }
      } catch {
        setTeamUsage((prev) => (prev ? { ...prev, status: '本机后台连接失败，显示上次同步的数据' } : prev));
      }
    },
    [teamEnabled, stopped, peekGroup],
  );

  const handlePeekGroupChange = useCallback(
    (nextGroup: string) => {
      setPeekGroup(nextGroup);
      teamRevRef.current = undefined;
      void refreshTeamUsage(nextGroup);
    },
    [setPeekGroup, refreshTeamUsage],
  );

  // Initial load
  useEffect(() => {
    void loadFullTelemetry();
    if (isLocalLiveHost()) {
      void refreshTeamUsage();
      void getAutostart().then((st) => st && setAutostart(st));
      void getUpdateStatus().then((st) => st && setUpdateInfo(st));
      void triggerSync(false).then((st) => {
        if (st?.syncing || st?.queued) setSyncing(true);
      });
    }
  }, [loadFullTelemetry, refreshTeamUsage]);

  // 5s polling for meta.json changes + sync status + minute clock tick
  useEffect(() => {
    if (stopped) return;
    const timer = setInterval(async () => {
      setNow(Date.now());
      const latestMeta = await fetchMeta();
      if (latestMeta) {
        setMeta(latestMeta);
        const shaChanged = Boolean(latestMeta.payload_sha1 && latestMeta.payload_sha1 !== lastShaRef.current);
        const revChanged = Boolean(latestMeta.revision != null && latestMeta.revision !== lastRevisionRef.current);
        if (shaChanged || revChanged || !data) {
          lastShaRef.current = latestMeta.payload_sha1 ?? null;
          lastRevisionRef.current = latestMeta.revision ?? null;
          const freshData = await fetchTelemetryData();
          if (freshData) {
            setData(freshData);
            const freshTurns = await fetchTurnsData(freshData.turns_revision);
            if (freshTurns) setTurnsStore(freshTurns);
          }
        }
      }
      if (isLocalLiveHost()) {
        const st = await getSyncStatus();
        if (st) setSyncing(Boolean(st.syncing || st.queued));
      }
    }, 5000);
    return () => clearInterval(timer);
  }, [stopped, data]);

  // Family team-usage polling
  useEffect(() => {
    if (!teamEnabled || stopped) return;
    const interval = overviewScope === 'family' ? 5000 : 15000;
    const timer = setInterval(() => {
      void refreshTeamUsage();
    }, interval);
    return () => clearInterval(timer);
  }, [teamEnabled, stopped, overviewScope, refreshTeamUsage]);

  // Outside click to close overflow menu
  useEffect(() => {
    const onDocClick = (e: MouseEvent) => {
      if (overflowRef.current && !overflowRef.current.contains(e.target as Node)) {
        setOverflowOpen(false);
      }
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOverflowOpen(false);
    };
    document.addEventListener('click', onDocClick);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('click', onDocClick);
      document.removeEventListener('keydown', onKey);
    };
  }, []);

  const handleManualSync = async () => {
    if (stopped) return;
    setSyncing(true);
    const st = await triggerSync(true);
    await loadFullTelemetry();
    if (overviewScope === 'family') await refreshTeamUsage();
    if (!st?.syncing && !st?.queued) setSyncing(false);
  };

  const handleSaveProfile = async (patch: { nickname: string; color: string }) => {
    const saved = await postTeamUsage(patch);
    setTeamUsage((prev) => {
      if (!prev) return saved;
      const nextColor = normalizeHexColor(saved.color ?? patch.color);
      const nextColors = { ...(prev.member_colors || {}) };
      if (nextColor) nextColors[prev.member] = nextColor;
      else delete nextColors[prev.member];
      return {
        ...prev,
        nickname: saved.nickname || patch.nickname,
        color: nextColor,
        member_colors: nextColors,
      };
    });
  };

  const handleSwitchGroup = async (groupId: string, groupName: string) => {
    if (teamGroupSaving) return;
    setTeamGroupSaving(true);
    setTeamGroupStatus(`正在切换到 ${groupName}…`);
    try {
      const updated = await postTeamUsage({ group: groupId });
      setPeekGroup('');
      teamRevRef.current = undefined;
      setTeamUsage((prev) => ({ ...prev, ...updated, own_group: groupId, is_peeking: false }));
      setTeamGroupStatus(`已切换到 ${groupName}`);
      setTimeout(() => {
        void refreshTeamUsage('');
        void loadFullTelemetry();
      }, 800);
    } catch {
      setTeamGroupStatus('切换家庭组失败，请确认后台运行中。');
    } finally {
      setTeamGroupSaving(false);
    }
  };

  const handleToggleAutostart = async (enabled: boolean) => {
    if (autostartSaving) return;
    setAutostartSaving(true);
    setAutostartStatus('正在保存开机自启动设置…');
    try {
      const updated = await postAutostart(enabled);
      setAutostart(updated);
      setAutostartStatus(updated.enabled ? '已开启开机自启动' : '已关闭开机自启动');
    } catch (err) {
      setAutostartStatus(`设置失败：${err instanceof Error ? err.message : '请重试'}`);
    } finally {
      setAutostartSaving(false);
    }
  };

  const handleStopDashboard = async () => {
    if (!window.confirm('停止当前看板的后台同步？已导出的数据会保留。')) return;
    setStopMessage('正在发送停止请求…');
    try {
      const status = await postStopDashboard();
      if (status === 202 || status === 200) {
        setStopped(true);
        setSyncing(false);
        setStopMessage('已请求停止。本轮同步结束后退出。');
      } else {
        setStopMessage('后台未接受停止请求，请重试。');
      }
    } catch {
      setStopMessage('未收到后台确认。');
    }
  };

  // Shared Usage / Calls derived data
  const allCallRows = useMemo(() => collectAllCallRows(data, turnsStore), [data, turnsStore]);
  const workspaceOptions = useMemo(
    () => [...new Set(allCallRows.map((r) => r.workspace).filter(Boolean))].sort((a, b) => a.localeCompare(b, 'zh-CN')),
    [allCallRows],
  );
  const modelOptions = useMemo(
    () => [...new Set(allCallRows.map((r) => r.model).filter(Boolean))].sort((a, b) => a.localeCompare(b, 'zh-CN')),
    [allCallRows],
  );

  // Gracefully reset persisted workspace/model filter if it no longer exists in loaded data
  useEffect(() => {
    if (!allCallRows.length) return;
    setUsageFilters((prev) => {
      const wsInvalid = prev.workspace !== 'all' && !workspaceOptions.includes(prev.workspace);
      const modelInvalid = prev.model !== 'all' && !modelOptions.includes(prev.model);
      if (!wsInvalid && !modelInvalid) return prev;
      return {
        ...prev,
        workspace: wsInvalid ? 'all' : prev.workspace,
        model: modelInvalid ? 'all' : prev.model,
      };
    });
  }, [allCallRows.length, workspaceOptions, modelOptions]);

  const usageWin = useMemo(
    () => usageWindowBounds(usageFilters.range, now, data, { start: usageFilters.startDate, end: usageFilters.endDate }),
    [usageFilters.range, usageFilters.startDate, usageFilters.endDate, now, data],
  );
  const usageWindowText = useMemo(() => windowLabel(usageWin), [usageWin]);

  const usageUnavailable = useMemo(() => {
    if (turnsLoading) return '正在读取调用记录…';
    if (turnsError) return '调用明细读取失败，等待下次同步。';
    if (usageWin.tracks && !Object.values(usageWin.tracks).some((t) => t.confirmed)) {
      return usageWindowText;
    }
    return undefined;
  }, [turnsLoading, turnsError, usageWin, usageWindowText]);

  const filteredCallRows = useMemo(
    () => filterCallRows(allCallRows, usageFilters, usageWin, data),
    [allCallRows, usageFilters, usageWin, data],
  );

  const usageSummary = useMemo(
    () => summarizeUsage(filteredCallRows, data?.pricing_models || {}, data?.summary?.cache_coaching),
    [filteredCallRows, data?.pricing_models, data?.summary?.cache_coaching],
  );

  const freshnessText = useMemo(() => {
    if (stopped) return '已请求停止';
    if (syncing) return '本地 · 同步中…';
    let tStr = '';
    if (meta?.generated_at) {
      const d = new Date(meta.generated_at);
      if (!Number.isNaN(d.getTime())) {
        tStr = ` · 更新于 ${new Intl.DateTimeFormat(undefined, {
          hour: '2-digit',
          minute: '2-digit',
          hour12: false,
        }).format(d)}`;
      }
    }
    return `本地 · 只读${tStr}`;
  }, [stopped, syncing, meta?.generated_at]);

  const ownColor = useMemo(() => {
    if (!teamUsage) return null;
    return effectiveTeamMemberColors(teamUsage).get(teamUsage.member) ?? null;
  }, [teamUsage]);

  const handleInspectById = (sessionId: string) => {
    const found =
      usageSummary.scopedConversations.find((c) => c.convo_id === sessionId) ||
      data?.conversations?.find((c) => c.convo_id === sessionId);
    if (found) setInspectedConvo(found);
  };

  const inspectedTurns = useMemo(() => {
    if (!inspectedConvo) return [];
    return turnsOfConvo(inspectedConvo, turnsStore, Boolean(data?.turns_revision));
  }, [inspectedConvo, turnsStore, data?.turns_revision]);

  return (
    <div className="flex min-h-screen bg-[var(--surface-canvas)] text-[var(--text-primary)]">
      {/* Collapsible Left Sidebar (Desktop) */}
      <aside
        aria-label="主导航"
        className={`sticky top-0 hidden h-screen shrink-0 flex-col border-r border-[var(--card-border)] bg-[var(--surface-subdock)] transition-[width] duration-200 md:flex ${
          sidebarExpanded ? 'w-56' : 'w-16'
        }`}
      >
        {sidebarExpanded ? (
          <div className="flex h-14 items-center justify-between border-b border-[var(--border-hairline)] px-3.5">
            <div className="flex min-w-0 items-center gap-2.5">
              <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-blue-600 text-white shadow-xs dark:bg-sky-500">
                <Activity className="h-4 w-4" />
              </div>
              <div className="min-w-0">
                <div className="truncate text-sm font-bold tracking-tight text-slate-900 dark:text-white">
                  Antigravity
                </div>
                <div className="truncate text-[11px] text-slate-500 dark:text-slate-400">用量与额度看板</div>
              </div>
            </div>
            <button
              type="button"
              onClick={toggleSidebar}
              title="收起侧栏"
              aria-label="收起侧栏"
              className="cursor-pointer rounded-md p-1 text-slate-500 hover:bg-slate-200/70 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-white"
            >
              <ChevronLeft className="h-4 w-4" />
            </button>
          </div>
        ) : (
          <div className="flex flex-col items-center gap-2 border-b border-[var(--border-hairline)] px-2 py-3">
            <button
              type="button"
              onClick={toggleSidebar}
              title="展开侧栏"
              aria-label="展开侧栏"
              className="flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-lg bg-blue-600 text-white shadow-xs transition-opacity hover:opacity-90 dark:bg-sky-500"
            >
              <Activity className="h-4 w-4" />
            </button>
            <button
              type="button"
              onClick={toggleSidebar}
              title="展开侧栏"
              aria-label="展开侧栏"
              className="flex h-7 w-10 cursor-pointer items-center justify-center rounded-md border border-[var(--border-hairline)] bg-[var(--surface-card)] text-slate-600 transition-colors hover:bg-slate-200/70 hover:text-slate-900 dark:text-slate-300 dark:hover:bg-slate-800 dark:hover:text-white"
            >
              <ChevronRight className="h-4 w-4" />
            </button>
          </div>
        )}

        <nav className="flex-1 space-y-1 p-2.5" role="tablist">
          {NAV_ITEMS.map((item) => {
            const Icon = item.icon;
            const active = activeTab === item.id;
            return (
              <button
                key={item.id}
                id={item.domId}
                type="button"
                role="tab"
                aria-selected={active}
                title={sidebarExpanded ? undefined : item.label}
                onClick={() => switchTab(item.id)}
                className={`flex w-full cursor-pointer items-center gap-3 rounded-lg px-3 py-2.5 text-sm font-medium transition-colors ${
                  active
                    ? 'bg-blue-600 text-white shadow-xs dark:bg-sky-500/20 dark:text-sky-300'
                    : 'text-slate-600 hover:bg-slate-200/60 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-slate-800/70 dark:hover:text-slate-100'
                } ${sidebarExpanded ? '' : 'justify-center px-0'}`}
              >
                <Icon className="h-4 w-4 shrink-0" />
                {sidebarExpanded && <span className="truncate">{item.label}</span>}
                {sidebarExpanded && item.badge && (
                  <span
                    className={`ml-auto rounded-full px-2 py-0.5 text-[10px] font-semibold ${
                      active
                        ? 'bg-white/20 text-white dark:bg-sky-400/20 dark:text-sky-200'
                        : 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
                    }`}
                  >
                    {item.badge}
                  </span>
                )}
              </button>
            );
          })}
        </nav>

        <div className="space-y-2 border-t border-[var(--border-hairline)] p-2.5">
          {/* Currency Toggle */}
          {sidebarExpanded ? (
            <div className="grid grid-cols-2 gap-1 rounded-lg border border-[var(--card-border)] bg-[var(--surface-card)] p-0.5">
              {(['USD', 'GBP'] as const).map((c) => (
                <button
                  key={c}
                  type="button"
                  onClick={() => applyCurrency(c)}
                  className={`cursor-pointer rounded-md py-1 text-xs font-semibold transition-colors ${
                    currency === c
                      ? 'bg-blue-600 text-white dark:bg-sky-500'
                      : 'text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-white'
                  }`}
                >
                  {c === 'USD' ? '$ USD' : '£ GBP'}
                </button>
              ))}
            </div>
          ) : (
            <button
              type="button"
              onClick={() => applyCurrency(currency === 'USD' ? 'GBP' : 'USD')}
              title={`切换币种（当前 ${currency}）`}
              className="flex w-full cursor-pointer items-center justify-center rounded-lg border border-[var(--card-border)] bg-[var(--surface-card)] py-1.5 text-xs font-bold text-slate-700 dark:text-slate-200"
            >
              {currency === 'USD' ? '$' : '£'}
            </button>
          )}

          {/* Theme Toggle */}
          {sidebarExpanded ? (
            <div className="grid grid-cols-2 gap-1 rounded-lg border border-[var(--card-border)] bg-[var(--surface-card)] p-0.5">
              <button
                type="button"
                onClick={() => applyTheme('dark')}
                className={`inline-flex cursor-pointer items-center justify-center gap-1 rounded-md py-1 text-xs font-semibold ${
                  theme === 'dark'
                    ? 'bg-blue-600 text-white dark:bg-sky-500 dark:text-white'
                    : 'text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-white'
                }`}
              >
                <Moon className="h-3.5 w-3.5" />
                深色
              </button>
              <button
                type="button"
                onClick={() => applyTheme('light')}
                className={`inline-flex cursor-pointer items-center justify-center gap-1 rounded-md py-1 text-xs font-semibold ${
                  theme === 'light'
                    ? 'bg-blue-600 text-white'
                    : 'text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-white'
                }`}
              >
                <Sun className="h-3.5 w-3.5" />
                浅色
              </button>
            </div>
          ) : (
            <button
              type="button"
              onClick={() => applyTheme(theme === 'dark' ? 'light' : 'dark')}
              title={theme === 'dark' ? '切换浅色模式' : '切换深色模式'}
              className="flex w-full cursor-pointer items-center justify-center rounded-lg border border-[var(--card-border)] bg-[var(--surface-card)] py-1.5 text-slate-700 dark:text-slate-200"
            >
              {theme === 'dark' ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
            </button>
          )}
        </div>
      </aside>

      {/* Main Content Area */}
      <div className="flex min-w-0 flex-1 flex-col pb-16 md:pb-0">
        <div className="mx-auto w-full max-w-[1440px] px-4 py-5 sm:px-6">
          {isDemo && (
            <div className="mb-4 rounded-xl border border-amber-500/30 border-l-4 border-l-amber-500 bg-amber-500/10 px-4 py-2.5 text-xs text-amber-800 dark:text-amber-200">
              <strong className="mr-2">交互演示模式</strong>
              当前展示为演示数据集。
            </div>
          )}

          {/* Header Bar */}
          <header className="mb-5 flex flex-wrap items-center justify-between gap-3 border-b border-[var(--card-border)] pb-3.5">
            <div>
              <h1 className="text-lg font-bold tracking-tight text-slate-900 sm:text-xl dark:text-white">
                {NAV_ITEMS.find((n) => n.id === activeTab)?.label || '用量与额度看板'}
              </h1>
            </div>

            <div className="flex flex-wrap items-center gap-2">
              <span className="inline-flex items-center gap-1.5 rounded-lg border border-[var(--card-border)] bg-[var(--surface-card)] px-2.5 py-1 text-xs font-medium text-slate-600 dark:text-slate-300">
                <span
                  className={`h-2 w-2 rounded-full ${
                    stopped ? 'bg-rose-500' : syncing ? 'animate-pulse bg-amber-500' : 'bg-emerald-500'
                  }`}
                />
                {freshnessText}
              </span>

              <button
                type="button"
                disabled={syncing || stopped}
                onClick={handleManualSync}
                title="立即同步数据"
                className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border border-[var(--card-border)] bg-[var(--surface-card)] px-2.5 py-1 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-50 disabled:opacity-50 dark:text-slate-200 dark:hover:bg-slate-800"
              >
                <RefreshCw className={`h-3.5 w-3.5 ${syncing ? 'animate-spin' : ''}`} />
                <span className="hidden sm:inline">同步</span>
              </button>

              {teamUsage && (
                <button
                  type="button"
                  onClick={() => setProfileModalOpen(true)}
                  className="inline-flex max-w-[180px] cursor-pointer items-center gap-1.5 rounded-lg border border-[var(--card-border)] bg-[var(--surface-card)] px-2.5 py-1 text-xs font-semibold text-slate-700 transition-colors hover:bg-slate-50 dark:text-slate-200 dark:hover:bg-slate-800"
                >
                  <span
                    className="h-2.5 w-2.5 shrink-0 rounded-xs border border-black/20"
                    style={{ backgroundColor: ownColor || '#3b82f6' }}
                  />
                  <span className="truncate">{teamUsage.nickname}</span>
                </button>
              )}

              {/* Overflow ... Menu */}
              <div ref={overflowRef} className="relative">
                <button
                  type="button"
                  aria-label="更多设置"
                  aria-expanded={overflowOpen}
                  onClick={() => {
                    const next = !overflowOpen;
                    setOverflowOpen(next);
                    if (next && isLocalLiveHost()) {
                      void refreshTeamUsage();
                      void getAutostart().then((st) => st && setAutostart(st));
                      void getUpdateStatus().then((st) => st && setUpdateInfo(st));
                    }
                  }}
                  className="inline-flex cursor-pointer items-center justify-center rounded-lg border border-[var(--card-border)] bg-[var(--surface-card)] p-1.5 text-slate-600 hover:bg-slate-50 dark:text-slate-300 dark:hover:bg-slate-800"
                >
                  <MoreHorizontal className="h-4 w-4" />
                </button>

                {overflowOpen && (
                  <div className="absolute right-0 z-50 mt-2 w-64 space-y-2.5 rounded-xl border border-[var(--card-border)] bg-[var(--surface-overlay)] p-3 shadow-xl">
                    {/* Family Group Switcher */}
                    {teamUsage?.groups && teamUsage.groups.length >= 2 && (
                      <div className="space-y-1.5 border-b border-[var(--border-hairline)] pb-2.5">
                        <div className="text-[11px] font-bold uppercase tracking-wider text-slate-500 dark:text-slate-400">
                          我的上报归属组
                        </div>
                        <div role="radiogroup" aria-label="选择我的上报归属组" className="space-y-1">
                          {teamUsage.groups.map((g) => {
                            const active = (teamUsage.own_group || teamUsage.group || teamUsage.groups![0].id) === g.id;
                            return (
                              <button
                                key={g.id}
                                type="button"
                                role="radio"
                                aria-checked={active}
                                disabled={teamGroupSaving}
                                onClick={() => !active && handleSwitchGroup(g.id, g.name)}
                                className={`flex w-full cursor-pointer items-center justify-between rounded-lg border px-2.5 py-1.5 text-xs font-medium transition-colors ${
                                  active
                                    ? 'border-blue-500 bg-blue-500/10 text-blue-700 dark:border-sky-400 dark:text-sky-300'
                                    : 'border-[var(--card-border)] text-slate-700 hover:bg-slate-50 dark:text-slate-200 dark:hover:bg-slate-800'
                                }`}
                              >
                                <span className="truncate">{g.name}</span>
                                {active && <Check className="h-3.5 w-3.5 shrink-0" />}
                              </button>
                            );
                          })}
                        </div>
                        {teamGroupStatus && (
                          <p className="text-[11px] text-slate-500 dark:text-slate-400">{teamGroupStatus}</p>
                        )}
                      </div>
                    )}

                    {/* Autostart Toggle */}
                    {autostart?.supported && (
                      <div className="space-y-1">
                        <label className="flex cursor-pointer items-center justify-between rounded-lg border border-[var(--card-border)] px-2.5 py-1.5 text-xs font-medium text-slate-700 dark:text-slate-200">
                          <span>开机自启动</span>
                          <input
                            type="checkbox"
                            disabled={autostartSaving}
                            checked={Boolean(autostart.enabled)}
                            onChange={(e) => handleToggleAutostart(e.target.checked)}
                            className="h-4 w-4 accent-blue-600"
                          />
                        </label>
                        {autostartStatus && (
                          <p className="text-[11px] text-slate-500 dark:text-slate-400">{autostartStatus}</p>
                        )}
                      </div>
                    )}

                    {/* Update Status */}
                    {updateInfo && (updateInfo.message || updateInfo.version || updateInfo.current) && (
                      <div className="rounded-lg bg-slate-100 px-2.5 py-1.5 text-[11px] text-slate-600 dark:bg-slate-800 dark:text-slate-300">
                        <div className="font-semibold">版本与更新状态</div>
                        <div className="mt-0.5">
                          {updateInfo.message ||
                            (updateInfo.version ? `当前版本 ${updateInfo.version}` : `版本 #${updateInfo.current}`)}
                        </div>
                      </div>
                    )}

                    {/* Mobile Theme & Currency */}
                    <div className="grid grid-cols-2 gap-1.5 md:hidden">
                      <button
                        type="button"
                        onClick={() => applyCurrency(currency === 'USD' ? 'GBP' : 'USD')}
                        className="cursor-pointer rounded-lg border border-[var(--card-border)] py-1.5 text-xs font-semibold"
                      >
                        币种：{currency}
                      </button>
                      <button
                        type="button"
                        onClick={() => applyTheme(theme === 'dark' ? 'light' : 'dark')}
                        className="cursor-pointer rounded-lg border border-[var(--card-border)] py-1.5 text-xs font-semibold"
                      >
                        {theme === 'dark' ? '切浅色' : '切深色'}
                      </button>
                    </div>

                    {/* Stop Background Sync */}
                    {isLocalLiveHost() && !isDemo && (
                      <div className="space-y-1 border-t border-[var(--border-hairline)] pt-2">
                        <button
                          type="button"
                          disabled={stopped}
                          onClick={handleStopDashboard}
                          className="flex w-full cursor-pointer items-center justify-center gap-1.5 rounded-lg border border-rose-500/35 bg-rose-500/10 px-2.5 py-1.5 text-xs font-semibold text-rose-700 hover:bg-rose-500/20 disabled:opacity-50 dark:text-rose-300"
                        >
                          <Power className="h-3.5 w-3.5" />
                          停止后台同步
                        </button>
                        {stopMessage && (
                          <p className="text-[11px] text-slate-500 dark:text-slate-400">{stopMessage}</p>
                        )}
                      </div>
                    )}
                  </div>
                )}
              </div>
            </div>
          </header>

          {/* Active Tab View */}
          <main>
            {activeTab === 'overview' && (
              <OverviewTab
                data={data}
                turnsStore={turnsStore}
                turnsLoading={turnsLoading}
                turnsError={turnsError}
                teamUsage={teamUsage}
                teamEnabled={teamEnabled}
                scope={overviewScope}
                onScopeChange={(next) => {
                  setOverviewScope(next);
                  if (next === 'family') void refreshTeamUsage();
                }}
                peekGroup={peekGroup}
                onPeekGroupChange={handlePeekGroupChange}
                dark={theme === 'dark'}
                currency={currency}
                gbpRate={gbpRate}
                stopped={stopped}
                syncing={syncing}
                now={now}
                onRefresh={handleManualSync}
                onOpenProfile={teamUsage ? () => setProfileModalOpen(true) : undefined}
              />
            )}

            {activeTab === 'usage' && (
              <UsageTab
                data={data}
                filters={usageFilters}
                workspaceOptions={workspaceOptions}
                modelOptions={modelOptions}
                filteredRows={filteredCallRows}
                summary={usageSummary}
                windowLabelText={usageWindowText}
                unavailable={usageUnavailable}
                currency={currency}
                gbpRate={gbpRate}
                onFilterChange={(patch) => setUsageFilters((prev) => ({ ...prev, ...patch }))}
                onFilterReset={() => setUsageFilters(DEFAULT_USAGE_FILTERS)}
                onExportCsv={() => exportCallsToCsv(filteredCallRows)}
                onInspectSession={(c) => setInspectedConvo(c)}
              />
            )}

            {activeTab === 'calls' && (
              <CallsTab
                filters={usageFilters}
                workspaceOptions={workspaceOptions}
                modelOptions={modelOptions}
                rows={filteredCallRows}
                windowLabelText={usageWindowText}
                unavailable={usageUnavailable}
                currency={currency}
                gbpRate={gbpRate}
                onFilterChange={(patch) => setUsageFilters((prev) => ({ ...prev, ...patch }))}
                onFilterReset={() => setUsageFilters(DEFAULT_USAGE_FILTERS)}
                onExportCsv={() => exportCallsToCsv(filteredCallRows)}
                onSessionClick={handleInspectById}
              />
            )}

            {activeTab === 'rates' && (
              <RatesTab
                pricingModels={data?.pricing_models}
                currency={currency}
                gbpRate={gbpRate}
              />
            )}

            {activeTab === 'settings' && (
              <SettingsTab
                onSettingsSaved={(res) => {
                  if (res.settings.telemetry.team_enabled) {
                    setTeamEnabled(true);
                    teamRevRef.current = undefined;
                    setTimeout(() => {
                      void refreshTeamUsage();
                    }, 300);
                  }
                  void loadFullTelemetry();
                }}
              />
            )}
          </main>
        </div>
      </div>

      {/* Mobile Bottom Navigation */}
      <nav
        aria-label="移动端导航"
        className="fixed inset-x-0 bottom-0 z-40 grid grid-cols-5 border-t border-[var(--card-border)] bg-[var(--surface-card)] md:hidden"
      >
        {NAV_ITEMS.map((item) => {
          const Icon = item.icon;
          const active = activeTab === item.id;
          return (
            <button
              key={item.id}
              type="button"
              onClick={() => switchTab(item.id)}
              className={`flex flex-col items-center gap-0.5 py-2 text-[11px] font-medium ${
                active ? 'text-blue-600 dark:text-sky-400' : 'text-slate-500 dark:text-slate-400'
              }`}
            >
              <Icon className="h-4 w-4" />
              <span>{item.label}</span>
            </button>
          );
        })}
      </nav>

      {/* Slide-over Turn-by-Turn Inspector Drawer */}
      <TurnInspectorDrawer
        convo={inspectedConvo}
        turns={inspectedTurns}
        pricing={data?.pricing_models || {}}
        currency={currency}
        gbpRate={gbpRate}
        onClose={() => setInspectedConvo(null)}
      />

      {/* Team Nickname & Color Modal */}
      <TeamProfileModal
        open={profileModalOpen}
        initialNickname={teamUsage?.nickname || ''}
        initialColor={teamUsage?.color}
        onClose={() => setProfileModalOpen(false)}
        onSave={handleSaveProfile}
      />
    </div>
  );
}
export default App;

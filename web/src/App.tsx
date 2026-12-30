import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Activity,
  BarChart3,
  Check,
  ChevronRight,
  Moon,
  Power,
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
  UpdateStatusPayload,
  UsageSubTab,
} from './types/telemetry';
import {
  applyUpdate,
  checkForUpdate,
  fetchAndroidPricingData,
  fetchMeta,
  fetchSettings,
  fetchTelemetryData,
  fetchTurnsData,
  getAutostart,
  getSyncStatus,
  getTeamUsage,
  getUpdateStatus,
  importTeamBundle,
  isLocalLiveHost,
  postAutostart,
  postStopDashboard,
  postTeamUsage,
  postTheme,
  triggerSync,
} from './lib/api';
import { getPendingAndroidBundle, isAndroidApp } from './lib/androidBridge';
import {
  TEAM_ALL_GROUPS_ID,
  collectAllCallRows,
  effectiveTeamMemberColors,
  exportCallsToCsv,
  filterCallRows,
  normalizeSwarmWorkspaces,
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
import { RatesTab } from './components/RatesTab';
import { SettingsTab } from './components/SettingsTab';
import { TurnInspectorDrawer } from './components/TurnInspectorDrawer';
import { TeamProfileModal } from './components/TeamProfileModal';
import { UpdateBanner, isUpdateBusyState } from './components/UpdateBanner';

const DEFAULT_USAGE_FILTERS: UsageFilterValues = {
  range: 'all',
  startDate: '',
  endDate: '',
  workspace: 'all',
  model: 'all',
  hierarchy: 'all',
  search: '',
};

const NAV_ITEMS: { id: TabId; domId: string; hash: string; label: string; icon: typeof Activity }[] = [
  { id: 'overview', domId: 'tab-now', hash: '#/now', label: '实时概览', icon: Activity },
  { id: 'usage', domId: 'tab-sessions', hash: '#/sessions', label: '使用记录', icon: BarChart3 },
  { id: 'rates', domId: 'tab-rates', hash: '#/rates', label: '模型价格', icon: Tag },
  { id: 'settings', domId: 'tab-settings', hash: '#/settings', label: '设置', icon: Settings },
];

const ANDROID_NAV_ITEMS: { id: TabId; domId: string; hash: string; label: string; icon: typeof Activity }[] = [
  { id: 'overview', domId: 'tab-now', hash: '#/now', label: '家庭组', icon: Activity },
  { id: 'rates', domId: 'tab-rates', hash: '#/rates', label: '模型价格', icon: Tag },
  { id: 'settings', domId: 'tab-settings', hash: '#/settings', label: '设置', icon: Settings },
];

const VISIBILITY_AUTO_SYNC_THROTTLE_MS = 45_000;
const META_POLL_INTERVAL_MS = 5_000;
const TEAM_POLL_INTERVAL_MS = 15_000;
const UPDATE_REFRESH_INTERVAL_MS = 10 * 60 * 1000;
const UPDATE_BUSY_POLL_MS = 500;
const RESTART_INITIAL_WAIT_MS = 1500;
const RESTART_PROBE_INTERVAL_MS = 1000;

interface RefreshTeamOptions {
  overrideGroup?: string;
  force?: boolean;
  switching?: boolean;
  local?: boolean;
}

function dataRequiresExternalTurns(d: TelemetryData | null): boolean {
  if (!d) return false;
  return Boolean(
    d.turns_revision ||
      (d.conversations?.length && d.conversations.every((c) => !c.turns?.length)),
  );
}

function parseRouteFromHash(rawHash: string): { tab: TabId; subTab?: UsageSubTab } | null {
  const slug = rawHash.replace(/^#\/?/, '').split('/')[0].trim().toLowerCase();
  if (!slug) return null;
  if (slug === 'settings' || slug === 'tab-settings') return { tab: 'settings' };
  if (slug === 'now' || slug === 'overview' || slug === 'tab-now') return { tab: 'overview' };
  if (slug === 'sessions' || slug === 'usage' || slug === 'tab-sessions') return { tab: 'usage' };
  if (slug === 'calls' || slug === 'tab-calls') return { tab: 'usage', subTab: 'calls' };
  if (slug === 'rates' || slug === 'tab-rates') return { tab: 'rates' };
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

const isTabId = isOneOf(['overview', 'usage', 'rates', 'settings'] as const);
const isUsageSubTab = isOneOf(['calls', 'sessions', 'diagnostics'] as const);
const isCurrencyMode = isOneOf(['USD', 'GBP'] as const);
const isOverviewScope = isOneOf(['personal', 'family'] as const);
const isUsageRange = isOneOf([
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
  'custom',
] as const);
const isHierarchy = isOneOf(['all', 'main_only', 'subagents_only'] as const);

type PersistedUsageFilters = Omit<UsageFilterValues, 'search'>;

function migrateLegacyRange(value: unknown): UsageFilterValues['range'] | null {
  if (value === '24h') return 'last24Hours';
  if (value === '7d') return '7days';
  return isUsageRange(value) ? value : null;
}

function readInitialUsageFilters(): UsageFilterValues {
  try {
    const raw = window.localStorage.getItem(`${PREF_PREFIX}usage_filters`);
    if (raw) {
      const parsed = JSON.parse(raw) as Record<string, unknown>;
      const migratedRange = migrateLegacyRange(parsed.range);
      if (
        migratedRange &&
        typeof parsed.startDate === 'string' &&
        typeof parsed.endDate === 'string' &&
        typeof parsed.workspace === 'string' &&
        typeof parsed.model === 'string' &&
        isHierarchy(parsed.hierarchy)
      ) {
        return {
          range: migratedRange,
          startDate: parsed.startDate,
          endDate: parsed.endDate,
          workspace: parsed.workspace,
          model: parsed.model,
          hierarchy: parsed.hierarchy,
          search: '',
        };
      }
    }
  } catch {
    // ignore
  }
  return { ...DEFAULT_USAGE_FILTERS };
}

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
  const fromHash = parseRouteFromHash(window.location.hash);
  if (fromHash) return fromHash.tab;
  const stored = readStored<string | null>(`${PREF_PREFIX}active_tab`, null, (v): v is string | null =>
    typeof v === 'string',
  );
  if (stored === 'calls') return 'usage';
  if (stored && isTabId(stored)) return stored;
  try {
    const legacy = localStorage.getItem('antigravity_active_tab_v2');
    if (legacy === 'calls') return 'usage';
    if (legacy && isTabId(legacy)) return legacy;
  } catch {
    // ignore
  }
  return 'overview';
}

function getInitialUsageSubTab(): UsageSubTab {
  const fromHash = parseRouteFromHash(window.location.hash);
  if (fromHash?.subTab) return fromHash.subTab;
  const stored = readStored<UsageSubTab | null>(`${PREF_PREFIX}usage_subtab_v2`, null, (v): v is UsageSubTab | null =>
    isUsageSubTab(v),
  );
  return stored ?? 'calls';
}

export function App() {
  const androidMode = isAndroidApp();
  const navItems = androidMode ? ANDROID_NAV_ITEMS : NAV_ITEMS;

  const [theme, setTheme] = useState<ThemeMode>(getInitialTheme);
  const [currency, setCurrency] = useState<CurrencyMode>(getInitialCurrency);
  const [activeTab, setActiveTab] = useState<TabId>(() => {
    const initial = getInitialTab();
    return androidMode && initial === 'usage' ? 'overview' : initial;
  });
  const [usageSubTab, setUsageSubTab] = useState<UsageSubTab>(getInitialUsageSubTab);
  const [sidebarExpanded, setSidebarExpanded] = useState<boolean>(getInitialSidebarExpanded);

  const [data, setData] = useState<TelemetryData | null>(null);
  const [meta, setMeta] = useState<TelemetryMeta | null>(null);
  const [turnsStore, setTurnsStore] = useState<TurnsStore | null>(null);
  const [turnsLoading, setTurnsLoading] = useState(false);
  const [turnsError, setTurnsError] = useState(false);

  const [overviewScope, setOverviewScope] = usePersistedState<OverviewScope>(
    `${PREF_PREFIX}overview_scope`,
    androidMode ? 'family' : 'personal',
    isOverviewScope,
  );
  const effectiveScope: OverviewScope = androidMode ? 'family' : overviewScope;
  const [peekGroup, setPeekGroup] = usePersistedState<string>(
    `${PREF_PREFIX}peek_group`,
    '',
    isString,
  );
  const [usageFilters, setUsageFilters] = useState<UsageFilterValues>(readInitialUsageFilters);
  const [inspectedConvo, setInspectedConvo] = useState<TelemetryConversation | null>(null);

  const [syncing, setSyncing] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [stopped, setStopped] = useState(false);
  const [stopMessage, setStopMessage] = useState('');
  const [bundleToast, setBundleToast] = useState<{ kind: 'ok' | 'err'; text: string } | null>(null);

  const [teamEnabled, setTeamEnabled] = useState<boolean>(() => isLocalLiveHost());
  const [teamUsage, setTeamUsage] = useState<TeamUsagePayload | null>(null);
  const [teamSnapshots, setTeamSnapshots] = useState<Map<string, TeamUsagePayload>>(() => new Map());
  const [teamInFlight, setTeamInFlight] = useState(false);
  const [teamGroupSaving, setTeamGroupSaving] = useState(false);
  const [teamGroupStatus, setTeamGroupStatus] = useState('');
  const [profileModalOpen, setProfileModalOpen] = useState(false);

  const [autostart, setAutostart] = useState<AutostartState | null>(null);
  const [autostartSaving, setAutostartSaving] = useState(false);
  const [autostartStatus, setAutostartStatus] = useState('');

  const [updateInfo, setUpdateInfo] = useState<UpdateStatusPayload | null>(null);
  const [updateDismissedVersion, setUpdateDismissedVersion] = useState<string | null>(null);
  const [updateChecking, setUpdateChecking] = useState(false);
  const [updateApplying, setUpdateApplying] = useState(false);
  const [updateAttempted, setUpdateAttempted] = useState(false);
  const [overflowOpen, setOverflowOpen] = useState(false);
  const [visibilityTick, setVisibilityTick] = useState(0);

  const overflowRef = useRef<HTMLDivElement>(null);
  const lastShaRef = useRef<string | null>(null);
  const lastRevisionRef = useRef<string | number | null>(null);
  const lastGeneratedAtRef = useRef<string | null>(null);
  const hasDataRef = useRef(false);
  const loadedTurnsRevRef = useRef<string | null>(null);
  const turnsInFlightRevRef = useRef<string | null>(null);
  const failedTurnsRevRef = useRef<string | null>(null);
  const teamRevMapRef = useRef<Map<string, string>>(new Map());
  const teamUsageRef = useRef<TeamUsagePayload | null>(null);
  const teamSnapshotsRef = useRef<Map<string, TeamUsagePayload>>(new Map());
  const teamInFlightCountRef = useRef(0);
  const teamRequestSeqRef = useRef(0);
  const teamMountedRef = useRef(false);
  const lastAutoSyncRef = useRef<number>(0);

  const needsTurns =
    !androidMode &&
    (activeTab === 'usage' ||
      (activeTab === 'overview' && effectiveScope === 'personal') ||
      inspectedConvo !== null);
  const isFamilyOverviewVisible = androidMode
    ? activeTab === 'overview'
    : activeTab === 'overview' && effectiveScope === 'family';

  const activeTabRef = useRef<TabId>(activeTab);
  const effectiveScopeRef = useRef<OverviewScope>(effectiveScope);
  const peekGroupRef = useRef<string>(peekGroup);
  const needsTurnsRef = useRef<boolean>(needsTurns);

  activeTabRef.current = activeTab;
  effectiveScopeRef.current = effectiveScope;
  peekGroupRef.current = peekGroup;
  needsTurnsRef.current = needsTurns;
  hasDataRef.current = data !== null;
  teamUsageRef.current = teamUsage;
  teamSnapshotsRef.current = teamSnapshots;

  const gbpRate = data?.summary?.gbp_per_usd ?? 0.79;
  const isDemo = Boolean(data?.summary?.is_demo);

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
      if (androidMode || localMeta || isLocalLiveHost()) {
        void postTheme(next);
      }
    }
  }, [androidMode]);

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

  const handleUsageSubTabChange = useCallback((next: UsageSubTab) => {
    setUsageSubTab(next);
    writeStored(`${PREF_PREFIX}usage_subtab_v2`, next);
  }, []);

  const switchTab = useCallback(
    (tab: TabId, updateHash = true) => {
      const safeTab = androidMode && tab === 'usage' ? 'overview' : tab;
      setActiveTab(safeTab);
      writeStored(`${PREF_PREFIX}active_tab`, safeTab);
      try {
        if (updateHash) {
          const nav = navItems.find((item) => item.id === safeTab);
          const nextHash = nav ? nav.hash : `#/${safeTab}`;
          if (window.location.hash !== nextHash) {
            window.history.replaceState(null, '', nextHash);
          }
        }
      } catch {
        // ignore
      }
    },
    [androidMode, navItems],
  );

  useEffect(() => {
    const onHashChange = () => {
      const route = parseRouteFromHash(window.location.hash);
      if (!route) return;
      switchTab(route.tab, false);
      if (route.subTab) handleUsageSubTabChange(route.subTab);
    };
    window.addEventListener('hashchange', onHashChange);
    return () => window.removeEventListener('hashchange', onHashChange);
  }, [switchTab, handleUsageSubTabChange]);

  const toggleSidebar = useCallback(() => {
    setSidebarExpanded((prev) => {
      const next = !prev;
      writeStored(`${PREF_PREFIX}sidebar_expanded`, next);
      return next;
    });
  }, []);

  // P1.6 / R41: Ctrl+B / Cmd+B sidebar toggle shortcut (ignoring repeat and editable inputs via composedPath)
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (!(e.ctrlKey || e.metaKey) || e.altKey || e.shiftKey) return;
      if (e.key.toLowerCase() !== 'b') return;
      const rawTarget = (typeof e.composedPath === 'function' ? e.composedPath()[0] : null) ?? e.target;
      const target = rawTarget instanceof HTMLElement ? rawTarget : null;
      if (
        target &&
        (target.tagName === 'INPUT' ||
          target.tagName === 'TEXTAREA' ||
          target.tagName === 'SELECT' ||
          target.isContentEditable)
      ) {
        return;
      }
      e.preventDefault();
      if (!e.repeat) toggleSidebar();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [toggleSidebar]);

  // Sync document.title with active page
  const activePageTitle = navItems.find((n) => n.id === activeTab)?.label || '用量看板';
  useEffect(() => {
    document.title = `${activePageTitle} · Antigravity 用量看板`;
  }, [activePageTitle]);

  useEffect(() => {
    const { search: _ignored, ...persistable } = usageFilters;
    writeStored<PersistedUsageFilters>(`${PREF_PREFIX}usage_filters`, persistable);
  }, [usageFilters]);

  const ensureTurnsLoaded = useCallback(
    async (targetData: TelemetryData | null, force = false) => {
      if (androidMode || !targetData || !dataRequiresExternalTurns(targetData)) return;
      const revKey =
        targetData.turns_revision || lastShaRef.current || String(lastRevisionRef.current ?? 'initial');
      if (!force) {
        if (
          loadedTurnsRevRef.current === revKey ||
          turnsInFlightRevRef.current === revKey ||
          failedTurnsRevRef.current === revKey
        ) {
          return;
        }
      }
      turnsInFlightRevRef.current = revKey;
      failedTurnsRevRef.current = null;
      setTurnsLoading(true);
      setTurnsError(false);
      const loadedTurns = await fetchTurnsData(targetData.turns_revision);
      if (turnsInFlightRevRef.current !== revKey) return;
      turnsInFlightRevRef.current = null;
      setTurnsLoading(false);
      if (loadedTurns) {
        loadedTurnsRevRef.current = revKey;
        setTurnsStore(loadedTurns);
      } else {
        failedTurnsRevRef.current = revKey;
        setTurnsError(true);
      }
    },
    [androidMode],
  );

  // Lazily load turns.json as soon as personal overview / usage tab / turn inspector needs it
  useEffect(() => {
    if (needsTurns && data) {
      void ensureTurnsLoaded(data);
    }
  }, [needsTurns, data, ensureTurnsLoaded]);

  // Load lightweight telemetry payload (with P0.5 swarm normalization) and defer turns.json when unneeded
  const loadFullTelemetry = useCallback(
    async (forceTurns = false) => {
      const [latestMeta, latestData] = await Promise.all([fetchMeta(), fetchTelemetryData()]);
      if (latestMeta) {
        const metaChanged =
          latestMeta.payload_sha1 !== lastShaRef.current ||
          latestMeta.revision !== lastRevisionRef.current ||
          (latestMeta.generated_at ?? null) !== lastGeneratedAtRef.current;
        lastShaRef.current = latestMeta.payload_sha1 ?? null;
        lastRevisionRef.current = latestMeta.revision ?? null;
        lastGeneratedAtRef.current = latestMeta.generated_at ?? null;
        if (metaChanged) setMeta(latestMeta);
      }
      if (latestData) {
        normalizeSwarmWorkspaces(latestData);
        setData(latestData);
        if (needsTurnsRef.current) {
          await ensureTurnsLoaded(latestData, forceTurns);
        }
      }
    },
    [ensureTurnsLoaded],
  );

  const mergeTeamPayload = useCallback(
    (prev: TeamUsagePayload | null, incoming: TeamUsagePayload): TeamUsagePayload => {
      const hasSnap = Array.isArray(incoming.rows) || Array.isArray(incoming.hourly);
      const sameGroup = !prev || prev.group === incoming.group;
      const base = sameGroup ? prev : null;
      return {
        ...base,
        ...incoming,
        hourly: hasSnap ? incoming.hourly : base?.hourly,
        rows: hasSnap ? incoming.rows : base?.rows,
        cycle_splits: hasSnap ? incoming.cycle_splits : base?.cycle_splits,
        member_colors: hasSnap ? incoming.member_colors : base?.member_colors,
        account_quota: hasSnap ? incoming.account_quota : base?.account_quota,
        groups: incoming.groups ?? prev?.groups ?? null,
      };
    },
    [],
  );

  const rememberSnapshot = useCallback((snap: TeamUsagePayload) => {
    if (!snap.group || (!Array.isArray(snap.rows) && !Array.isArray(snap.hourly))) return;
    if (snap.revision) {
      teamRevMapRef.current.set(snap.group, snap.revision);
    }
    setTeamSnapshots((prev) => {
      const next = new Map(prev);
      next.set(snap.group!, snap);
      return next;
    });
  }, []);

  const refreshTeamUsage = useCallback(
    async (options?: RefreshTeamOptions) => {
      if (!teamEnabled || stopped) return;
      const force = Boolean(options?.force);
      const switching = Boolean(options?.switching);
      if (document.hidden && !force) return;

      const familyVisible = androidMode
        ? activeTabRef.current === 'overview'
        : activeTabRef.current === 'overview' && effectiveScopeRef.current === 'family';
      const localOnly = !androidMode && (Boolean(options?.local) || !familyVisible);

      if (
        !androidMode &&
        localOnly &&
        teamUsageRef.current &&
        !force &&
        !switching &&
        !options?.local &&
        activeTabRef.current !== 'settings'
      ) {
        return;
      }
      if (teamInFlightCountRef.current > 0 && !force && !switching) return;

      const targetGroup = localOnly
        ? ''
        : options?.overrideGroup !== undefined
          ? options.overrideGroup
          : peekGroupRef.current;
      const curUsage = teamUsageRef.current;
      const groups = curUsage?.groups ?? [];
      const ownGroup = curUsage?.own_group || curUsage?.group || groups[0]?.id || '';
      const seq = ++teamRequestSeqRef.current;
      let shouldFollowAllGroups = false;

      teamInFlightCountRef.current += 1;
      setTeamInFlight(true);
      try {
        // P0.1: All-groups mode fetches every group in parallel
        if (!localOnly && targetGroup === TEAM_ALL_GROUPS_ID && groups.length > 1) {
          try {
            const results = await Promise.all(
              groups.map(async (g) => {
                const rev = force ? undefined : teamRevMapRef.current.get(g.id);
                const queryGroup = g.id === ownGroup ? undefined : g.id;
                const res = await getTeamUsage(rev, queryGroup, force, false);
                return { group: g, res };
              }),
            );
            if (seq !== teamRequestSeqRef.current) return;
            if (results.some((r) => r.res.status === 404)) {
              setTeamEnabled(false);
              return;
            }
            for (const { group, res } of results) {
              if (res.data) {
                const prevSnap = teamSnapshotsRef.current.get(group.id) ?? null;
                const merged = mergeTeamPayload(prevSnap, res.data);
                rememberSnapshot(merged);
                if (group.id === ownGroup) {
                  setTeamUsage(merged);
                }
              }
            }
          } catch {
            // keep last snapshots
          }
          return;
        }

        try {
          const isUnresolvedAll = !localOnly && targetGroup === TEAM_ALL_GROUPS_ID;
          const effectiveKey = isUnresolvedAll ? ownGroup || '__own__' : targetGroup || ownGroup || '__own__';
          const knownRev = localOnly || force ? undefined : teamRevMapRef.current.get(effectiveKey);
          const queryGroup =
            localOnly || isUnresolvedAll
              ? undefined
              : targetGroup && targetGroup !== ownGroup
                ? targetGroup
                : undefined;
          const res = await getTeamUsage(knownRev, queryGroup, force, localOnly);
          if (seq !== teamRequestSeqRef.current) return;
          if (res.status === 304) return;
          if (res.status === 404) {
            setTeamEnabled(false);
            return;
          }
          if (res.data) {
            const groupKey = res.data.group || effectiveKey;
            const prevSnap = teamSnapshotsRef.current.get(groupKey) ?? teamUsageRef.current;
            const merged = mergeTeamPayload(prevSnap, res.data);
            if (merged.revision) {
              teamRevMapRef.current.set(groupKey, merged.revision);
            }
            setTeamUsage(merged);
            rememberSnapshot(merged);
            if (isUnresolvedAll && merged.groups && merged.groups.length > 1) {
              shouldFollowAllGroups = true;
            }
          }
        } catch {
          setTeamUsage((prev) => (prev ? { ...prev, status: '本机后台连接失败，显示上次同步的数据' } : prev));
        }
      } finally {
        teamInFlightCountRef.current = Math.max(0, teamInFlightCountRef.current - 1);
        setTeamInFlight(teamInFlightCountRef.current > 0);
      }

      if (shouldFollowAllGroups && !document.hidden) {
        void refreshTeamUsage({ overrideGroup: TEAM_ALL_GROUPS_ID, force, switching: true });
      }
    },
    [androidMode, teamEnabled, stopped, mergeTeamPayload, rememberSnapshot],
  );

  const handlePeekGroupChange = useCallback(
    (nextGroup: string) => {
      setPeekGroup(nextGroup);
      if (nextGroup && nextGroup !== TEAM_ALL_GROUPS_ID) {
        const cached = teamSnapshotsRef.current.get(nextGroup);
        if (cached) setTeamUsage(cached);
      } else if (nextGroup === '') {
        const own = teamUsageRef.current?.own_group;
        if (own && teamSnapshotsRef.current.has(own)) {
          setTeamUsage(teamSnapshotsRef.current.get(own)!);
        }
      }
    },
    [setPeekGroup],
  );

  // On-demand team usage refresh when entering family overview, switching peekGroup, or opening settings
  useEffect(() => {
    if (!teamMountedRef.current) {
      teamMountedRef.current = true;
      return;
    }
    if (!teamEnabled || stopped) return;
    if (androidMode) {
      if (activeTab === 'overview') {
        void refreshTeamUsage({ overrideGroup: peekGroup, switching: true });
      }
      return;
    }
    if (activeTab === 'overview' && effectiveScope === 'family') {
      void refreshTeamUsage({ overrideGroup: peekGroup, switching: true });
    } else if (activeTab === 'settings' && !teamUsageRef.current) {
      void refreshTeamUsage({ local: true, switching: true });
    }
  }, [androidMode, activeTab, effectiveScope, peekGroup, teamEnabled, stopped, refreshTeamUsage]);

  const handleImportAndroidBundle = useCallback(
    async (uri: string) => {
      const trimmed = uri.trim();
      if (!trimmed) return;
      try {
        const res = await importTeamBundle(trimmed, true);
        teamRevMapRef.current.clear();
        setTeamSnapshots(new Map());
        setPeekGroup('');
        setTeamEnabled(true);
        switchTab('overview');
        setBundleToast({
          kind: 'ok',
          text: res.group_applied && res.group
            ? `已导入家庭组配置并切换至「${res.group}」`
            : '已导入家庭组配置，正在同步数据…',
        });
        setTimeout(() => setBundleToast(null), 4500);
        setTimeout(() => {
          void refreshTeamUsage({ overrideGroup: '', force: true });
        }, 120);
      } catch (err) {
        setBundleToast({
          kind: 'err',
          text: err instanceof Error ? `导入失败：${err.message}` : '导入连接串失败',
        });
        setTimeout(() => setBundleToast(null), 5000);
      }
    },
    [refreshTeamUsage, setPeekGroup, switchTab],
  );

  // Initial load
  useEffect(() => {
    if (androidMode) {
      void fetchAndroidPricingData().then((pricingData) => setData(pricingData));
      void postTheme(theme);
      void fetchSettings()
        .then((res) => {
          const enabled = Boolean(res.settings.telemetry.team_url?.trim());
          setTeamEnabled(enabled);
          if (enabled) {
            void refreshTeamUsage({ force: true });
          }
        })
        .catch(() => setTeamEnabled(false));
      void getUpdateStatus().then((st) => st && setUpdateInfo(st));
      void getPendingAndroidBundle()
        .then((uri) => {
          if (uri) void handleImportAndroidBundle(uri);
        })
        .catch(() => {
          // ignore
        });
      return;
    }

    void loadFullTelemetry();
    if (isLocalLiveHost()) {
      void refreshTeamUsage();
      void getAutostart().then((st) => st && setAutostart(st));
      void getUpdateStatus().then((st) => st && setUpdateInfo(st));
      lastAutoSyncRef.current = Date.now();
      void triggerSync(false).then((st) => {
        if (st) {
          setSyncing(Boolean(st.syncing || st.queued));
          setUploading(Boolean(st.uploading));
        }
      });
    }
  }, [androidMode, loadFullTelemetry, refreshTeamUsage, handleImportAndroidBundle]);

  // Listen for Android agteam:// deep-link intents
  useEffect(() => {
    if (!androidMode) return;
    const onBundle = (event: Event) => {
      const detail = (event as CustomEvent<string>).detail;
      if (typeof detail === 'string' && detail.trim()) {
        void handleImportAndroidBundle(detail);
      }
    };
    window.addEventListener('ag-android-bundle', onBundle);
    return () => window.removeEventListener('ag-android-bundle', onBundle);
  }, [androidMode, handleImportAndroidBundle]);

  // 5s polling for meta.json changes + sync status (paused while hidden; no clock state tick)
  useEffect(() => {
    if (stopped || androidMode) return;
    const timer = setInterval(async () => {
      if (document.hidden) return;
      const latestMeta = await fetchMeta();
      if (latestMeta) {
        const shaChanged = Boolean(latestMeta.payload_sha1 && latestMeta.payload_sha1 !== lastShaRef.current);
        const revChanged = Boolean(latestMeta.revision != null && latestMeta.revision !== lastRevisionRef.current);
        const genChanged = (latestMeta.generated_at ?? null) !== lastGeneratedAtRef.current;
        if (shaChanged || revChanged || genChanged) {
          lastGeneratedAtRef.current = latestMeta.generated_at ?? null;
          setMeta(latestMeta);
        }
        if (shaChanged || revChanged || !hasDataRef.current) {
          lastShaRef.current = latestMeta.payload_sha1 ?? null;
          lastRevisionRef.current = latestMeta.revision ?? null;
          const freshData = await fetchTelemetryData();
          if (freshData) {
            normalizeSwarmWorkspaces(freshData);
            setData(freshData);
            if (needsTurnsRef.current) {
              void ensureTurnsLoaded(freshData);
            }
          }
        }
      }
      if (isLocalLiveHost()) {
        const st = await getSyncStatus();
        if (st) {
          setSyncing(Boolean(st.syncing || st.queued));
          setUploading(Boolean(st.uploading));
        }
      }
    }, META_POLL_INTERVAL_MS);
    return () => clearInterval(timer);
  }, [androidMode, stopped, ensureTurnsLoaded]);

  // Family team-usage polling (only while viewing family overview and tab is visible)
  useEffect(() => {
    if (!teamEnabled || stopped || !isFamilyOverviewVisible) return;
    const timer = setInterval(() => {
      if (!document.hidden) void refreshTeamUsage();
    }, TEAM_POLL_INTERVAL_MS);
    return () => clearInterval(timer);
  }, [teamEnabled, stopped, isFamilyOverviewVisible, refreshTeamUsage]);

  // Periodic update status refresh (every 10 min while visible)
  useEffect(() => {
    if (stopped || !isLocalLiveHost()) return;
    const timer = setInterval(() => {
      if (!document.hidden) {
        void getUpdateStatus().then((st) => st && setUpdateInfo(st));
      }
    }, UPDATE_REFRESH_INTERVAL_MS);
    return () => clearInterval(timer);
  }, [stopped]);

  // Fast 500ms polling while downloading / verifying / applying / restarting
  const updateBusy = isUpdateBusyState(updateInfo?.state);
  useEffect(() => {
    if (!updateBusy || !isLocalLiveHost()) return;
    const timer = setInterval(() => {
      void getUpdateStatus().then((st) => {
        if (st) setUpdateInfo(st);
      });
    }, UPDATE_BUSY_POLL_MS);
    return () => clearInterval(timer);
  }, [updateBusy]);

  // Auto-reload page after process restarts and /__dashboard/sync responds again
  const isRestarting = updateInfo?.state === 'restarting';
  useEffect(() => {
    if (!isRestarting || !isLocalLiveHost()) return;
    let cancelled = false;
    let probeTimer: ReturnType<typeof setInterval> | null = null;
    const startTimer = setTimeout(() => {
      if (cancelled) return;
      probeTimer = setInterval(() => {
        void getSyncStatus().then((st) => {
          if (!cancelled && st) {
            window.location.reload();
          }
        });
      }, RESTART_PROBE_INTERVAL_MS);
    }, RESTART_INITIAL_WAIT_MS);
    return () => {
      cancelled = true;
      clearTimeout(startTimer);
      if (probeTimer) clearInterval(probeTimer);
    };
  }, [isRestarting]);

  // P2.11: Visibility-based auto-sync cadence
  useEffect(() => {
    if (stopped) return;
    const onVisibility = () => {
      if (document.hidden) return;
      setVisibilityTick((t) => t + 1);
      if (androidMode) {
        if (teamEnabled && activeTabRef.current === 'overview') {
          void refreshTeamUsage({ switching: true });
        }
        return;
      }
      void loadFullTelemetry();
      if (teamEnabled && activeTabRef.current === 'overview' && effectiveScopeRef.current === 'family') {
        void refreshTeamUsage({ switching: true });
      }
      if (isLocalLiveHost()) {
        void getUpdateStatus().then((st) => st && setUpdateInfo(st));
        const elapsed = Date.now() - lastAutoSyncRef.current;
        if (elapsed >= VISIBILITY_AUTO_SYNC_THROTTLE_MS) {
          lastAutoSyncRef.current = Date.now();
          void triggerSync(false).then((st) => {
            if (st) {
              setSyncing(Boolean(st.syncing || st.queued));
              setUploading(Boolean(st.uploading));
            }
          });
        }
      }
    };
    document.addEventListener('visibilitychange', onVisibility);
    return () => document.removeEventListener('visibilitychange', onVisibility);
  }, [androidMode, stopped, teamEnabled, loadFullTelemetry, refreshTeamUsage]);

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
    if (stopped || syncing || uploading) return;
    if (androidMode) {
      if (!teamEnabled) {
        switchTab('settings');
        return;
      }
      setSyncing(true);
      try {
        await refreshTeamUsage({ force: true });
      } finally {
        setSyncing(false);
      }
      return;
    }
    setSyncing(true);
    const st = await triggerSync(true);
    await loadFullTelemetry(true);
    if (activeTab === 'overview' && effectiveScope === 'family' && teamEnabled) {
      await refreshTeamUsage({ force: true });
    }
    if (st) {
      setUploading(Boolean(st.uploading));
      if (!st.syncing && !st.queued) setSyncing(false);
    } else {
      setSyncing(false);
    }
  };

  const handleSaveProfile = async (patch: { nickname: string; color: string }) => {
    const saved = await postTeamUsage(patch);
    setTeamUsage((prev) => {
      if (!prev) return saved;
      const nextColor = normalizeHexColor(saved.color ?? patch.color);
      const nextColors = { ...(prev.member_colors || {}) };
      if (nextColor) nextColors[prev.member] = nextColor;
      else delete nextColors[prev.member];
      const updated: TeamUsagePayload = {
        ...prev,
        nickname: saved.nickname || patch.nickname,
        color: nextColor,
        member_colors: nextColors,
      };
      if (updated.group) rememberSnapshot(updated);
      return updated;
    });
  };

  const handleSwitchGroup = async (groupId: string, groupName: string) => {
    if (teamGroupSaving) return;
    setTeamGroupSaving(true);
    setTeamGroupStatus(`正在切换到 ${groupName}…`);
    try {
      const updated = await postTeamUsage({ group: groupId });
      setPeekGroup('');
      teamRevMapRef.current.clear();
      setTeamSnapshots(new Map());
      const merged: TeamUsagePayload = {
        ...(teamUsageRef.current || updated),
        ...updated,
        own_group: groupId,
        is_peeking: false,
      };
      setTeamUsage(merged);
      rememberSnapshot(merged);
      setTeamGroupStatus(`已切换到 ${groupName}`);
      setTimeout(() => {
        void refreshTeamUsage({ overrideGroup: '', force: true });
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

  const handleCheckUpdate = useCallback(async () => {
    if (updateChecking || isUpdateBusyState(updateInfo?.state)) return;
    setUpdateChecking(true);
    try {
      const st = await checkForUpdate();
      setUpdateInfo(st);
      if (st.has_update) {
        setUpdateDismissedVersion(null);
      }
    } catch {
      const fallback = await getUpdateStatus();
      if (fallback) setUpdateInfo(fallback);
    } finally {
      setUpdateChecking(false);
    }
  }, [updateChecking, updateInfo?.state]);

  const handleApplyUpdate = useCallback(async () => {
    if (updateApplying || isUpdateBusyState(updateInfo?.state)) return;
    setUpdateApplying(true);
    setUpdateAttempted(true);
    setUpdateDismissedVersion(null);
    try {
      const st = await applyUpdate();
      setUpdateInfo(st);
    } catch (err) {
      const fallback = await getUpdateStatus();
      if (fallback) {
        setUpdateInfo(fallback);
      } else {
        setUpdateInfo((prev) =>
          prev
            ? {
                ...prev,
                state: 'error',
                error: err instanceof Error ? err.message : '启动更新失败，请重试',
              }
            : prev,
        );
      }
    } finally {
      setUpdateApplying(false);
    }
  }, [updateApplying, updateInfo?.state]);

  const handleStopDashboard = async () => {
    if (!window.confirm('停止当前看板的后台同步？已导出的数据会保留。')) return;
    setStopMessage('正在发送停止请求…');
    try {
      const status = await postStopDashboard();
      if (status === 202 || status === 200) {
        setStopped(true);
        setSyncing(false);
        setUploading(false);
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
    () =>
      usageWindowBounds(usageFilters.range, Date.now(), data, {
        start: usageFilters.startDate,
        end: usageFilters.endDate,
      }),
    [usageFilters.range, usageFilters.startDate, usageFilters.endDate, data, visibilityTick],
  );
  const usageWindowText = useMemo(() => windowLabel(usageWin), [usageWin]);

  const usageUnavailable = useMemo(() => {
    if (turnsLoading) return '正在读取调用记录…';
    if (turnsError) return '调用明细读取失败，等待下次同步。';
    if (dataRequiresExternalTurns(data) && !turnsStore) return '正在准备调用记录…';
    if (usageWin.tracks && !Object.values(usageWin.tracks).some((t) => t.confirmed)) {
      return usageWindowText;
    }
    return undefined;
  }, [turnsLoading, turnsError, data, turnsStore, usageWin, usageWindowText]);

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
    if (uploading) return '上传数据中…';
    if (syncing) return '同步中…';
    if (androidMode) {
      if (!teamEnabled) return '未配置';
      if (teamUsage?.lastSync) {
        const d = new Date(teamUsage.lastSync * 1000);
        if (!Number.isNaN(d.getTime())) {
          const hhmm = new Intl.DateTimeFormat(undefined, {
            hour: '2-digit',
            minute: '2-digit',
            hour12: false,
          }).format(d);
          return `同步于 ${hhmm}`;
        }
      }
      return '点击刷新';
    }
    if (meta?.generated_at) {
      const d = new Date(meta.generated_at);
      if (!Number.isNaN(d.getTime())) {
        const hhmm = new Intl.DateTimeFormat(undefined, {
          hour: '2-digit',
          minute: '2-digit',
          hour12: false,
        }).format(d);
        return `同步于 ${hhmm}`;
      }
    }
    return '等待同步';
  }, [androidMode, teamEnabled, teamUsage?.lastSync, stopped, uploading, syncing, meta?.generated_at]);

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

  const pageSubtitle =
    activeTab === 'rates'
      ? `已按订阅实际消耗倍率折算 · 单位：${currency === 'GBP' ? '英镑' : '美元'} / 百万 Token`
      : '';

  return (
    <div className="flex min-h-screen bg-[var(--surface-canvas)] text-[var(--text-primary)]">
      {/* CPAMC-Style Collapsible Left Sidebar (Desktop Only) */}
      {!androidMode && (
      <aside
        aria-label="主导航"
        className={`sticky top-0 z-30 hidden h-screen shrink-0 flex-col border-r border-[var(--card-border)] bg-[var(--surface-subdock)] transition-[width] duration-200 md:flex ${
          sidebarExpanded ? 'w-[212px]' : 'w-[60px]'
        }`}
      >
        {/* Floating Edge Toggle Handle */}
        <div className="group/edge absolute top-1/2 -right-[18px] z-40 -translate-y-1/2">
          <button
            type="button"
            onClick={toggleSidebar}
            aria-label={sidebarExpanded ? '收起侧栏' : '展开侧栏'}
            className="flex h-12 w-[18px] cursor-pointer items-center justify-center rounded-r-lg border border-l-0 border-[var(--card-border)] bg-[var(--surface-subdock)] text-slate-400 shadow-xs transition-colors hover:bg-[var(--surface-card)] hover:text-slate-700 dark:text-slate-500 dark:hover:text-slate-200"
          >
            <ChevronRight
              className={`h-3.5 w-3.5 transition-transform duration-200 ${sidebarExpanded ? 'rotate-180' : ''}`}
            />
          </button>
          <div className="pointer-events-none invisible absolute top-1/2 left-full ml-2 flex -translate-y-1/2 items-center gap-1.5 whitespace-nowrap rounded-md border border-[var(--card-border)] bg-[var(--surface-overlay)] px-2 py-1 text-[11px] font-medium text-slate-700 opacity-0 shadow-md transition-opacity group-hover/edge:visible group-hover/edge:opacity-100 dark:text-slate-200">
            <span>{sidebarExpanded ? '收起' : '展开'}</span>
            <kbd className="rounded border border-slate-200 bg-slate-100 px-1 py-0.5 font-mono text-[10px] text-slate-500 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-400">
              Ctrl+B
            </kbd>
          </div>
        </div>

        {/* Brand Header */}
        <div
          className={`flex h-14 items-center border-b border-[var(--border-hairline)] ${
            sidebarExpanded ? 'gap-2.5 px-3.5' : 'justify-center px-2'
          }`}
        >
          <img
            src="./antigravity-logo.png"
            width={28}
            height={28}
            alt="Antigravity"
            className="h-7 w-7 shrink-0 rounded-lg object-contain"
          />
          {sidebarExpanded && (
            <div className="min-w-0">
              <div className="truncate text-sm font-bold tracking-tight text-slate-900 dark:text-white">
                Antigravity
              </div>
              <div className="truncate text-[11px] text-slate-500 dark:text-slate-400">用量看板</div>
            </div>
          )}
        </div>

        {/* Nav Links */}
        <nav className="flex-1 space-y-1 p-2" role="tablist">
          {NAV_ITEMS.map((item) => {
            const Icon = item.icon;
            const active = activeTab === item.id;
            const showUpdateDot = item.id === 'settings' && Boolean(updateInfo?.has_update);
            return (
              <button
                key={item.id}
                id={item.domId}
                type="button"
                role="tab"
                aria-selected={active}
                title={sidebarExpanded ? undefined : item.label}
                onClick={() => switchTab(item.id)}
                className={`flex w-full cursor-pointer items-center gap-2.5 rounded-lg px-2.5 py-2 text-sm transition-colors ${
                  active
                    ? 'bg-slate-200/85 font-semibold text-slate-900 dark:bg-slate-800 dark:text-white'
                    : 'font-medium text-slate-600 hover:bg-slate-200/50 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-slate-800/60 dark:hover:text-slate-100'
                } ${sidebarExpanded ? '' : 'justify-center px-0'}`}
              >
                <span className="relative inline-flex shrink-0">
                  <Icon className="h-4 w-4" />
                  {showUpdateDot && (
                    <span
                      aria-label="有可用更新"
                      className="absolute -top-0.5 -right-0.5 h-2 w-2 rounded-full bg-blue-600 ring-2 ring-[var(--surface-subdock)] dark:bg-sky-400"
                    />
                  )}
                </span>
                {sidebarExpanded && <span className="truncate">{item.label}</span>}
              </button>
            );
          })}
        </nav>

        {/* Bottom Controls: Currency + Theme */}
        <div className="space-y-2 border-t border-[var(--border-hairline)] p-2">
          {sidebarExpanded ? (
            <div className="grid grid-cols-2 gap-1 rounded-lg border border-[var(--card-border)] bg-[var(--surface-card)] p-0.5">
              {(['USD', 'GBP'] as const).map((c) => (
                <button
                  key={c}
                  type="button"
                  onClick={() => applyCurrency(c)}
                  className={`cursor-pointer rounded-md py-1 text-xs font-semibold transition-colors ${
                    currency === c
                      ? 'bg-slate-900 text-white dark:bg-slate-700 dark:text-white'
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

          {sidebarExpanded ? (
            <div className="grid grid-cols-2 gap-1 rounded-lg border border-[var(--card-border)] bg-[var(--surface-card)] p-0.5">
              <button
                type="button"
                onClick={() => applyTheme('dark')}
                className={`inline-flex cursor-pointer items-center justify-center gap-1 rounded-md py-1 text-xs font-semibold ${
                  theme === 'dark'
                    ? 'bg-slate-900 text-white dark:bg-slate-700 dark:text-white'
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
                    ? 'bg-slate-900 text-white'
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
      )}

      {/* Main Content Area */}
      <div className={`flex min-w-0 flex-1 flex-col overflow-x-clip ${androidMode ? 'pb-20' : 'pb-16 md:pb-0'}`}>
        {/* Sticky Frosted-Glass Header Bar */}
        <div className="sticky top-0 z-30 w-full border-b border-slate-200/80 bg-slate-50/92 backdrop-blur-md dark:border-slate-800/80 dark:bg-[#080a0f]/88">
          <header className="mx-auto flex min-h-[60px] w-full max-w-[1440px] flex-wrap items-center justify-between gap-3 px-3.5 py-2 sm:px-6">
            <div className="flex flex-wrap items-baseline gap-2.5">
              <h1 className="text-lg font-bold tracking-tight text-slate-900 sm:text-xl dark:text-white">
                {activePageTitle}
              </h1>
              {pageSubtitle && (
                <span className="text-xs text-slate-500 dark:text-slate-400">{pageSubtitle}</span>
              )}
            </div>

            <div className="flex flex-wrap items-center gap-2">
              {/* Clickable Freshness Status & Sync Trigger */}
              <button
                type="button"
                disabled={syncing || uploading || stopped}
                onClick={handleManualSync}
                title="点击立即同步数据"
                className="inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg border border-[var(--card-border)] bg-[var(--surface-card)] px-2.5 text-xs font-medium text-slate-600 transition-colors hover:bg-slate-50 hover:text-slate-900 disabled:cursor-default disabled:opacity-75 dark:text-slate-300 dark:hover:bg-slate-800 dark:hover:text-white"
              >
                <span
                  className={`h-2 w-2 rounded-full ${
                    stopped
                      ? 'bg-rose-500'
                      : syncing || uploading
                        ? 'animate-pulse bg-amber-500'
                        : 'bg-emerald-500'
                  }`}
                />
                <span>{freshnessText}</span>
              </button>

              {/* Swatch-less Colored Nickname Button (Desktop only) */}
              {!androidMode && teamUsage && (
                <button
                  type="button"
                  onClick={() => setProfileModalOpen(true)}
                  title={`当前用户：${teamUsage.nickname}`}
                  aria-label={`当前用户：${teamUsage.nickname}`}
                  className="inline-flex h-8 max-w-[180px] cursor-pointer items-center rounded-lg border border-[var(--card-border)] bg-[var(--surface-card)] px-2.5 text-xs font-semibold transition-colors hover:bg-slate-50 dark:hover:bg-slate-800"
                >
                  <span className="truncate" style={{ color: ownColor ?? undefined }}>
                    {teamUsage.nickname}
                  </span>
                </button>
              )}

              {/* Settings Gear Overflow Menu Trigger */}
              <div ref={overflowRef} className="relative">
                <button
                  type="button"
                  aria-label="更多设置"
                  aria-expanded={overflowOpen}
                  onClick={() => {
                    const next = !overflowOpen;
                    setOverflowOpen(next);
                    if (next && isLocalLiveHost()) {
                      if (!teamUsageRef.current) void refreshTeamUsage({ local: true, switching: true });
                      void getAutostart().then((st) => st && setAutostart(st));
                      void getUpdateStatus().then((st) => st && setUpdateInfo(st));
                    }
                  }}
                  className="inline-flex h-8 w-8 cursor-pointer items-center justify-center rounded-lg border border-[var(--card-border)] bg-[var(--surface-card)] text-slate-600 transition-colors hover:bg-slate-50 hover:text-slate-900 dark:text-slate-300 dark:hover:bg-slate-800 dark:hover:text-white"
                >
                  <Settings className="h-4 w-4" />
                </button>

                {overflowOpen && (
                  <div className="absolute right-0 z-50 mt-2 w-64 space-y-2.5 rounded-xl border border-[var(--card-border)] bg-[var(--surface-overlay)] p-3 shadow-xl">
                    {/* Family Group Switcher (Desktop only) */}
                    {!androidMode && teamUsage?.groups && teamUsage.groups.length >= 2 && (
                      <div className="space-y-1.5 border-b border-[var(--border-hairline)] pb-2.5">
                        <div className="text-[11px] font-bold uppercase tracking-wider text-slate-500 dark:text-slate-400">
                          我的上报归属组
                        </div>
                        <div role="radiogroup" aria-label="选择我的上报归属组" className="space-y-1">
                          {teamUsage.groups.map((g) => {
                            const active =
                              (teamUsage.own_group || teamUsage.group || teamUsage.groups![0].id) === g.id;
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

                    {/* Autostart Toggle (Desktop only) */}
                    {!androidMode && autostart?.supported && (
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
                    {updateInfo && updateInfo.current_version && (
                      <div className="rounded-lg bg-slate-100 px-2.5 py-1.5 text-[11px] text-slate-600 dark:bg-slate-800 dark:text-slate-300">
                        <div className="font-semibold">版本与更新状态</div>
                        <div className="font-mono-num mt-0.5">
                          {updateInfo.has_update && updateInfo.latest_version
                            ? `可更新：${updateInfo.current_version} → ${updateInfo.latest_version}`
                            : `当前版本 ${updateInfo.current_version}`}
                        </div>
                      </div>
                    )}

                    {/* Mobile / Android Theme & Currency */}
                    <div className={`grid grid-cols-2 gap-1.5 ${androidMode ? '' : 'md:hidden'}`}>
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

                    {/* Stop Background Sync (Desktop only) */}
                    {!androidMode && isLocalLiveHost() && !isDemo && (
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
        </div>

        <div className="mx-auto w-full max-w-[1440px] px-3.5 py-4 sm:px-6 sm:py-5">
          {bundleToast && (
            <div
              role="status"
              className={`mb-4 rounded-xl border px-4 py-2.5 text-xs font-medium ${
                bundleToast.kind === 'err'
                  ? 'border-rose-500/40 bg-rose-500/10 text-rose-700 dark:text-rose-300'
                  : 'border-emerald-500/40 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
              }`}
            >
              {bundleToast.text}
            </div>
          )}
          {isDemo && (
            <div className="mb-4 rounded-xl border border-amber-500/30 border-l-4 border-l-amber-500 bg-amber-500/10 px-4 py-2.5 text-xs text-amber-800 dark:text-amber-200">
              <strong className="mr-2">交互演示模式</strong>
              当前展示为演示数据集。
            </div>
          )}

          {/* Active Tab View */}
          <main>
            <UpdateBanner
              status={updateInfo}
              dismissedVersion={updateDismissedVersion}
              updateAttempted={updateAttempted}
              applying={updateApplying}
              onApply={() => void handleApplyUpdate()}
              onDismiss={(ver) => setUpdateDismissedVersion(ver)}
              onGoToSettings={() => switchTab('settings')}
            />

            {activeTab === 'overview' && (
              <OverviewTab
                data={data}
                turnsStore={turnsStore}
                turnsLoading={turnsLoading}
                turnsError={turnsError}
                teamUsage={teamUsage}
                teamSnapshots={teamSnapshots}
                teamEnabled={teamEnabled}
                teamInFlight={teamInFlight}
                scope={effectiveScope}
                onScopeChange={(next) => {
                  if (androidMode) return;
                  setOverviewScope(next);
                }}
                peekGroup={peekGroup}
                onPeekGroupChange={handlePeekGroupChange}
                dark={theme === 'dark'}
                currency={currency}
                gbpRate={gbpRate}
                androidMode={androidMode}
                onImportBundle={androidMode ? handleImportAndroidBundle : undefined}
                onGoToSettings={androidMode ? () => switchTab('settings') : undefined}
                onOpenProfile={!androidMode && teamUsage ? () => setProfileModalOpen(true) : undefined}
              />
            )}

            {!androidMode && activeTab === 'usage' && (
              <UsageTab
                data={data}
                filters={usageFilters}
                subTab={usageSubTab}
                onSubTabChange={handleUsageSubTabChange}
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
                onExportCsv={(rows) => exportCallsToCsv(rows)}
                onInspectSession={(c) => setInspectedConvo(c)}
                onInspectById={handleInspectById}
              />
            )}

            {activeTab === 'rates' && (
              <RatesTab pricingModels={data?.pricing_models} currency={currency} gbpRate={gbpRate} />
            )}

            {activeTab === 'settings' && (
              <SettingsTab
                updateStatus={updateInfo}
                updateChecking={updateChecking}
                updateApplying={updateApplying}
                onCheckUpdate={() => void handleCheckUpdate()}
                onApplyUpdate={() => void handleApplyUpdate()}
                onSettingsSaved={(res) => {
                  const hasTeam = Boolean(res.settings.telemetry.team_enabled && res.settings.telemetry.team_url?.trim());
                  if (androidMode) {
                    setTeamEnabled(hasTeam);
                    teamRevMapRef.current.clear();
                    setTeamSnapshots(new Map());
                    if (hasTeam) {
                      setTimeout(() => {
                        void refreshTeamUsage({ force: true });
                      }, 150);
                    } else {
                      setTeamUsage(null);
                    }
                    void getUpdateStatus().then((st) => st && setUpdateInfo(st));
                    return;
                  }
                  if (res.settings.telemetry.team_enabled) {
                    setTeamEnabled(true);
                    teamRevMapRef.current.clear();
                    setTeamSnapshots(new Map());
                    setTimeout(() => {
                      void refreshTeamUsage({ force: true, local: true });
                    }, 300);
                  }
                  void loadFullTelemetry();
                  if (isLocalLiveHost()) {
                    void getUpdateStatus().then((st) => st && setUpdateInfo(st));
                  }
                }}
              />
            )}
          </main>
        </div>
      </div>

      {/* Mobile Bottom Navigation */}
      <nav
        aria-label="移动端导航"
        className={`fixed inset-x-0 bottom-0 z-40 grid border-t border-[var(--card-border)] bg-[var(--surface-card)] pb-[env(safe-area-inset-bottom)] ${
          androidMode ? 'grid-cols-3' : 'grid-cols-4 md:hidden'
        }`}
      >
        {navItems.map((item) => {
          const Icon = item.icon;
          const active = activeTab === item.id;
          const showUpdateDot = item.id === 'settings' && Boolean(updateInfo?.has_update);
          return (
            <button
              key={item.id}
              type="button"
              onClick={() => switchTab(item.id)}
              className={`flex flex-col items-center gap-0.5 py-2 text-[11px] font-medium ${
                active ? 'text-blue-600 dark:text-sky-400' : 'text-slate-500 dark:text-slate-400'
              }`}
            >
              <span className="relative inline-flex">
                <Icon className="h-4 w-4" />
                {showUpdateDot && (
                  <span
                    aria-label="有可用更新"
                    className="absolute -top-0.5 -right-0.5 h-2 w-2 rounded-full bg-blue-600 ring-2 ring-[var(--surface-card)] dark:bg-sky-400"
                  />
                )}
              </span>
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

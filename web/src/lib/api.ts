import type {
  AutostartState,
  DashboardSettings,
  PricingModel,
  SettingsResponse,
  SyncState,
  TeamBundleExportRes,
  TeamBundleImportRes,
  TeamUsagePayload,
  TelemetryData,
  TelemetryMeta,
  ThemeMode,
  TurnsStore,
  UpdateStatusPayload,
} from '../types/telemetry';
import { androidInvoke, isAndroidApp } from './androidBridge';

declare global {
  interface Window {
    __TELEMETRY_DATA__?: TelemetryData;
    __TELEMETRY_META__?: TelemetryMeta;
    __TELEMETRY_TURNS__?: TurnsStore;
    __TELEMETRY_TURNS_REVISION__?: string;
  }
}

export function isLocalLiveHost(): boolean {
  if (typeof window === 'undefined') return false;
  if (isAndroidApp()) return false;
  const host = window.location.hostname;
  const isLoopback = host === '127.0.0.1' || host === 'localhost';
  const params = new URLSearchParams(window.location.search);
  const isDemo = params.get('demo') === '1' || params.get('demo') === 'true';
  return window.location.protocol === 'http:' && isLoopback && !isDemo;
}

function loadLegacyScript(src: string): Promise<void> {
  return new Promise((resolve, reject) => {
    const s = document.createElement('script');
    s.src = src;
    s.async = true;
    s.onload = () => {
      s.remove();
      resolve();
    };
    s.onerror = () => {
      s.remove();
      reject(new Error(`Failed to load ${src}`));
    };
    document.head.appendChild(s);
  });
}

export async function fetchMeta(): Promise<TelemetryMeta | null> {
  const bust = `?t=${Date.now()}`;
  try {
    const res = await fetch(`./meta.json${bust}`, { cache: 'no-store' });
    if (res.ok) return (await res.json()) as TelemetryMeta;
  } catch {
    // fallback below
  }
  try {
    await loadLegacyScript(`./meta.js${bust}`);
    return window.__TELEMETRY_META__ ?? null;
  } catch {
    return window.__TELEMETRY_META__ ?? null;
  }
}

export async function fetchTelemetryData(): Promise<TelemetryData | null> {
  const bust = `?t=${Date.now()}`;
  try {
    const res = await fetch(`./data.json${bust}`, { cache: 'no-store' });
    if (res.ok) return (await res.json()) as TelemetryData;
  } catch {
    // fallback below
  }
  try {
    await loadLegacyScript(`./data.js${bust}`);
    return window.__TELEMETRY_DATA__ ?? null;
  } catch {
    return window.__TELEMETRY_DATA__ ?? null;
  }
}

export async function fetchTurnsData(revision?: string): Promise<TurnsStore | null> {
  const q = revision ? `?v=${encodeURIComponent(revision)}` : `?t=${Date.now()}`;
  try {
    const res = await fetch(`./turns.json${q}`, { cache: 'no-store' });
    if (res.ok) return (await res.json()) as TurnsStore;
  } catch {
    // fallback below
  }
  try {
    await loadLegacyScript(`./turns.js${q}`);
    return window.__TELEMETRY_TURNS__ ?? null;
  } catch {
    return window.__TELEMETRY_TURNS__ ?? null;
  }
}

export async function postTheme(theme: ThemeMode): Promise<void> {
  if (isAndroidApp()) {
    try {
      await androidInvoke('set_theme', { theme });
    } catch {
      // ignore
    }
    return;
  }
  try {
    await fetch('/__dashboard/theme', {
      method: 'POST',
      headers: {
        'X-Dashboard-Action': 'theme',
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({ theme }),
      keepalive: true,
    });
  } catch {
    // ignore offline / static host
  }
}

export async function triggerSync(force = false): Promise<SyncState | null> {
  try {
    const res = await fetch(`/__dashboard/sync${force ? '' : '?auto=1'}`, {
      method: 'POST',
      headers: { 'X-Dashboard-Action': 'sync' },
    });
    if (!res.ok) return null;
    return (await res.json()) as SyncState;
  } catch {
    return null;
  }
}

export async function getSyncStatus(): Promise<SyncState | null> {
  try {
    const res = await fetch('/__dashboard/sync', {
      method: 'GET',
      headers: { 'X-Dashboard-Action': 'sync' },
    });
    if (!res.ok) return null;
    return (await res.json()) as SyncState;
  } catch {
    return null;
  }
}

const TEAM_QUERY_GROUP = 'group';
const TEAM_QUERY_REVISION = 'revision';
const TEAM_QUERY_FORCE = 'force';
const TEAM_QUERY_LOCAL = 'local';
const TEAM_QUERY_FLAG_ON = '1';

export async function getTeamUsage(
  revision?: string,
  group?: string,
  force = false,
  local = false,
): Promise<{ status: number; data: TeamUsagePayload | null }> {
  if (isAndroidApp()) {
    return androidInvoke<{ status: number; data: TeamUsagePayload | null }>('get_team_usage', {
      revision: revision || '',
      group: group || '',
      force,
    });
  }
  const params = new URLSearchParams();
  if (local) params.set(TEAM_QUERY_LOCAL, TEAM_QUERY_FLAG_ON);
  if (group) params.set(TEAM_QUERY_GROUP, group);
  if (revision && !local) params.set(TEAM_QUERY_REVISION, revision);
  if (force) params.set(TEAM_QUERY_FORCE, TEAM_QUERY_FLAG_ON);
  const query = params.toString() ? `?${params.toString()}` : '';
  const res = await fetch(`/__dashboard/team-usage${query}`, {
    method: 'GET',
    headers: { 'X-Dashboard-Action': 'team-usage' },
  });
  if (res.status === 304) return { status: 304, data: null };
  if (!res.ok) return { status: res.status, data: null };
  return { status: res.status, data: (await res.json()) as TeamUsagePayload };
}

export async function postTeamUsage(patch: {
  nickname?: string;
  color?: string;
  group?: string;
}): Promise<TeamUsagePayload> {
  const res = await fetch('/__dashboard/team-usage', {
    method: 'POST',
    headers: {
      'X-Dashboard-Action': 'team-usage',
      'Content-Type': 'application/json',
    },
    body: JSON.stringify(patch),
  });
  if (!res.ok) throw new Error(`HTTP ${res.status}`);
  return (await res.json()) as TeamUsagePayload;
}

export async function getAutostart(): Promise<AutostartState | null> {
  if (isAndroidApp()) return null;
  try {
    const res = await fetch('/__dashboard/autostart', {
      method: 'GET',
      headers: { 'X-Dashboard-Action': 'autostart' },
    });
    if (!res.ok) return null;
    return (await res.json()) as AutostartState;
  } catch {
    return null;
  }
}

export async function postAutostart(enabled: boolean): Promise<AutostartState> {
  const res = await fetch('/__dashboard/autostart', {
    method: 'POST',
    headers: {
      'X-Dashboard-Action': 'autostart',
      'Content-Type': 'application/json',
    },
    body: JSON.stringify({ enabled }),
  });
  const payload = (await res.json().catch(() => null)) as AutostartState | null;
  if (!res.ok) {
    throw new Error(payload?.error || `HTTP ${res.status}`);
  }
  return payload || { supported: true, enabled };
}

export async function getUpdateStatus(): Promise<UpdateStatusPayload | null> {
  if (isAndroidApp()) {
    try {
      return await androidInvoke<UpdateStatusPayload>('get_update');
    } catch {
      return null;
    }
  }
  try {
    const res = await fetch('/__dashboard/update', {
      method: 'GET',
      headers: { 'X-Dashboard-Action': 'update' },
      cache: 'no-store',
    });
    if (!res.ok) return null;
    return (await res.json()) as UpdateStatusPayload;
  } catch {
    return null;
  }
}

export async function checkForUpdate(): Promise<UpdateStatusPayload> {
  if (isAndroidApp()) {
    return androidInvoke<UpdateStatusPayload>('check_update');
  }
  const res = await fetch('/__dashboard/update', {
    method: 'POST',
    headers: {
      'X-Dashboard-Action': 'update',
      'Content-Type': 'application/json',
    },
    body: JSON.stringify({ action: 'check' }),
  });
  const payload = (await res.json().catch(() => null)) as (UpdateStatusPayload & { error?: string }) | null;
  if (!res.ok || !payload) {
    throw new Error(payload?.error || `HTTP ${res.status}`);
  }
  return payload;
}

export async function applyUpdate(): Promise<UpdateStatusPayload> {
  const res = await fetch('/__dashboard/update', {
    method: 'POST',
    headers: {
      'X-Dashboard-Action': 'update',
      'Content-Type': 'application/json',
    },
    body: JSON.stringify({ action: 'apply' }),
  });
  const payload = (await res.json().catch(() => null)) as (UpdateStatusPayload & { error?: string }) | null;
  if (!res.ok || !payload) {
    throw new Error(payload?.error || `HTTP ${res.status}`);
  }
  return payload;
}

export async function postStopDashboard(): Promise<number> {
  const res = await fetch('/__dashboard/stop', {
    method: 'POST',
    headers: { 'X-Dashboard-Action': 'stop' },
  });
  return res.status;
}

function normalizeDashboardSettings(raw: DashboardSettings): DashboardSettings {
  return {
    ...raw,
    server: {
      ...raw.server,
      headless: Boolean(raw?.server?.headless),
    },
  };
}

function normalizeSettingsResponse(res: SettingsResponse): SettingsResponse {
  return {
    ...res,
    settings: normalizeDashboardSettings(res.settings),
    defaults: normalizeDashboardSettings(res.defaults),
  };
}

export async function fetchSettings(): Promise<SettingsResponse> {
  if (isAndroidApp()) {
    return normalizeSettingsResponse(await androidInvoke<SettingsResponse>('get_settings'));
  }
  const res = await fetch('/__dashboard/settings', {
    method: 'GET',
    headers: { 'X-Dashboard-Action': 'settings' },
    cache: 'no-store',
  });
  const payload = (await res.json().catch(() => null)) as (SettingsResponse & { error?: string }) | null;
  if (!res.ok || !payload) {
    throw new Error(payload?.error || `HTTP ${res.status}`);
  }
  return normalizeSettingsResponse(payload);
}

export async function saveSettings(settings: DashboardSettings): Promise<SettingsResponse> {
  if (isAndroidApp()) {
    return normalizeSettingsResponse(await androidInvoke<SettingsResponse>('save_settings', settings));
  }
  const res = await fetch('/__dashboard/settings', {
    method: 'POST',
    headers: {
      'X-Dashboard-Action': 'settings',
      'Content-Type': 'application/json',
    },
    body: JSON.stringify(settings),
  });
  const payload = (await res.json().catch(() => null)) as (SettingsResponse & { error?: string }) | null;
  if (!res.ok || !payload) {
    throw new Error(payload?.error || `HTTP ${res.status}`);
  }
  return normalizeSettingsResponse(payload);
}

export async function exportTeamBundle(): Promise<TeamBundleExportRes> {
  const res = await fetch('/__dashboard/team-bundle', {
    method: 'GET',
    headers: { 'X-Dashboard-Action': 'settings' },
    cache: 'no-store',
  });
  const payload = (await res.json().catch(() => null)) as (TeamBundleExportRes & { error?: string }) | null;
  if (!res.ok || !payload) {
    throw new Error(payload?.error || `HTTP ${res.status}`);
  }
  return payload;
}

export async function importTeamBundle(uri: string, applyGroup: boolean): Promise<TeamBundleImportRes> {
  if (isAndroidApp()) {
    const res = await androidInvoke<TeamBundleImportRes>('import_bundle', { uri, apply_group: applyGroup });
    return {
      ...res,
      settings_response: normalizeSettingsResponse(res.settings_response),
    };
  }
  const res = await fetch('/__dashboard/team-bundle/import', {
    method: 'POST',
    headers: {
      'X-Dashboard-Action': 'settings',
      'Content-Type': 'application/json',
    },
    body: JSON.stringify({ uri, apply_group: applyGroup }),
  });
  const payload = (await res.json().catch(() => null)) as (TeamBundleImportRes & { error?: string }) | null;
  if (!res.ok || !payload) {
    throw new Error(payload?.error || `HTTP ${res.status}`);
  }
  return {
    ...payload,
    settings_response: normalizeSettingsResponse(payload.settings_response),
  };
}

interface RawPricingCatalog {
  currency?: { usd_to_gbp_fx_rate?: number };
  subscription?: {
    quota_limits?: {
      gemini_weekly_capacity_usd?: number;
      claude_weekly_capacity_usd?: number;
    };
  };
  models?: Record<string, PricingModel>;
}

export async function fetchAndroidPricingData(): Promise<TelemetryData> {
  let raw: RawPricingCatalog | null = null;
  try {
    const res = await fetch('./pricing.json', { cache: 'force-cache' });
    if (res.ok) {
      raw = (await res.json()) as RawPricingCatalog;
    }
  } catch {
    // fallback to minimal defaults below
  }
  const gbpRate = raw?.currency?.usd_to_gbp_fx_rate ?? 0.79;
  const geminiCap = raw?.subscription?.quota_limits?.gemini_weekly_capacity_usd ?? 2400;
  const claudeCap = raw?.subscription?.quota_limits?.claude_weekly_capacity_usd ?? 56;
  return {
    summary: { gbp_per_usd: gbpRate },
    quotas: {
      providers: {
        gemini: { weekly: { capacity_usd: geminiCap } },
        claude_gpt: { weekly: { capacity_usd: claudeCap } },
      },
    },
    pricing_models: raw?.models ?? {},
  };
}

export type ThemeMode = 'light' | 'dark';
export type CurrencyMode = 'USD' | 'GBP';
export type TabId = 'overview' | 'usage' | 'rates' | 'settings';
export type UsageSubTab = 'calls' | 'sessions' | 'diagnostics';
export type OverviewScope = 'personal' | 'family';
export type OverviewGrain = 'hour' | 'day';
export type DateRangePreset =
  | 'all'
  | 'today'
  | 'yesterday'
  | 'last24Hours'
  | '7days'
  | '14days'
  | '30days'
  | 'thisMonth'
  | 'lastMonth'
  | 'cycle'
  | 'custom';

export type OverviewRangePreset = Exclude<DateRangePreset, 'all'>;
export type PinnedRangePreset = Exclude<DateRangePreset, 'custom'>;
export type UsageRangePreset = DateRangePreset;
export type HierarchyFilter = 'all' | 'main_only' | 'subagents_only';

export interface ChartZoomRange {
  start: number;
  end: number;
}

export interface AccountCycle {
  idle?: boolean;
  known?: boolean;
  start?: string | null;
  reset?: string | null;
  source?: string;
}

export interface QuotaTrack {
  account_cycle?: AccountCycle;
  cycle_start_utc?: string;
  cycle_end_utc?: string;
  window_start?: string;
  reset_time?: string;
  weekly_reset_utc?: string;
  live_desktop_sync?: boolean;
  remaining_pct?: number | null;
  used_pct?: number | null;
  capacity_usd?: number | null;
  quota_burn_usd?: number | null;
  total_processed_tokens?: number | null;
  total_input_tokens?: number | null;
  total_output_tokens?: number | null;
  all_groups_placeholder?: boolean;
}

export interface QuotasData {
  providers?: {
    gemini?: { weekly?: QuotaTrack; five_hour?: QuotaTrack };
    claude_gpt?: { weekly?: QuotaTrack; five_hour?: QuotaTrack };
  };
  weekly_cycle?: QuotaTrack;
  rolling_1w?: QuotaTrack;
}

export interface RateTable {
  prompt_uncached?: number;
  prompt_cached?: number;
  prompt_cache_write?: number;
  candidate_output?: number;
}

export interface PricingModel {
  id?: string;
  name?: string;
  picker_label?: string;
  canonical_name?: string;
  taxonomy_name?: string;
  family?: string;
  track_id?: string;
  status?: string;
  deleted?: boolean;
  quota_multiplier?: number;
  prompt_cache_write?: number;
  rates_per_million?: RateTable;
  changes_on?: Record<string, RateTable>;
}

export interface CatalogModel {
  family?: string;
  track_id?: string;
  name?: string;
}

export interface CatalogFamily {
  track_id?: string;
  name?: string;
}

export interface CatalogData {
  models?: Record<string, CatalogModel>;
  families?: Record<string, CatalogFamily>;
  quota_tracks?: unknown[];
  plan_tiers?: Record<string, unknown>;
}

export interface TelemetryTurn {
  step_idx?: number;
  timestamp?: string;
  model_id?: string;
  model_name?: string;
  quota_track?: string;
  prompt_tokens_uncached?: number | null;
  cached_tokens?: number | null;
  total_input_tokens?: number | null;
  output_tokens_total?: number | null;
  thinking_tokens?: number | null;
  cache_hit_ratio_pct?: number | null;
  estimated_cost_usd?: number | null;
  estimated_cost_gbp?: number | null;
  ttft_ms?: number | null;
  latency_ms?: number | null;
  response_id?: string;
}

export interface TelemetryConversation {
  convo_id: string;
  id?: string;
  title?: string;
  workspace?: string;
  workspace_name?: string;
  git_branch?: string;
  branch?: string;
  agent_name?: string;
  is_subagent?: boolean;
  subagent_role?: string;
  subagent_type?: string;
  parent_convo_id?: string;
  parent_id?: string;
  child_ids?: string[];
  subagents_count?: number;
  turn_count?: number;
  total_input_tokens?: number;
  cached_tokens?: number;
  total_output_tokens?: number;
  cache_hit_ratio_pct?: number;
  estimated_cost_usd?: number | null;
  estimated_cost_gbp?: number | null;
  peak_prompt_depth?: number;
  depth_at_truncation?: number;
  last_turn_ts?: string;
  models_used?: string[];
  model_id?: string;
  model_name?: string;
  generation?: number;
  turns?: TelemetryTurn[];
  usage_scoped?: boolean;
  tree_children_count?: number;
  tree_total_input_tokens?: number;
  tree_total_output_tokens?: number;
  tree_total_cost_usd?: number | null;
  tree_total_cost_gbp?: number | null;
}

export interface CacheFlipIncident {
  convo_id: string;
  title?: string;
  workspace_name?: string;
  timestamp?: string;
  step_idx?: number;
  from_model?: string;
  to_model?: string;
  wasted_tokens?: number;
  wasted_cost_usd?: number | null;
  wasted_cost_gbp?: number | null;
  flip_type?: 'intra_family' | 'intra_track' | 'cross_provider' | string;
}

export interface CacheCoachingData {
  cross_model_flips?: number;
  model_flips_detected?: number;
  intra_family_flips?: number;
  intra_track_flips?: number;
  cross_provider_flips?: number;
  estimated_flip_waste_tokens?: number;
  wasted_uncached_tokens?: number;
  estimated_flip_waste_usd?: number | null;
  wasted_avoided_cost_usd?: number | null;
  flip_incidents?: CacheFlipIncident[];
  top_incidents?: CacheFlipIncident[];
}

export interface CurrentSessionInfo {
  convo_id?: string;
  id?: string;
  title?: string;
  branch?: string;
  git_branch?: string;
  workspace?: string;
  workspace_name?: string;
  is_active?: boolean;
  completed?: boolean;
  tokens?: number;
  threshold?: number;
  nominal_threshold?: number;
  compaction_threshold?: number;
  compaction_count?: number;
  compaction_epoch?: number;
  severity?: 'safe' | 'warning' | 'critical' | string;
  drift_risk?: string;
  drift_message?: string;
  headroom_to_warning?: number;
  headroom_to_compaction?: number;
  last_turn_ts?: string;
  is_subagent?: boolean;
  subagent_role?: string;
  parent_title?: string;
}

export interface TelemetrySummary {
  is_demo?: boolean;
  gbp_per_usd?: number;
  cache_coaching?: CacheCoachingData;
}

export interface TelemetryData {
  summary?: TelemetrySummary;
  quotas?: QuotasData;
  catalog?: CatalogData;
  pricing_models?: Record<string, PricingModel>;
  conversations?: TelemetryConversation[];
  workspaces?: { workspace: string; conversation_count: number }[];
  turns_revision?: string;
  current_session?: CurrentSessionInfo;
}

export interface TelemetryMeta {
  generated_at?: string;
  payload_sha1?: string;
  revision?: number | string;
}

export type TurnsStore = Record<string, TelemetryTurn[]>;

export interface TeamGroupOption {
  id: string;
  name: string;
}

export type TeamUsageRow = [
  memberId: string,
  seconds: number,
  modelId: string,
  tokens: number,
  calls?: number | null,
  input?: number | null,
  cached?: number | null,
  output?: number | null,
  microUsd?: number | null,
];

export type TeamCycleSplit = [
  memberId: string,
  trackId: string,
  cycleStart: number,
  models: [
    modelId: string,
    tokens: number,
    calls?: number | null,
    input?: number | null,
    cached?: number | null,
    output?: number | null,
    microUsd?: number | null,
  ][],
];

export interface TeamQuotaReading {
  remaining_fraction?: number | null;
  reset_time?: string | null;
}

export interface TeamAccountQuota {
  updated_at?: number;
  buckets?: Record<string, TeamQuotaReading | undefined>;
}

export interface TeamUsagePayload {
  nickname: string;
  member: string;
  color?: string | null;
  group?: string;
  own_group?: string;
  is_peeking?: boolean;
  groups?: TeamGroupOption[] | null;
  revision?: string;
  status?: string;
  lastSync?: number;
  members?: [string, string][];
  member_colors?: Record<string, string>;
  rows?: TeamUsageRow[];
  hourly?: TeamUsageRow[];
  cycle_splits?: TeamCycleSplit[];
  account_quota?: TeamAccountQuota | null;
}

export interface AutostartState {
  supported: boolean;
  enabled: boolean;
  message?: string;
  error?: string;
}

export type UpdateState =
  | 'idle'
  | 'checking'
  | 'up_to_date'
  | 'available'
  | 'downloading'
  | 'verifying'
  | 'applying'
  | 'restarting'
  | 'error';

export interface UpdateStatusPayload {
  current_version: string;
  latest_version: string;
  has_update: boolean;
  is_dev: boolean;
  can_self_update: boolean;
  baked_private_warning: boolean;
  release_url: string;
  release_notes: string;
  published_at: string;
  asset_name: string;
  asset_size: number;
  state: UpdateState;
  progress: number;
  error: string;
  checked_at: string;
  update_enabled: boolean;
  update_repo: string;
}

export interface SyncState {
  syncing?: boolean;
  uploading?: boolean;
  queued?: boolean;
  revision?: number;
}

export interface CallRow {
  id: string;
  convo: TelemetryConversation;
  turn: TelemetryTurn;
  timestamp: string;
  ms: number | null;
  workspace: string;
  sessionId: string;
  sessionTitle: string;
  isSubagent: boolean;
  subagentRole: string;
  model: string;
  modelName: string;
  effort: string;
  overviewModel?: { key: string; label: string };
  input: number | null;
  uncached: number | null;
  cached: number | null;
  output: number | null;
  thinking: number;
  answer: number | null;
  cacheHitPct: number | null;
  cost: number | null;
  actualCost: number | null;
  multiplier: number;
  ttft: number | null;
  latency: number | null;
}

export interface DistributionBreakdown {
  key: string;
  label: string;
  tokens: number;
  calls: number | null;
  cost_usd: number | null;
  actual_cost_usd: number | null;
}

export interface DistributionRow {
  key: string;
  label: string;
  color?: string | null;
  tokens: number;
  calls: number | null;
  cost_usd: number | null;
  actual_cost_usd: number | null;
  breakdown: DistributionBreakdown[];
}

export interface OverviewBucket {
  date: string;
  total_tokens?: number;
  input_tokens: number;
  cache_read_tokens: number;
  output_tokens: number;
  cost_usd: number | null;
  actual_cost_usd: number | null;
  has_breakdown?: boolean;
  groups: Map<string, number>;
  groupCosts: Map<string, number>;
}

export interface ServerSettings {
  port: number;
  interval_seconds: number;
  antigravity_dir: string;
  headless: boolean;
}

export interface LoggerSettings {
  path: string;
  rotate_size_mb: number;
  rotate_expire_days: number;
  rotate_backup_compress: number;
}

export interface TelemetrySettings {
  team_enabled: boolean;
  team_url: string;
  ca_file: string;
  ca_pem?: string;
  default_group?: string;
}

export interface UpdateSettings {
  enabled: boolean;
  repo: string;
  check_interval_minutes: number;
  api_base?: string;
  proxy?: string;
}

export interface DashboardSettings {
  server: ServerSettings;
  logger: LoggerSettings;
  telemetry: TelemetrySettings;
  update?: UpdateSettings;
}

export interface SettingsResponse {
  config_path: string;
  config_exists: boolean;
  restart_required: boolean;
  reloaded?: string[];
  settings: DashboardSettings;
  defaults: DashboardSettings;
}

export interface TeamBundleExportRes {
  uri: string;
  url: string;
  has_ca: boolean;
  group: string;
}

export interface TeamBundleImportRes {
  url: string;
  has_ca: boolean;
  ca_file: string;
  group: string;
  group_applied: boolean;
  settings_response: SettingsResponse;
}

// API client. Field names match the Go JSON wire shape (snake_case).

export interface ContainerView {
  id: string;
  name: string;
  image: string;
  sha: string;
  state: string;
  status: string;
  ports: string[];
}

export interface ColorView {
  name: string;
  live: boolean;
  health: string;
  target: string;
  health_url: string;
}

export interface ServiceView {
  observe_only?: boolean;
  id: string;
  name: string;
  strategy: string;
  live_color: string;
  health: string;
  health_probe_configured?: boolean;
  health_probe?: {
    source?: 'machine' | 'process';
    checked_at: string;
    duration_ms: number;
    status_code?: number;
    failure?: string;
  };
  colors: ColorView[];
  containers: ContainerView[];
}

export interface SelfUpdateStatus {
  installed: string;
  configured: boolean;
  release?: { tag: string; url: string; published_at: string };
  job?: {
    tag: string;
    state: 'pending' | 'running' | 'succeeded' | 'failed';
    phase?: string;
    backup_percent?: number;
    updated_at?: string;
    started_at?: string;
    finished_at?: string;
  };
  check_error?: string;
  can_install: boolean;
}

export function fetchSelfUpdate(refresh = false): Promise<SelfUpdateStatus> {
  return request<SelfUpdateStatus>(`/api/self-update${refresh ? '?refresh=true' : ''}`);
}

export function startSelfUpdate(tag: string): Promise<SelfUpdateStatus> {
  return request<SelfUpdateStatus>('/api/self-update', jsonBody({ tag, confirm: true }));
}

export type PerformanceResolution = 'auto' | 'minute' | 'hour';
export type PerformanceRouteSort = 'p95_ms' | 'request_count' | 'error_rate' | 'route_family';

export interface PerformanceFilters {
  serviceId?: string;
  start?: string;
  end?: string;
  // Start of the comparison window; the default is the period just before.
  compareStart?: string;
  resolution?: PerformanceResolution;
  method?: string;
  routeFamily?: string;
  // Splits one route, named by routeFamily plus method or browserKind.
  groupBy?: 'upstream';
  browserKind?: 'PAGE' | 'NAV' | 'LOAD';
  sort?: PerformanceRouteSort;
  limit?: number;
}

export interface PerformanceSnapshot {
  request_count: number;
  error_count: number;
  error_rate: number;
  average_ms: number;
  // Averages over requests that reached an upstream; null when none did.
  average_upstream_ms: number | null;
  average_header_ms: number | null;
  average_response_bytes: number;
  over_5s_count: number;
  p50_ms: number;
  p95_ms: number;
  p99_ms: number;
  p50_above_5s: boolean;
  p95_above_5s: boolean;
  p99_above_5s: boolean;
}

export interface PerformanceAnomaly {
  kind: string;
  score: number;
  summary: string;
}

export interface PerformanceSummaryView extends PerformanceSnapshot {
  http_observed?: boolean;
  start: string;
  end: string;
  resolution: Exclude<PerformanceResolution, 'auto'>;
  previous: PerformanceSnapshot;
  anomalies: PerformanceAnomaly[];
}

export interface PerformanceTimelinePoint {
  bucket_start: string;
  request_count: number;
  error_count: number;
  error_rate: number;
  p50_ms: number;
  p95_ms: number;
  p99_ms: number;
  log_errors: number;
  log_warnings: number;
  cpu_percent: number | null;
  memory_percent: number | null;
  postgres_connection_pct: number | null;
  redis_evictions: number | null;
}

export interface RuntimeMarker {
  source_event_id: string;
  occurred_at: string;
  service_id: string;
  environment: string;
  event_type: string;
  container_name: string;
  compose_service: string;
  expected: boolean;
}

export interface PerformanceTimelineView {
  start: string;
  end: string;
  resolution: Exclude<PerformanceResolution, 'auto'>;
  points: PerformanceTimelinePoint[];
  events: RuntimeMarker[];
  deployments: Deploy[];
}

export interface PerformanceRouteRow extends PerformanceSnapshot {
  method: string;
  route_family: string;
  // Present only in rows grouped by upstream.
  upstream?: string;
  previous: PerformanceSnapshot;
}

export interface PostgresPerformanceRow {
  bucket_start: string;
  service_id: string;
  environment: string;
  metric: string;
  value: number;
  delta: number;
  reset: boolean;
}

export interface RedisPerformanceRow extends PostgresPerformanceRow {
  command_family?: string;
}

export interface CollectorStatusView {
  source: string;
  last_success_at?: string;
  last_recorded_at?: string;
  last_error?: string;
  dropped_records: number;
  stale: boolean;
  coverage_complete: boolean;
  effective_interval_secs?: number;
}

export interface ServiceFreshness {
  expired?: boolean;
  observed_at: string | null;
  complete: boolean;
  stale: boolean;
  last_error_category?: string;
}

interface ServicesResponse {
  services: ServiceView[];
  freshness?: ServiceFreshness;
}

export interface Metric {
  id: number;
  service_id: string;
  container_name: string;
  sampled_at: string;
  cpu_percent: number;
  mem_bytes: number;
  mem_limit: number;
  disk_bytes: number;
  restarts: number;
  uptime_secs: number;
}

interface MetricsResponse {
  metrics: Metric[];
}

export interface AlertRule {
  id: number;
  service_id: string;
  metric: string;
  threshold: number;
  duration_secs: number;
  enabled: boolean;
  created_at: string;
}

interface RulesResponse {
  rules: AlertRule[];
}

interface RuleSample {
  value: number | null;
  sampled_at?: string;
}

export interface Deploy {
  id: number;
  service_id: string;
  sha: string;
  actor: string;
  type: string;
  outcome: string;
  started_at: string | null;
  finished_at: string | null;
  duration_secs: number | null;
  downtime_secs: number | null;
  notes: string;
  created_at: string;
}

interface DeploysResponse {
  deploys: Deploy[];
}

// Two envelope shapes exist on the wire: the original flat
// `{ error: "message", code }` and the nested `{ error: { code, message } }`
// used by newer pillars. Both resolve to the same ApiError.
interface ErrorResponse {
  error: string | { code?: string; message?: string };
  code?: string;
}

export class ApiError extends Error {
  status: number;
  code: string;
  retryAfterSeconds: number | null;

  constructor(status: number, message: string, code = '', retryAfterSeconds: number | null = null) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.retryAfterSeconds = retryAfterSeconds;
  }
}

export function apiErrorCode(error: unknown): string {
  return error instanceof ApiError ? error.code : '';
}

function parseRetryAfter(header: string | null): number | null {
  if (header === null) {
    return null;
  }

  const seconds = Number(header);

  if (Number.isFinite(seconds) && seconds >= 0) {
    return Math.ceil(seconds);
  }

  const at = new Date(header).getTime();

  if (Number.isNaN(at)) {
    return null;
  }

  return Math.max(0, Math.ceil((at - Date.now()) / 1000));
}

export function isUnauthorized(error: unknown): boolean {
  return error instanceof ApiError && error.status === 401;
}

// isForbidden reports a request the server refused for this user: the
// role or the scope does not allow it.
export function isForbidden(error: unknown): boolean {
  return error instanceof ApiError && error.status === 403 && error.code === 'forbidden';
}

// The app registers one listener for refused requests. Access can
// change while a page is open, so a 403 is the cue to re-read it.
let forbiddenListener: (() => void) | null = null;

export function onForbidden(listener: (() => void) | null): void {
  forbiddenListener = listener;
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  let res: Response;

  try {
    res = await fetch(path, { credentials: 'same-origin', ...init });
  } catch (err) {
    throw new Error(`API unreachable: ${err instanceof Error ? err.message : String(err)}`);
  }

  if (res.status === 204) {
    return undefined as T;
  }

  if (!res.ok) {
    let detail = `HTTP ${res.status}`;
    let code = '';

    try {
      const body = (await res.json()) as ErrorResponse;

      if (typeof body.error === 'string') {
        if (body.error !== '') {
          detail = body.error;
        }
        code = body.code ?? '';
      } else if (body.error !== null && typeof body.error === 'object') {
        if (typeof body.error.message === 'string' && body.error.message !== '') {
          detail = body.error.message;
        }
        code = body.error.code ?? body.code ?? '';
      }
    } catch {
      // Fall through with the HTTP status.
    }

    const failure = new ApiError(res.status, detail, code, parseRetryAfter(res.headers.get('Retry-After')));

    if (isForbidden(failure)) {
      forbiddenListener?.();
    }

    throw failure;
  }

  return (await res.json()) as T;
}

function jsonBody(body: unknown): RequestInit {
  return {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  };
}

export async function fetchServices(signal?: AbortSignal): Promise<ServiceView[]> {
  return (await fetchServicesSnapshot(signal)).services;
}

export async function fetchServicesSnapshot(signal?: AbortSignal): Promise<{
  services: ServiceView[];
  freshness: ServiceFreshness | null;
}> {
  const body = await request<ServicesResponse>('/api/services', { signal });

  return { services: body.services ?? [], freshness: body.freshness ?? null };
}

const performanceResolutions = new Set<PerformanceResolution>(['auto', 'minute', 'hour']);
const performanceSorts = new Set<PerformanceRouteSort>([
  'p95_ms',
  'request_count',
  'error_rate',
  'route_family',
]);

function performanceQuery(filters: PerformanceFilters): string {
  const params = new URLSearchParams();
  const start = filters.start === undefined ? null : new Date(filters.start);
  const end = filters.end === undefined ? null : new Date(filters.end);
  const compareStart = filters.compareStart === undefined ? null : new Date(filters.compareStart);

  if (start !== null && !Number.isNaN(start.getTime())) {
    params.set('start', start.toISOString());
  }
  if (end !== null && !Number.isNaN(end.getTime())) {
    params.set('end', end.toISOString());
  }
  if (compareStart !== null && !Number.isNaN(compareStart.getTime())) {
    params.set('compare_start', compareStart.toISOString());
  }
  if (filters.resolution !== undefined && performanceResolutions.has(filters.resolution)) {
    params.set('resolution', filters.resolution);
  }
  if (
    filters.routeFamily !== undefined &&
    filters.routeFamily.trim() !== '' &&
    filters.routeFamily.length <= 160
  ) {
    params.set('route_family', filters.routeFamily.trim());
  }
  if (filters.method) params.set('method', filters.method);
  if (filters.browserKind) params.set('browser_kind', filters.browserKind);
  if (filters.groupBy) params.set('group_by', filters.groupBy);
  if (filters.sort !== undefined && performanceSorts.has(filters.sort)) {
    params.set('sort', filters.sort);
  }
  if (
    filters.limit !== undefined &&
    Number.isInteger(filters.limit) &&
    filters.limit >= 1 &&
    filters.limit <= 100
  ) {
    params.set('limit', String(filters.limit));
  }

  const encoded = params.toString();

  return encoded === '' ? '' : `?${encoded}`;
}

export function performanceApiPath(
  resource: 'summary' | 'timeline' | 'routes' | 'postgres' | 'redis',
  filters: PerformanceFilters = {},
): string {
  const service = filters.serviceId?.trim();
  const base =
    service === undefined || service === ''
      ? `/api/performance/${resource}`
      : `/api/services/${encodeURIComponent(service)}/performance/${resource}`;

  return `${base}${performanceQuery(filters)}`;
}

export async function fetchPerformanceSummary(
  filters: PerformanceFilters = {},
  signal?: AbortSignal,
): Promise<PerformanceSummaryView> {
  const result = await request<PerformanceSummaryView>(performanceApiPath('summary', filters), { signal });

  return { ...result, anomalies: result.anomalies ?? [] };
}

export async function fetchPerformanceTimeline(
  filters: PerformanceFilters = {},
  signal?: AbortSignal,
): Promise<PerformanceTimelineView> {
  const result = await request<PerformanceTimelineView>(performanceApiPath('timeline', filters), { signal });

  return {
    ...result,
    points: result.points ?? [],
    events: result.events ?? [],
    deployments: result.deployments ?? [],
  };
}

export async function fetchPerformanceRoutes(
  filters: PerformanceFilters = {},
  signal?: AbortSignal,
): Promise<PerformanceRouteRow[]> {
  const result = await request<{ routes: PerformanceRouteRow[] }>(
    performanceApiPath('routes', filters),
    { signal },
  );

  return result.routes ?? [];
}

export async function fetchPerformancePostgres(
  filters: PerformanceFilters = {},
  signal?: AbortSignal,
): Promise<PostgresPerformanceRow[]> {
  const result = await request<{ metrics: PostgresPerformanceRow[] }>(
    performanceApiPath('postgres', filters),
    { signal },
  );

  return result.metrics ?? [];
}

export async function fetchPerformanceRedis(
  filters: PerformanceFilters = {},
  signal?: AbortSignal,
): Promise<RedisPerformanceRow[]> {
  const result = await request<{ metrics: RedisPerformanceRow[] }>(
    performanceApiPath('redis', filters),
    { signal },
  );

  return result.metrics ?? [];
}

export async function fetchCollectorStatuses(signal?: AbortSignal): Promise<CollectorStatusView[]> {
  const result = await request<{ collectors: CollectorStatusView[] }>('/api/collectors/status', { signal });

  return result.collectors ?? [];
}

export interface ServiceConfig {
  id: string;
  name: string;
  strategy: string;
  compose_project: string;
  compose_dir: string;
  config: Record<string, unknown>;
}

function serviceConfigPath(serviceId: string): string {
  return `/api/services/${encodeURIComponent(serviceId)}/config`;
}

export async function fetchServiceConfig(serviceId: string, signal?: AbortSignal): Promise<ServiceConfig> {
  return request<ServiceConfig>(serviceConfigPath(serviceId), { signal });
}

export async function updateServiceConfig(
  serviceId: string,
  config: Record<string, unknown>,
): Promise<ServiceConfig> {
  return request<ServiceConfig>(serviceConfigPath(serviceId), { ...jsonBody({ config }), method: 'PUT' });
}

export interface EnvCandidate {
  path: string;
  source: string;
  exists: boolean;
  readable: boolean;
  writable: boolean;
  owner?: string;
  mode?: string;
}

export interface EnvDetection {
  candidates: EnvCandidate[];
  suggested: Record<string, unknown> | null;
  setup: string[];
  warnings: string[];
}

export async function detectServiceEnv(serviceId: string, path = ''): Promise<EnvDetection> {
  const query = path === '' ? '' : `?path=${encodeURIComponent(path)}`;
  const body = await request<EnvDetection>(`${serviceConfigPath(serviceId)}/detect${query}`);

  return {
    candidates: body.candidates ?? [],
    suggested: body.suggested ?? null,
    setup: body.setup ?? [],
    warnings: body.warnings ?? [],
  };
}

export async function deleteService(serviceId: string): Promise<void> {
  await request<undefined>(`/api/services/${encodeURIComponent(serviceId)}`, { method: 'DELETE' });
}

export const METRIC_LIMIT = 10_000;

export async function fetchMetrics(serviceId: string, since: string, signal?: AbortSignal): Promise<Metric[]> {
  const query = new URLSearchParams({ since, limit: String(METRIC_LIMIT) });
  const body = await request<MetricsResponse>(
    `/api/services/${encodeURIComponent(serviceId)}/metrics?${query}`,
    { signal, cache: 'no-store' },
  );

  return body.metrics ?? [];
}

export async function fetchRules(serviceId: string, signal?: AbortSignal): Promise<AlertRule[]> {
  const body = await request<RulesResponse>(
    `/api/alerts/rules?service_id=${encodeURIComponent(serviceId)}`,
    { signal },
  );

  return body.rules ?? [];
}

export async function fetchRuleSample(serviceId: string, metric: string, signal: AbortSignal): Promise<RuleSample> {
  const query = new URLSearchParams({ service_id: serviceId, metric });
  return request<RuleSample>(`/api/alerts/rules/preview?${query}`, { signal });
}

export async function createRule(input: {
  service_id: string;
  metric: string;
  threshold: number;
  duration_secs: number;
}): Promise<AlertRule> {
  return request<AlertRule>('/api/alerts/rules', jsonBody(input));
}

export async function deleteRule(id: number): Promise<void> {
  await request<undefined>(`/api/alerts/rules/${id}`, { method: 'DELETE' });
}

export async function fetchDeploys(
  serviceId: string,
  signal?: AbortSignal,
  limit = 50,
  beforeId?: number,
): Promise<Deploy[]> {
  const query = new URLSearchParams({ limit: String(limit) });
  if (beforeId !== undefined) query.set('before_id', String(beforeId));
  const body = await request<DeploysResponse>(
    `/api/services/${encodeURIComponent(serviceId)}/deploys?${query}`,
    { signal },
  );

  return body.deploys ?? [];
}

export async function recordDeploy(
  serviceId: string,
  input: { sha: string; actor: string; outcome: string; notes: string },
): Promise<{ id: number }> {
  return request<{ id: number }>(
    `/api/services/${encodeURIComponent(serviceId)}/deploys`,
    jsonBody(input),
  );
}

export interface SessionInfo {
  authenticated: boolean;
  username: string;
  role: string;
  // True while the account holds a one-time password: every other API
  // route answers 403 password_change_required until it is replaced.
  must_change_password?: boolean;
  // The user's scope: every service, or the listed ids.
  all_services?: boolean;
  services?: string[];
  // What the user may do (see lib/access.ts). A fleet capability is
  // listed only for an all-services user.
  capabilities?: string[];
}

export async function fetchSession(): Promise<SessionInfo> {
  try {
    return await request<SessionInfo>('/api/auth/me');
  } catch (err) {
    if (isUnauthorized(err)) {
      return { authenticated: false, username: '', role: '' };
    }

    throw err;
  }
}

export async function login(username: string, password: string): Promise<void> {
  await request<undefined>('/api/auth/login', jsonBody({ username, password }));
}

export async function logout(): Promise<void> {
  await request<undefined>('/api/auth/logout', { method: 'POST' });
}

// Replaces the caller's own password. The server ends the caller's
// other sessions; this one stays signed in.
export async function changeOwnPassword(
  currentPassword: string,
  newPassword: string,
): Promise<void> {
  await request<undefined>(
    '/api/auth/password',
    jsonBody({ current_password: currentPassword, new_password: newPassword }),
  );
}

export async function startCutover(
  serviceId: string,
  target: string,
): Promise<{ target: string }> {
  return request<{ target: string }>(
    `/api/services/${encodeURIComponent(serviceId)}/cutover`,
    jsonBody({ target }),
  );
}

export async function startRollback(serviceId: string): Promise<{ target: string }> {
  return request<{ target: string }>(
    `/api/services/${encodeURIComponent(serviceId)}/rollback`,
    { method: 'POST' },
  );
}

export async function startDeploy(serviceId: string): Promise<{ target: string }> {
  return request<{ target: string }>(`/api/services/${encodeURIComponent(serviceId)}/deploy`, {
    method: 'POST',
  });
}

export interface Notification {
  id: number;
  service_id: string;
  kind: string;
  title: string;
  body: string;
  created_at: string;
  read_at: string | null;
}

export type SecuritySeverity = 'low' | 'medium' | 'high' | 'critical';
export type SecurityConfidence = 'low' | 'medium' | 'high';
export type SecurityCategory = 'posture' | 'process' | 'drift' | 'traffic';
export type SecurityFindingStatus = 'open' | 'acknowledged' | 'resolved' | 'suppressed';

export interface HostCheck {
  label?: string;
  checked_at?: string;
  state: 'ok' | 'review' | 'error' | 'stale' | 'unavailable';
  counts?: Record<string, number>;
}

export interface SecuritySummary {
  host_check?: HostCheck;
  inventory_at?: string;
  inventory_complete?: boolean;
  running_priority?: number;
  collector_suppressed?: number;
  collector_high?: number;
  collector_critical?: number;
  collector_open?: number;
  open: number;
  critical: number;
  high: number;
  suppressed: number;
  coverage_complete: boolean;
  last_observed_at?: string | null;
  collectors?: CollectorStatusView[];
}

export interface SecurityFinding {
  inventory_match?: 'running' | 'unmatched' | 'unknown' | 'external';
  id: number;
  fingerprint: string;
  episode: number;
  container_id: string;
  rule_id: string;
  category: SecurityCategory;
  severity: SecuritySeverity;
  confidence: SecurityConfidence;
  status: SecurityFindingStatus;
  occurrence_count: number;
  evidence: Record<string, string>;
  opened_at: string;
  last_seen_at: string;
  acknowledged_at?: string | null;
  acknowledged_by?: string;
  resolved_at?: string | null;
  resolved_by?: string;
  suppressed_until?: string | null;
  suppression_reason?: string;
  suppression_actor?: string;
  notification_status?: '' | 'delivered' | 'degraded';
}

export interface SecurityFindingFilters {
  inventory?: SecurityFinding['inventory_match'] | 'priority';
  status?: SecurityFindingStatus;
  severity?: SecuritySeverity;
  containerId?: string;
  source?: 'workload' | 'collector';
  q?: string;
  sort?: 'last_seen' | 'opened' | 'severity';
  limit?: number;
  offset?: number;
}

export interface SecurityPolicyBody {
  allow_privileged?: boolean;
  allow_host_pid?: boolean;
  allow_host_network?: boolean;
  allow_docker_socket?: boolean;
  allow_root?: boolean;
  allow_writable_root_fs?: boolean;
  allowed_capabilities?: string[];
  allowed_published_ports?: string[];
  allowed_executable_paths?: string[];
  allowed_writable_paths?: string[];
}

export interface SecurityPolicy extends SecurityPolicyBody {
  id: number;
  scope: 'global' | 'service' | 'container';
  scope_id: string;
  updated_by: string;
  updated_at: string;
}

export async function fetchSecuritySummary(signal?: AbortSignal): Promise<SecuritySummary> {
  return request<SecuritySummary>('/api/security/summary', { signal });
}

export async function fetchSecurityFindings(filters: SecurityFindingFilters = {}, signal?: AbortSignal): Promise<SecurityFinding[]> {
  const params = new URLSearchParams();
  if (filters.status !== undefined) params.set('status', filters.status);
  if (filters.severity !== undefined) params.set('severity', filters.severity);
  if (filters.containerId !== undefined && filters.containerId !== '') params.set('container_id', filters.containerId);
  if (filters.source !== undefined) params.set('source', filters.source);
  if (filters.inventory) params.set('inventory', filters.inventory);
  if (filters.q) params.set('q', filters.q);
  if (filters.sort !== undefined) params.set('sort', filters.sort);
  if (filters.limit !== undefined) params.set('limit', String(filters.limit));
  if (filters.offset !== undefined) params.set('offset', String(filters.offset));
  const query = params.toString();
  const body = await request<{ findings?: SecurityFinding[] }>(`/api/security/findings${query === '' ? '' : `?${query}`}`, { signal });
  return (body.findings ?? []).map(normalizeSecurityFinding);
}

export async function fetchSecurityFinding(id: number, signal?: AbortSignal): Promise<SecurityFinding> {
  return normalizeSecurityFinding(await request<SecurityFinding>(`/api/security/findings/${id}`, { signal }));
}

export async function acknowledgeSecurityFinding(id: number): Promise<SecurityFinding> {
  return normalizeSecurityFinding(await request<SecurityFinding>(`/api/security/findings/${id}/acknowledge`, { method: 'POST' }));
}

export async function resolveSecurityFinding(id: number): Promise<SecurityFinding> {
  return normalizeSecurityFinding(await request<SecurityFinding>(`/api/security/findings/${id}/resolve`, { method: 'POST' }));
}

export async function suppressSecurityFinding(id: number, reason: string, until: string | null): Promise<SecurityFinding> {
  return normalizeSecurityFinding(await request<SecurityFinding>(`/api/security/findings/${id}/suppress`, jsonBody({ reason, until })));
}

export async function fetchSecurityPolicies(signal?: AbortSignal): Promise<SecurityPolicy[]> {
  const body = await request<{ policies?: SecurityPolicy[] }>('/api/security/policies', { signal });
  return (body.policies ?? []).map(normalizeSecurityPolicy);
}

export async function createSecurityPolicy(scope: SecurityPolicy['scope'], scopeId: string, policy: SecurityPolicyBody): Promise<SecurityPolicy> {
  return normalizeSecurityPolicy(await request<SecurityPolicy>('/api/security/policies', jsonBody({ scope, scope_id: scopeId, policy })));
}

export async function updateSecurityPolicy(id: number, policy: SecurityPolicyBody): Promise<SecurityPolicy> {
  return normalizeSecurityPolicy(await request<SecurityPolicy>(`/api/security/policies/${id}`, {
    method: 'PATCH', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ policy }),
  }));
}

export async function deleteSecurityPolicy(id: number): Promise<void> {
  await request<undefined>(`/api/security/policies/${id}`, { method: 'DELETE' });
}

function normalizeSecurityFinding(finding: SecurityFinding): SecurityFinding {
  return { ...finding, evidence: finding.evidence ?? {} };
}

function normalizeSecurityPolicy(policy: SecurityPolicy): SecurityPolicy {
  return {
    ...policy,
    allowed_capabilities: policy.allowed_capabilities ?? [],
    allowed_published_ports: policy.allowed_published_ports ?? [],
    allowed_executable_paths: policy.allowed_executable_paths ?? [],
    allowed_writable_paths: policy.allowed_writable_paths ?? [],
  };
}

interface NotificationsResponse {
  notifications: Notification[];
  unread: number;
}

export async function fetchNotifications(
  serviceId: string,
  limit = 100,
  signal?: AbortSignal,
): Promise<{ notifications: Notification[]; unread: number }> {
  const params = new URLSearchParams({ limit: String(limit) });

  if (serviceId !== '') {
    params.set('service_id', serviceId);
  }

  const body = await request<NotificationsResponse>(`/api/notifications?${params.toString()}`, { signal });

  return { notifications: body.notifications ?? [], unread: body.unread ?? 0 };
}

export async function markNotificationRead(id: number): Promise<void> {
  await request<undefined>(`/api/notifications/${id}/read`, { method: 'POST' });
}

export async function markNotificationsRead(serviceId: string): Promise<{ marked: number }> {
  const params = new URLSearchParams();

  if (serviceId !== '') {
    params.set('service_id', serviceId);
  }

  const query = params.toString();

  return request<{ marked: number }>(
    `/api/notifications/read${query === '' ? '' : `?${query}`}`,
    { method: 'POST' },
  );
}

export interface AuditEntry {
  id: number;
  service_id: string | null;
  actor: string;
  action: string;
  result: string;
  detail: string;
  created_at: string;
}

interface AuditResponse {
  audit: AuditEntry[];
}

export interface StackFrame {
  function: string;
  file: string;
  line: number;
  column: number;
}

export interface Breadcrumb {
  at: string;
  category: string;
  message: string;
}

export interface Occurrence {
  id: number;
  service_id: string;
  type: string;
  message: string;
  stack: StackFrame[];
  breadcrumbs: Breadcrumb[];
  release: string;
  issue_id: number | null;
  created_at: string;
}

export interface Issue {
  id: number;
  service_id: string;
  fingerprint: string;
  title: string;
  first_seen: string;
  last_seen: string;
  count: number;
  releases: string[];
  notified_at: string | null;
  created_at: string;
}

interface IssuesResponse {
  issues: Issue[];
}

export interface IssueInboxFilters {
  service_id?: string;
  q?: string;
  release?: string;
  start?: string;
  end?: string;
  cursor?: string;
}

export interface IssueInbox {
  issues: Issue[];
  next_cursor?: string;
}

export function fetchIssueInbox(filters: IssueInboxFilters, signal?: AbortSignal): Promise<IssueInbox> {
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(filters)) {
    if (value) params.set(key, value);
  }
  return request<IssueInbox>(`/api/issues/inbox?${params.toString()}`, { signal });
}

interface IssueDetailResponse {
  issue: Issue;
  occurrences: Occurrence[];
}

export interface IssueRule {
  id: number;
  service_id: string;
  kind: string;
  threshold: number;
  window_secs: number;
  enabled: boolean;
  created_at: string;
}

interface IssueRulesResponse {
  rules: IssueRule[];
}

export async function fetchIssues(serviceId: string, signal?: AbortSignal): Promise<Issue[]> {
  const body = await request<IssuesResponse>(
    `/api/issues?service_id=${encodeURIComponent(serviceId)}`,
    { signal },
  );

  return body.issues ?? [];
}

export async function fetchOccurrences(serviceId: string, limit = 100, signal?: AbortSignal): Promise<Occurrence[]> {
  const body = await request<OccurrencesResponse>(
    `/api/issues/occurrences?service_id=${encodeURIComponent(serviceId)}&limit=${limit}`,
    { signal },
  );

  return body.occurrences ?? [];
}

interface OccurrencesResponse {
  occurrences: Occurrence[];
}

export async function fetchIssue(id: number, limit = 200): Promise<IssueDetailResponse> {
  const body = await request<IssueDetailResponse>(`/api/issues/${id}?limit=${limit}`);

  return { issue: body.issue, occurrences: body.occurrences ?? [] };
}

interface IssueLogsResponse {
  logs: LogLine[];
}

export async function fetchIssueLogs(
  id: number,
  windowSecs = 60,
  limit = 100,
): Promise<LogLine[]> {
  const params = new URLSearchParams({
    window_secs: String(windowSecs),
    limit: String(limit),
  });
  const body = await request<IssueLogsResponse>(`/api/issues/${id}/logs?${params.toString()}`);

  return body.logs ?? [];
}

export async function fetchIssueRules(serviceId: string, signal?: AbortSignal): Promise<IssueRule[]> {
  const body = await request<IssueRulesResponse>(
    `/api/issues/rules?service_id=${encodeURIComponent(serviceId)}`,
    { signal },
  );

  return body.rules ?? [];
}

export async function createIssueRule(input: {
  service_id: string;
  kind: string;
  threshold: number;
  window_secs: number;
}): Promise<IssueRule> {
  return request<IssueRule>('/api/issues/rules', jsonBody(input));
}

export async function deleteIssueRule(id: number): Promise<void> {
  await request<undefined>(`/api/issues/rules/${id}`, { method: 'DELETE' });
}

export interface LogLine {
  id: number;
  service_id: string;
  container: string;
  stream: string;
  level: string;
  line: string;
  ts: string;
  created_at: string;
}

export interface LogContext {
  anchor: LogLine;
  before: LogLine[];
  after: LogLine[];
}

interface LogsResponse {
  lines: LogLine[];
}

export interface LogSearch {
  q?: string;
  after?: string;
  before?: string;
  stream?: string;
  level?: string;
  limit?: number;
}

export async function fetchLogs(serviceId: string, search: LogSearch = {}, signal?: AbortSignal): Promise<LogLine[]> {
  const params = new URLSearchParams({ service_id: serviceId });

  if (search.q !== undefined && search.q !== '') {
    params.set('q', search.q);
  }

  if (search.after !== undefined && search.after !== '') {
    params.set('after', search.after);
  }

  if (search.before !== undefined && search.before !== '') {
    params.set('before', search.before);
  }

  if (search.stream !== undefined && search.stream !== '') {
    params.set('stream', search.stream);
  }

  if (search.level !== undefined && search.level !== '') {
    params.set('level', search.level);
  }

  if (search.limit !== undefined) {
    params.set('limit', String(search.limit));
  }

  const body = await request<LogsResponse>(`/api/logs?${params.toString()}`, { signal });

  return body.lines ?? [];
}

export interface LogStats {
  service_id: string;
  lines: number;
  drops: number;
  truncations: number;
}

export async function fetchLogStats(serviceId: string): Promise<LogStats> {
  return request<LogStats>(`/api/logs/stats?service_id=${encodeURIComponent(serviceId)}`);
}

export async function fetchLogContext(
  id: number,
  before = 20,
  after = 20,
): Promise<LogContext> {
  return request<LogContext>(`/api/logs/${id}?before=${before}&after=${after}`);
}

export interface SdkLogAttribute {
  value: string | number | boolean;
  type: string;
}

export interface SdkLogEntry {
  id: number;
  ts: string;
  level: string;
  message: string;
  attributes: Record<string, SdkLogAttribute>;
  trace_id: string;
  span_id: string;
  release: string;
}

interface SdkLogsResponse {
  lines: unknown[];
}

export interface SdkLogSearch {
  q?: string;
  after?: string;
  before?: string;
  level?: string;
  trace_id?: string;
  limit?: number;
}

function pickString(raw: Record<string, unknown>, keys: string[]): string {
  for (const key of keys) {
    const value = raw[key];

    if (typeof value === 'string') {
      return value;
    }
  }

  return '';
}

function pickNumber(raw: Record<string, unknown>, keys: string[]): number {
  for (const key of keys) {
    const value = raw[key];

    if (typeof value === 'number') {
      return value;
    }
  }

  return 0;
}

function normalizeSdkAttributes(raw: unknown): Record<string, SdkLogAttribute> {
  if (typeof raw !== 'object' || raw === null || Array.isArray(raw)) {
    return {};
  }

  const normalized: Record<string, SdkLogAttribute> = {};

  for (const [key, attr] of Object.entries(raw)) {
    if (typeof attr !== 'object' || attr === null || Array.isArray(attr)) {
      continue;
    }

    const value = (attr as Record<string, unknown>).value;

    if (typeof value !== 'string' && typeof value !== 'number' && typeof value !== 'boolean') {
      continue;
    }

    const type = (attr as Record<string, unknown>).type;
    normalized[key] = { value, type: typeof type === 'string' ? type : 'string' };
  }

  return normalized;
}

// The S20 wire shape is snake_case per repo convention; camelCase keys are
// accepted too so a small backend drift degrades instead of blanking rows.
function normalizeSdkLogEntry(raw: unknown): SdkLogEntry {
  if (typeof raw !== 'object' || raw === null) {
    return { id: 0, ts: '', level: '', message: '', attributes: {}, trace_id: '', span_id: '', release: '' };
  }

  const record = raw as Record<string, unknown>;

  return {
    id: pickNumber(record, ['id']),
    ts: pickString(record, ['ts']),
    level: pickString(record, ['level']),
    message: pickString(record, ['message']),
    attributes: normalizeSdkAttributes(record.attributes),
    trace_id: pickString(record, ['trace_id', 'traceId']),
    span_id: pickString(record, ['span_id', 'spanId']),
    release: pickString(record, ['release']),
  };
}

export async function listSdkLogs(serviceId: string, search: SdkLogSearch = {}, signal?: AbortSignal): Promise<SdkLogEntry[]> {
  const params = new URLSearchParams({ service_id: serviceId, source: 'sdk' });

  if (search.q !== undefined && search.q !== '') {
    params.set('q', search.q);
  }

  if (search.after !== undefined && search.after !== '') {
    params.set('after', search.after);
  }

  if (search.before !== undefined && search.before !== '') {
    params.set('before', search.before);
  }

  if (search.level !== undefined && search.level !== '') {
    params.set('level', search.level);
  }

  if (search.trace_id !== undefined && search.trace_id !== '') {
    params.set('trace_id', search.trace_id);
  }

  if (search.limit !== undefined) {
    params.set('limit', String(search.limit));
  }

  const body = await request<SdkLogsResponse>(`/api/logs?${params.toString()}`, { signal });

  return (body.lines ?? []).map(normalizeSdkLogEntry);
}

export async function fetchAudit(
  serviceId: string,
  bounds: { start?: string; end?: string },
  signal: AbortSignal,
): Promise<AuditEntry[]> {
  const params = new URLSearchParams({ limit: '100' });

  if (serviceId !== '') {
    params.set('service_id', serviceId);
  }
  if (bounds.start) params.set('start', bounds.start);
  if (bounds.end) params.set('end', bounds.end);

  const body = await request<AuditResponse>(`/api/audit?${params.toString()}`, { signal });

  return body.audit ?? [];
}

export interface ApiKey {
  id: number;
  service_id: string;
  key_prefix: string;
  sample_rate: number;
  revoked_at: string | null;
  created_at: string;
  last_used_at?: string | null;
}

interface KeysResponse {
  keys: ApiKey[];
}

export interface CreatedApiKey {
  id: number;
  service_id: string;
  key: string;
  key_prefix: string;
  sample_rate: number;
}

export async function fetchKeys(serviceId: string, signal?: AbortSignal): Promise<ApiKey[]> {
  const body = await request<KeysResponse>(
    `/api/keys?service_id=${encodeURIComponent(serviceId)}`,
    { signal },
  );

  return body.keys ?? [];
}

export async function createKey(serviceId: string, sampleRate: number): Promise<CreatedApiKey> {
  return request<CreatedApiKey>('/api/keys', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ service_id: serviceId, sample_rate: sampleRate }),
  });
}

export async function revokeKey(id: number): Promise<void> {
  await request<void>(`/api/keys/${id}/revoke`, { method: 'POST' });
}

export interface ManagedUser {
  id: number;
  username: string;
  role: string;
  all_services: boolean;
  services: string[];
  // True while the account is on a temporary password.
  must_change_password: boolean;
  disabled: boolean;
  created_at: string;
}

// UserAccess is a role and scope, always set together.
export interface UserAccess {
  role: string;
  all_services: boolean;
  services: string[];
}

interface UsersResponse {
  users: ManagedUser[];
}

export async function fetchUsers(): Promise<ManagedUser[]> {
  const body = await request<UsersResponse>('/api/users');

  return body.users ?? [];
}

export async function createUser(
  input: { username: string; password: string } & UserAccess,
): Promise<ManagedUser> {
  return request<ManagedUser>('/api/users', jsonBody(input));
}

export async function setUserAccess(id: number, access: UserAccess): Promise<ManagedUser> {
  return request<ManagedUser>(`/api/users/${id}/access`, {
    ...jsonBody(access),
    method: 'PUT',
  });
}

export async function setUserRole(id: number, role: string): Promise<ManagedUser> {
  return request<ManagedUser>(`/api/users/${id}/role`, jsonBody({ role }));
}

export async function resetUserPassword(id: number, password: string): Promise<void> {
  await request<undefined>(`/api/users/${id}/password`, jsonBody({ password }));
}

export async function disableUser(id: number): Promise<ManagedUser> {
  return request<ManagedUser>(`/api/users/${id}/disable`, { method: 'POST' });
}

export async function enableUser(id: number): Promise<ManagedUser> {
  return request<ManagedUser>(`/api/users/${id}/enable`, { method: 'POST' });
}

export async function deleteUser(id: number): Promise<void> {
  await request<undefined>(`/api/users/${id}`, { method: 'DELETE' });
}

export interface ImageView {
  id: string;
  repo_tags: string[];
  repo_digests: string[];
  size_bytes: number;
  created_at: string;
  containers: number;
  dangling: boolean;
  in_use: boolean;
}

export type ImageSort = 'created' | 'size' | 'name' | 'containers';
export type ImageOrder = 'asc' | 'desc';
export type ImageStatus = 'all' | 'in_use' | 'unused' | 'dangling';

export interface ImageQuery {
  page: number;
  perPage: number;
  q: string;
  sort: ImageSort;
  order: ImageOrder;
  status: ImageStatus;
}

export interface ImageSummary {
  count: number;
  size_bytes: number;
  in_use_count: number;
  unused_count: number;
  dangling_count: number;
  dangling_bytes: number;
}

export interface ImagesResponse {
  docker_polling_disabled?: boolean;
  images: ImageView[];
  freshness: ServiceFreshness;
  total: number;
  page: number;
  per_page: number;
  summary: ImageSummary;
}

export interface ImagePruneResult {
  deleted: number;
  reclaimed_bytes: number;
}

export interface ImageDeleteResult {
  deleted: string[] | number;
  untagged: string[] | number;
}

const emptyImageSummary: ImageSummary = {
  count: 0,
  size_bytes: 0,
  in_use_count: 0,
  unused_count: 0,
  dangling_count: 0,
  dangling_bytes: 0,
};

export function imagesQueryString(query: ImageQuery): string {
  const params = new URLSearchParams({
    page: String(query.page),
    per_page: String(query.perPage),
    q: query.q,
    sort: query.sort,
    order: query.order,
    status: query.status,
  });
  return params.toString();
}

export async function fetchImages(query: ImageQuery, signal?: AbortSignal): Promise<ImagesResponse> {
  const body = await request<ImagesResponse>(`/api/docker/images?${imagesQueryString(query)}`, { signal });
  const images = (body.images ?? []).map((image) => ({
    ...image,
    repo_tags: image.repo_tags ?? [],
    repo_digests: image.repo_digests ?? [],
    in_use: image.in_use ?? image.containers > 0,
  }));
  return {
    images,
    docker_polling_disabled: body.docker_polling_disabled,
    freshness: body.freshness,
    total: body.total ?? images.length,
    page: body.page ?? query.page,
    per_page: body.per_page ?? query.perPage,
    summary: body.summary ?? emptyImageSummary,
  };
}

function imagePath(id: string): string {
  return `/api/docker/images/${encodeURIComponent(id)}`;
}

export async function deleteImage(id: string): Promise<ImageDeleteResult> {
  return request<ImageDeleteResult>(imagePath(id), { method: 'DELETE' });
}

export async function addImageTag(id: string, tag: string): Promise<void> {
  await request<unknown>(`${imagePath(id)}/tags`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ tag }),
  });
}

export async function removeImageTag(id: string, tag: string): Promise<void> {
  await request<unknown>(`${imagePath(id)}/tags?${new URLSearchParams({ tag }).toString()}`, { method: 'DELETE' });
}

export async function pruneImages(): Promise<ImagePruneResult> {
  return request<ImagePruneResult>('/api/docker/images/prune', { method: 'POST' });
}

export interface DaemonSnapshot {
  server_version: string;
  architecture: string;
  operating_system: string;
  kernel_version: string;
  ncpu: number;
  mem_total_bytes: number;
  containers_running: number;
  containers_stopped: number;
  images: number;
}

export interface SelfSnapshot {
  version: string;
  uptime_secs: number;
  database_bytes: number;
}

export interface SystemSnapshot {
  cluster?: {
    paused?: boolean;
    cluster: string;
    namespace: string;
    at: string;
    stale: boolean;
    deployments: {
      uid: string;
      name: string;
      current: number;
      updated: number;
      ready: number;
      desired: number;
      available: number;
      pods?: {
        uid: string;
        name: string;
        phase: string;
        ready: boolean;
        containers: {
          name: string;
          ready: boolean;
          restarts: number;
          log_status?: 'sampled' | 'unavailable' | 'deferred';
          events?: { at: string; event: string }[];
        }[];
      }[];
      scaling?: {
        minimum: number;
        maximum: number;
        recommended: number | null;
        target: number | null;
        cpu: number | null;
        limited: boolean;
      };
    }[];
  };
  docker_polling_disabled?: boolean;
  host_freshness?: ServiceFreshness;
  machines?: {
    services?: Record<string, string>;
    checks?: { name: string; kind: string; state: 'ready' | 'failed' | 'unknown' }[];
    history?: { at: string; state: string; cpu_percent?: number; memory_percent?: number; disk_percent?: number }[];
    name: string;
    role: string;
    state: string;
    release?: string;
    observed_at?: string;
    service_id?: string;
    console?: string;
    cpu_percent?: number;
    memory_percent?: number;
    disk_percent?: number;
    uptime_secs?: number;
    restarts?: number;
    probe?: 'ready' | 'failed';
  }[];
  hostname: string;
  os: string;
  arch: string;
  uptime_secs: number | null;
  load_1: number | null;
  cpu_percent: number | null;
  mem_used_bytes: number | null;
  mem_total_bytes: number | null;
  disk_used_bytes: number | null;
  disk_total_bytes: number | null;
  docker: DaemonSnapshot | null;
  self: SelfSnapshot;
  freshness: ServiceFreshness;
}

export async function fetchSystem(signal?: AbortSignal): Promise<SystemSnapshot> {
  return request<SystemSnapshot>('/api/system', { signal });
}

export interface FleetContainer {
  id: string;
  name: string;
  project: string;
  managed: boolean;
  service_id?: string | null;
  state: string;
  status?: string;
  classification: 'managed' | 'approved_observed' | 'unknown' | 'ignored' | 'missing_expected';
  current: boolean;
  present: boolean;
  health: string;
  cpu_percent: number | null;
  mem_bytes: number | null;
  mem_limit: number | null;
  restarts: number | null;
  sampled_at?: string;
  first_seen_at?: string;
  last_seen_at?: string;
  absent_at?: string | null;
  risk_counts: { critical: number; high: number; medium: number; low: number };
}

export interface ContainerFreshness {
  reconciled_at: string | null;
  complete: boolean;
  stale: boolean;
  last_error_category?: string;
  observed_count: number;
}

export interface ProjectCoverage {
  project: string;
  recent: number;
  stale: number;
  missing: number;
  stopped: number;
  absent: number;
  managed: number;
}

export interface FleetCoverage {
  as_of: string;
  projects: ProjectCoverage[];
}

export interface FleetContainersResponse {
  coverage?: FleetCoverage;
  containers: FleetContainer[];
  freshness: ContainerFreshness;
}

export interface FleetContainerSummary {
  total: number;
  critical: number;
  unknown: number;
  stopped: number;
  freshness: ContainerFreshness;
}

export async function fetchFleetContainerSummary(signal?: AbortSignal): Promise<FleetContainerSummary> {
  return request<FleetContainerSummary>('/api/system/containers?view=summary', { signal });
}

export async function fetchFleetContainerPage(
  query: { offset: number; limit: number; sort: string; filter: string; search: string; project?: string },
  signal: AbortSignal,
): Promise<FleetContainersResponse> {
  const params = new URLSearchParams({
    limit: String(query.limit), offset: String(query.offset), sort: query.sort,
  });
  params.set('coverage', 'projects');
  if (query.project !== undefined) params.set('project', query.project);
  if (query.filter !== 'all') params.set('filter', query.filter);
  if (query.search !== '') params.set('q', query.search);
  const body = await request<FleetContainersResponse>(`/api/system/containers?${params}`, { signal });
  if (!body.freshness) throw new Error('Container inventory response did not include freshness metadata');
  return { containers: body.containers ?? [], freshness: body.freshness, coverage: body.coverage };
}

export interface SafeContainerInspection {
  coverage_complete: boolean;
  user: string;
  entrypoint_hash?: string;
  command_hash?: string;
  privileged: boolean;
  readonly_root_fs: boolean;
  cap_add: string[];
  pid_mode?: string;
  ipc_mode?: string;
  network_mode?: string;
  restart_policy?: string;
  memory_bytes?: number;
  nano_cpus?: number;
  pids_limit?: number | null;
  mounts: { type: string; destination: string; writable: boolean }[];
  has_docker_socket: boolean;
}

export interface ContainerDetailResponse {
  container: FleetContainer;
  image: string;
  image_id: string;
  inspection: SafeContainerInspection;
}

export async function fetchContainer(id: string): Promise<ContainerDetailResponse> {
  return request<ContainerDetailResponse>(`/api/system/containers/${encodeURIComponent(id)}`);
}

export interface HistoryPoint {
  ts: string;
  value: number;
}

export async function fetchSystemHistory(
  hours: number,
  signal?: AbortSignal,
): Promise<Record<'cpu' | 'mem' | 'load', HistoryPoint[]>> {
  const params = new URLSearchParams({ metric: 'all', hours: String(hours) });
  const body = await request<{ series: Record<'cpu' | 'mem' | 'load', HistoryPoint[]> }>(
    `/api/system/history?${params.toString()}`, { signal },
  );

  return body.series;
}

export interface DatabaseView {
  id: string;
  label: string;
  configured: boolean;
  reachable: boolean;
  container?: string;
  image?: string;
  status: string;
  observed_at?: string;
  version?: string | null;
  size_bytes?: number | null;
  connections_used?: number | null;
  connections_max?: number | null;
  uptime_secs?: number | null;
  used_memory_bytes?: number | null;
  integrity?: string | null;
  last_backup_at?: string | null;
}

export interface DatabasesResponse {
  docker_polling_disabled?: boolean;
  databases: DatabaseView[];
  inventory_status: 'waiting' | 'current' | 'stale' | 'unavailable';
  docker_observed_at?: string;
}

export interface DatabaseBackup {
  name: string;
  size_bytes: number;
  created_at: string;
  sha256: string;
}

interface DatabaseBackupsResponse {
  backups: DatabaseBackup[];
}

export interface DatabaseJob {
  id: number | string;
  kind: string;
  target: string;
  status: string;
  detail: string;
  started_at: string;
  finished_at?: string | null;
}

interface DatabaseJobsResponse {
  jobs: DatabaseJob[];
}

interface DatabaseJobStartResponse {
  id: number | string;
  status: string;
}

export async function fetchDatabases(signal?: AbortSignal): Promise<DatabasesResponse> {
  return request<DatabasesResponse>('/api/databases', { signal });
}

export async function fetchDatabaseBackups(signal?: AbortSignal): Promise<DatabaseBackup[]> {
  const body = await request<DatabaseBackupsResponse>('/api/databases/backups', { signal });

  return body.backups ?? [];
}

export async function startDatabaseBackup(): Promise<DatabaseJobStartResponse> {
  return request<DatabaseJobStartResponse>('/api/databases/backups', { method: 'POST' });
}

export async function fetchDatabaseJobs(signal?: AbortSignal): Promise<DatabaseJob[]> {
  const body = await request<DatabaseJobsResponse>('/api/databases/jobs', { signal });

  return body.jobs ?? [];
}

export async function fetchDatabaseJob(id: number | string): Promise<DatabaseJob> {
  return request<DatabaseJob>(`/api/databases/jobs/${encodeURIComponent(String(id))}`);
}

export async function verifyDatabaseBackup(name: string): Promise<{ name: string; ok: boolean }> {
  return request<{ name: string; ok: boolean }>(
    `/api/databases/backups/${encodeURIComponent(name)}/verify`,
    { method: 'POST' },
  );
}

export async function startDatabaseRestore(name: string): Promise<DatabaseJobStartResponse> {
  return request<DatabaseJobStartResponse>('/api/databases/restore', jsonBody({ name }));
}

export type OnboardingStrategy = 'recreate' | 'bluegreen';

export interface OnboardingSuggest {
  container: string;
  service_id: string;
  strategy: string;
  compose_project: string;
  compose_dir: string;
  service: string;
  health_url: string;
  public_url: string;
  deploy_script: string;
  rollback_script: string;
  blue_service?: string;
  green_service?: string;
  blue_target?: string;
  green_target?: string;
  blue_url?: string;
  green_url?: string;
  nginx_conf?: string;
  marker?: string;
  cutover_script?: string;
  confidence: string;
  reasons: string[];
  warnings: string[];
}

export async function suggestService(container: string, signal?: AbortSignal, verifyHealth = true): Promise<OnboardingSuggest> {
  const params = new URLSearchParams({ container });
  if (!verifyHealth) params.set('probe', 'false');
  const body = await request<OnboardingSuggest>(`/api/onboarding/suggest?${params.toString()}`, { signal });

  return {
    ...body,
    reasons: body.reasons ?? [],
    warnings: body.warnings ?? [],
  };
}

export interface CreateServiceInput {
  id: string;
  name?: string;
  strategy: OnboardingStrategy;
  compose_project: string;
  compose_dir: string;
  config: Record<string, string>;
}

export interface CreatedService {
  id: string;
  strategy: string;
}

export async function createService(input: CreateServiceInput): Promise<CreatedService> {
  return request<CreatedService>('/api/services', jsonBody(input));
}

// --- Environment & secrets pillar (S29) ---------------------------------
//
// Secret entries always arrive masked (`value: null, masked: true`); the only
// way a secret value reaches the browser is an explicit admin reveal call.

export type EnvEntryState = 'applied' | 'added' | 'changed' | 'removed';
export type EnvNotConfiguredReason = 'key_missing' | 'no_target';

export interface EnvTarget {
  path: string;
  owner: string;
  mode: string;
}

export interface EnvEntry {
  key: string;
  is_secret: boolean;
  value: string | null;
  masked: boolean;
  updated_by: string;
  updated_at: string;
  state: EnvEntryState;
  required: boolean;
  // Optional: the value currently applied on the host when `state` is
  // `changed`. Lets the UI offer "undo this change" without a guess.
  applied_value?: string | null;
}

export interface EnvRevisionSummary {
  id: number | string;
  created_at: string;
  created_by: string;
  summary: string;
}

export interface EnvValidation {
  ok: boolean;
  lines: string[];
  at: string;
  // Optional structured hints; the UI falls back to parsing `lines`.
  missing_required?: string[];
  required_keys?: string[];
}

export interface EnvFleetSummary {
  service_id: string;
  configured: boolean;
  reason?: string;
  target_path?: string;
  key_count: number;
  secret_count: number;
  pending_count: number;
  last_applied_at?: string;
  apply_in_progress: boolean;
}

export async function fetchEnvFleet(signal?: AbortSignal): Promise<EnvFleetSummary[]> {
  const result = await request<{ services: EnvFleetSummary[] }>('/api/env/overview', { signal });
  return result.services ?? [];
}

export interface EnvOverview {
  configured: boolean;
  reason?: EnvNotConfiguredReason;
  target: EnvTarget | null;
  entries: EnvEntry[];
  applied_revision: EnvRevisionSummary | null;
  pending_count: number;
  last_validation: EnvValidation | null;
  apply_in_progress: boolean;
  // Optional: id of the run behind `apply_in_progress`, when the API has one.
  active_run_id?: string | null;
  // Nothing was ever imported or applied and the host file already has
  // keys: the server refuses Apply (env_import_required) until an import.
  import_required: boolean;
}

export interface EnvDiff {
  added: string[];
  changed: string[];
  removed: string[];
  // Digest of the file an apply would write. The server sends it only
  // to users who may apply; it is '' for everyone else.
  rendered_sha256: string;
}

export interface EnvImportResult {
  imported: number;
  skipped: number;
  secret_guessed: number;
}

export type EnvApplyStep = 'render' | 'validate' | 'write' | 'restart' | 'probe' | 'done' | 'failed';
export type EnvRunStatus = 'running' | 'done' | 'failed';

export interface EnvRunStep {
  name: string;
  // The server reports `succeeded`; the stepper's own vocabulary is `done`.
  status: 'pending' | 'running' | 'succeeded' | 'done' | 'failed';
  message: string;
  at: string;
}

export interface EnvRun {
  id: string;
  service_id: string;
  status: EnvRunStatus;
  started_at: string;
  finished_at: string | null;
  steps: EnvRunStep[];
  error?: string | null;
  validation_lines?: string[];
  restored?: boolean;
}

export interface EnvRevision extends EnvRevisionSummary {
  // Key names (never values) that this revision added, changed or removed
  // relative to its predecessor.
  added: string[];
  changed: string[];
  removed: string[];
  rendered_sha256: string;
  applied: boolean;
}

function envPath(serviceId: string, suffix = ''): string {
  return `/api/services/${encodeURIComponent(serviceId)}/env${suffix}`;
}

function envEntryPath(serviceId: string, key: string, suffix = ''): string {
  return envPath(serviceId, `/entries/${encodeURIComponent(key)}${suffix}`);
}

export async function fetchEnv(serviceId: string): Promise<EnvOverview> {
  const body = await request<EnvOverview>(envPath(serviceId));

  return {
    ...body,
    entries: body.entries ?? [],
    target: body.target ?? null,
    applied_revision: body.applied_revision ?? null,
    last_validation: body.last_validation ?? null,
    pending_count: body.pending_count ?? 0,
    apply_in_progress: body.apply_in_progress === true,
    import_required: body.import_required === true,
  };
}

export async function putEnvEntry(
  serviceId: string,
  key: string,
  input: { value: string; is_secret: boolean },
): Promise<EnvEntry> {
  return request<EnvEntry>(envEntryPath(serviceId, key), { ...jsonBody(input), method: 'PUT' });
}

export async function deleteEnvEntry(serviceId: string, key: string): Promise<void> {
  await request<undefined>(envEntryPath(serviceId, key), { method: 'DELETE' });
}

export async function revealEnvEntry(serviceId: string, key: string): Promise<{ value: string }> {
  return request<{ value: string }>(envEntryPath(serviceId, key, '/reveal'), { method: 'POST' });
}

export async function fetchEnvDiff(serviceId: string): Promise<EnvDiff> {
  const body = await request<EnvDiff>(envPath(serviceId, '/diff'));

  return {
    added: body.added ?? [],
    changed: body.changed ?? [],
    removed: body.removed ?? [],
    rendered_sha256: body.rendered_sha256 ?? '',
  };
}

export async function discardEnvChanges(serviceId: string): Promise<void> {
  await request<undefined>(envPath(serviceId, '/discard'), { method: 'POST' });
}

export async function importEnvFile(serviceId: string, replace = false): Promise<EnvImportResult> {
  return request<EnvImportResult>(envPath(serviceId, '/import'), jsonBody({ replace }));
}

export async function applyEnv(
  serviceId: string,
  // rendered_sha256 is the digest of the reviewed diff. The server
  // refuses the apply (env_pending_changed) if anything was staged since.
  input: { confirm: string; summary: string; rendered_sha256?: string },
): Promise<{ run_id: string }> {
  return request<{ run_id: string }>(envPath(serviceId, '/apply'), jsonBody(input));
}

export async function fetchEnvRun(serviceId: string, runId: string): Promise<EnvRun> {
  const body = await request<EnvRun & { run_id?: string }>(envPath(serviceId, `/runs/${encodeURIComponent(runId)}`));

  // The server names the id `run_id`; older fixtures used `id`.
  return { ...body, id: body.id ?? body.run_id ?? runId, steps: body.steps ?? [] };
}

export async function fetchEnvRevisions(serviceId: string): Promise<EnvRevision[]> {
  const body = await request<EnvRevision[] | { revisions: EnvRevision[] }>(envPath(serviceId, '/revisions'));

  const revisions = Array.isArray(body) ? body : (body.revisions ?? []);

  // The digest is absent for users who may not apply.
  return revisions.map((revision) => ({ ...revision, rendered_sha256: revision.rendered_sha256 ?? '' }));
}

export async function rollbackEnvRevision(
  serviceId: string,
  revisionId: string,
  confirm: string,
): Promise<{ run_id: string }> {
  return request<{ run_id: string }>(
    envPath(serviceId, `/revisions/${encodeURIComponent(revisionId)}/rollback`),
    jsonBody({ confirm }),
  );
}

export interface StorageCapacity {
  status: 'ok' | 'warning' | 'blocked' | 'unknown';
  stale: boolean;
  sampled_at: string | null;
  total_bytes: number | null;
  free_bytes: number | null;
  floor_bytes: number | null;
  warning_bytes: number | null;
  growth_bytes_per_day: number | null;
  hours_to_floor: number | null;
  history: { sampled_at: string; free_bytes: number }[];
}

export interface BackupStorage {
  available: boolean;
  raw_count: number;
  raw_bytes: number;
  archive_count: number;
  archive_bytes: number;
  keep_raw: number;
  compression_enabled: boolean;
  latest_at?: string;
  over_retention: number;
}

export interface StorageApplication {
  name: string;
  containers: number;
  volumes: number;
  writable_bytes: number;
  volume_bytes: number;
  unknown_sizes: number;
}

export interface StorageCleanup {
  protected_images: number;
  dangling_images: number;
  dangling_bytes: number;
  cache_bytes: number;
  cache_budget_bytes: number;
  cache_review_bytes: number;
  cache_review_count: number;
  unknown_sizes: number;
}

export interface StorageAdmission {
  status: 'ready' | 'busy' | 'blocked' | 'unknown';
  reason: 'disk' | 'memory' | 'cpu' | 'active' | 'unknown' | '';
  enforced: boolean;
}

export interface StorageUsage {
 applications?: StorageApplication[];
 cleanup?: StorageCleanup | null;
 admission?: StorageAdmission;
 capacity?: StorageCapacity;
 backups?: BackupStorage;
 sampled_at: string;
 image_layers_bytes: number | null;
 entries: { id: string; name: string; kind: string; size_bytes: number | null; status: string; project?: string }[];
 freshness: ServiceFreshness;
 /** Parts not measured in the last collection; older servers omit it. */
 missing?: StoragePart[] | null;
}

export type StoragePart = 'images' | 'containers' | 'volumes' | 'build_cache';

export function fetchStorageUsage(signal?: AbortSignal): Promise<StorageUsage> {
 return request<StorageUsage>('/api/storage/usage', { signal });
}

export interface BucketConnection { configured: boolean; writable: boolean; buckets: string[] }
export interface StorageConnectionInput { endpoint: string; region: string; access_key: string; secret_key: string; buckets?: string[]; writable?: boolean }
export interface BucketObject { key: string; size: number; modified: string; folder: boolean }
export interface ObjectPage { objects: BucketObject[]; next: string }
export function fetchBuckets(): Promise<BucketConnection> { return request('/api/storage/buckets'); }
export function discoverBuckets(connection: StorageConnectionInput): Promise<{ buckets: string[] }> {
  return request('/api/storage/connection/discover', jsonBody(connection));
}
export function saveStorageConnection(connection: StorageConnectionInput): Promise<BucketConnection> {
  return request('/api/storage/connection', jsonBody(connection));
}
// Rows per page the server accepts for a listing (validated server-side too).
export const objectPageSizes = [50, 100, 250, 500, 1000] as const;
export type ObjectPageSize = (typeof objectPageSizes)[number];
export const defaultObjectPageSize: ObjectPageSize = 100;
export function isObjectPageSize(value: number): value is ObjectPageSize {
  return (objectPageSizes as readonly number[]).includes(value);
}
export function fetchObjects(
  bucket: string,
  prefix: string,
  after: string,
  limit: ObjectPageSize = defaultObjectPageSize,
  signal?: AbortSignal,
): Promise<ObjectPage> {
  const query = new URLSearchParams({ bucket, prefix, after, limit: String(limit) });
  return request(`/api/storage/objects?${query}`, { signal });
}
export function objectAction<T>(body: { action: string; bucket: string; key: string; filename?: string; confirmation?: string }): Promise<T> {
  return request('/api/storage/action', jsonBody(body));
}

export interface DeveloperOverview {
  installation?: string;
  disabled?: boolean;
  grants: Array<{ID:string; Label:string; Subject:string; Issuer:string; Services:string[]; Environment:string; Logs:boolean; Diagnostics?:boolean; Metadata:boolean; Propose:boolean; Expires:number; LastUsed:number; Revoked:number}>;
  services: Record<string,{Environment:string; Owner:string; Revision:string; ObservedAt:number; Entries:Record<string,unknown>|null}>;
  changes: Array<{ID:string; Service:string; Subject:string; Name:string; Environment:string; Classification:string; Phase:string; Revision:string; Operation:string; State:string; Reason:string; Evidence:string}>;
  history: Array<{At:number; Actor:string; GrantID:string; Action:string; Target:string; Count:number; Result:string; Request:string}>;
}
export function developerOverview(signal:AbortSignal) {
  return request<DeveloperOverview>('/api/developer-grants',{signal, cache:'no-store'});
}
export function developerCommand(path:string,body:unknown) {
  return request<{Token?:string; Grant?:{ID:string}; disabled?:boolean}|null>('/api/developer-grants'+path,jsonBody(body));
}

export interface ResourceSample {
  id: string;
  name: string;
  service_id: string;
  generation: string;
  at: string;
  cpu: number | null;
  memory: number | null;
  anon: number | null;
  anon_growth: number | null;
  cache: number | null;
  limit: number | null;
  oom: number | null;
  write_bps: number | null;
}

export interface ResourceProcess {
  pid: number;
  name: string;
  cpu: number | null;
  rss: number | null;
  write_bps: number | null;
}

export interface ProfileStack {
  frames: string[];
  count: number;
}

export interface CPUProfile {
  id: string;
  generation: string;
  started_at: string;
  state: 'running' | 'complete' | 'failed' | 'cancelled';
  reason: string;
  stacks: ProfileStack[];
}

export function fetchDiagnostics(signal: AbortSignal) {
  return request<{ enabled: boolean; samples: ResourceSample[] }>('/api/diagnostics', { signal, cache: 'no-store' });
}

function diagnosticPath(id: string) {
  return `/api/diagnostics/${encodeURIComponent(id)}`;
}

export function fetchResourceHistory(id: string, signal: AbortSignal, historical: boolean) {
  return request<{ samples: ResourceSample[]; ready: boolean; reason: string; profiles: CPUProfile[] }>(
    diagnosticPath(id) + (historical ? '?hours=168' : ''), { signal, cache: 'no-store' },
  );
}

export function fetchResourceProcesses(id: string, generation: string, signal: AbortSignal) {
  return request<{ processes: ResourceProcess[]; truncated: boolean }>(
    `${diagnosticPath(id)}/processes?generation=${encodeURIComponent(generation)}`, { signal, cache: 'no-store' },
  );
}

export function fetchProfileStatus(id: string, signal: AbortSignal) {
  return request<{ profiles: CPUProfile[] }>(`${diagnosticPath(id)}/status`, { signal, cache: 'no-store' });
}

export function captureProfile(id: string, generation: string) {
  return request<CPUProfile>(`${diagnosticPath(id)}/profiles`, jsonBody({ generation }));
}

export function cancelProfile(id: string, profileId: string) {
  return request<{ ok: boolean }>(`${diagnosticPath(id)}/cancel`, jsonBody({ id: profileId }));
}

export interface WorkloadReport {
  lines: number; partial: boolean; runtimeSamples: number; elapsedMs: number;
  workerCpuMs: number; maxRssMiB: number; maxLagMs: number; jobs: number;
  jobCpuMs: number; jobWallMs: number; jobPeakMiB: number; maxJobCpuMs: number;
  peakAt?: string; queueSamples: number; maxQueueMs: number; http: number;
  errors: number; timed: number; maxResponseMs: number;
}

export function fetchWorkload(id: string, after: string, before: string, signal: AbortSignal) {
  const params = new URLSearchParams({ after, before });
  return request<WorkloadReport>(`/api/services/${encodeURIComponent(id)}/workload?${params}`, { signal, cache: 'no-store' });
}

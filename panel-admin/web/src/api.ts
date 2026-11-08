let csrf = "";
let unauthorized = () => {};
export function setSession(token: string, onUnauthorized: () => void) {
  csrf = token;
  unauthorized = onUnauthorized;
}
export class APIError extends Error {
  constructor(
    message: string,
    readonly status: number,
  ) {
    super(message);
  }
}
export async function api<T>(
  path: string,
  method = "GET",
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  const response = await fetch(`/api/admin${path}`, {
    method,
    signal,
    credentials: "same-origin",
    headers: {
      ...(body === undefined ? {} : { "Content-Type": "application/json" }),
      ...(method === "GET" ? {} : { "X-CSRF-Token": csrf }),
    },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const data = await response.json().catch(() => ({}));
  if (!response.ok) {
    if (response.status === 401 && path !== "/login") unauthorized();
    throw new APIError(data.error || "请求失败，请稍后重试", response.status);
  }
  return data as T;
}
export type Session = { name: string; csrf_token: string };
export type Page<T> = {
  items: T[];
  total: number;
  page: number;
  page_size: number;
};
export type Settings = {
  port: number;
  public_port: number;
  transport: string;
  security: string;
  server_name: string;
  path: string;
  service_name: string;
  method: string;
  server_key?: string;
  udp: boolean;
  flow?: string;
  allow_udp443?: boolean;
  xhttp_mode?: string;
  vless_encryption?: boolean;
  vless_private_key?: string;
  reality?: {
    target: string;
    server_names: string[];
    private_key?: string;
    public_key?: string;
    short_ids: string[];
    fingerprint: string;
  };
};
export type NodeRuntime = {
  users_status_version: number;
  applied_users_revision: string;
  users_error: string;
  state: string;
  listener_ready: boolean;
  last_seen_at: string;
  applied_config_revision: string;
  applied_rules_revision: string;
  rules_disabled: boolean;
  xrayr_version: string;
  core_version: string;
  pending_batches: number;
  pending_bytes: number;
  unsaved_bytes: number;
  storage_bytes: number;
  oldest_pending_at: string | null;
  last_error: string;
  traffic_error: string;
  storage_error: string;
};
export type AuditRuntime = {
  node_id: number;
  node_name?: string;
  last_seen_at: string;
  pending_events: number;
  pending_hits: number;
  storage_bytes: number;
  buffered_events: number;
  buffered_hits: number;
  dropped_total: number;
  oldest_pending_at: string | null;
  last_success_at: string | null;
  last_error: string;
  storage_error: string;
  fresh?: boolean;
};
export type Node = {
  traffic_reset_day: number;
  next_traffic_reset_at: string | null;
  last_traffic_reset_at: string | null;
  access_state: string;
  audit_runtime: AuditRuntime | null;
  audit_runtime_fresh: boolean;
  runtime: NodeRuntime | null;
  runtime_fresh: boolean;
  listening: boolean;
  desired_users_revision?: string;
  desired_config_revision?: string;
  desired_rules_revision?: string;
  certificate_id: number;
  certificate_status: {
    status: string;
    applied_revision: number;
    certificate_id: number;
  } | null;
  id: number;
  name: string;
  address: string;
  protocol: string;
  enabled: boolean;
  speed_limit: number;
  traffic_limit: number;
  traffic_rate: number;
  upload: number;
  download: number;
  allowed_ips: string[];
  settings: Settings;
  online: boolean;
  last_seen_at: string | null;
  last_seen_ip: string;
};
export type User = {
  portal_email: string;
  portal_disabled: boolean;
  access_state: string;
  id: number;
  name: string;
  enabled: boolean;
  quota: number;
  upload: number;
  download: number;
  speed_limit: number;
  ip_limit: number;
  expires_at: string | null;
  node_ids: number[];
};
export type Online = {
  node_id: number;
  user_id: number;
  ip: string;
  last_seen_at: string;
};
export type Audit = {
  id: number;
  admin_id: number;
  action: string;
  resource: string;
  ip: string;
  created_at: string;
};
export type Dashboard = {
  nodes: number;
  online_nodes: number;
  listening_nodes: number;
  users: number;
  enabled_users: number;
  online_users: number;
  online_ips: number;
  traffic: { upload: number; download: number };
  daily: { day: string; upload: number; download: number }[];
  public_url: string;
};

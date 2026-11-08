import { APIError } from "./api";
let token = "";
let expired = () => {};
export function setUserSession(
  csrf: string | undefined,
  onExpired: () => void,
) {
  if (csrf !== undefined) token = csrf;
  expired = onExpired;
}
export async function userApi<T>(
  path: string,
  method = "GET",
  body?: unknown,
): Promise<T> {
  const response = await fetch(`/api/user${path}`, {
    method,
    credentials: "same-origin",
    headers: {
      ...(body === undefined ? {} : { "Content-Type": "application/json" }),
      ...(method === "GET" ? {} : { "X-CSRF-Token": token }),
    },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const data = await response.json().catch(() => ({}));
  if (!response.ok) {
    if (response.status === 401 && path !== "/login" && path !== "/register")
      expired();
    throw new APIError(data.error || "请求失败，请稍后重试", response.status);
  }
  return data as T;
}
export type PublicSite = {
  name: string;
  tagline: string;
  description: string;
  announcement: string;
  support_url: string;
  registration_enabled: boolean;
};
export type UserSession = {
  role: "user";
  name: string;
  email: string;
  email_verified_at: string | null;
  csrf_token: string;
};
export type PortalProfile = {
  role: "user";
  user: {
    id: number;
    name: string;
    email: string;
    enabled: boolean;
    access_state: string;
    quota: number;
    upload: number;
    download: number;
    expires_at: string | null;
    speed_limit: number;
    ip_limit: number;
    created_at: string;
  };
  eligible_nodes: number;
  daily: { day: string; upload: number; download: number }[];
};
export async function publicSite(): Promise<PublicSite> {
  const response = await fetch("/api/public/site", {
    credentials: "same-origin",
  });
  const data = await response.json();
  if (!response.ok) throw new Error(data.error || "站点信息暂时不可用");
  return data;
}

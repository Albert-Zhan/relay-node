export type Ticket = {
  id: number;
  user_id: number;
  subject: string;
  category: string;
  status: string;
  created_at: string;
  updated_at: string;
};
export type TicketMessage = {
  id: number;
  sender_kind: string;
  body: string;
  created_at: string;
};
export type Thread = {
  ticket: Ticket;
  messages: TicketMessage[];
  has_more: boolean;
};
export type Article = {
  id: number;
  title: string;
  category: string;
  client_key: string;
  platform: string;
  body: string;
  published: boolean;
  sort_order: number;
};
export type ClientGuide = {
  id: number;
  client_key: string;
  name: string;
  platforms: string;
  format: string;
  import_scheme: string;
  download_url: string;
  description: string;
  enabled: boolean;
  sort_order: number;
};
export type Maintenance = {
  id: number;
  node_id: number;
  title: string;
  body: string;
  starts_at: string;
  ends_at: string | null;
  enabled: boolean;
};
export const platforms: Record<string, string> = {
  all: "全部平台",
  windows: "Windows",
  macos: "macOS",
  linux: "Linux",
  ios: "iOS / iPadOS",
  android: "Android",
};
export const ticketStates: Record<string, string> = {
  waiting_staff: "等待客服回复",
  waiting_user: "等待用户回复",
  closed: "已关闭",
};
export const ticketCategories: Record<string, string> = {
  technical: "连接与客户端",
  billing: "套餐与账单",
  general: "其他问题",
};
export async function publicGet<T>(path: string): Promise<T> {
  const r = await fetch(`/api/public${path}`);
  const d = await r.json();
  if (!r.ok) throw new Error(d.error || "内容暂时不可用");
  return d as T;
}
export function currentPlatform() {
  const ua = navigator.userAgent.toLowerCase();
  if (
    /iphone|ipad|ipod/.test(ua) ||
    (/macintosh/.test(ua) && navigator.maxTouchPoints > 1)
  )
    return "ios";
  if (ua.includes("android")) return "android";
  if (ua.includes("windows")) return "windows";
  if (ua.includes("mac")) return "macos";
  if (ua.includes("linux")) return "linux";
  return "all";
}
export function importLink(scheme: string, url: string, name: string) {
  if (scheme === "sing-box")
    return `sing-box://import-remote-profile?url=${encodeURIComponent(url)}#${encodeURIComponent(name)}`;
  if (scheme === "flclash" || scheme === "clash")
    return `${scheme}://install-config?url=${encodeURIComponent(url)}&name=${encodeURIComponent(name)}`;
  return "";
}

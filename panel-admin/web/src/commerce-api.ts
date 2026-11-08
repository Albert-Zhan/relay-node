export type Price = {
  id?: number;
  product_id?: number;
  label: string;
  amount: number;
  months: number;
  days: number;
};
export type Product = {
  id: number;
  name: string;
  description: string;
  kind: string;
  enabled: boolean;
  sort_order: number;
  quota: number;
  speed_limit: number;
  ip_limit: number;
  node_ids?: number[];
  target_product_id: number;
  reset_unit: string;
  reset_every: number;
  stock: number;
  sale_count: number;
  per_user_limit: number;
  new_user_only: boolean;
  prices: Price[];
};
export type Coupon = {
  id: number;
  code: string;
  kind: string;
  value: number;
  enabled: boolean;
  product_id: number;
  min_amount: number;
  max_uses: number;
  per_user_limit: number;
  used_count: number;
  expires_at: string | null;
};
export type Order = {
  checkout_mode: string;
  wallet_reserved: number;
  wallet_paid: number;
  id: number;
  number: string;
  user_id: number;
  product_id: number;
  product_name: string;
  kind: string;
  original_amount: number;
  amount: number;
  discount: number;
  coupon_code: string;
  status: string;
  payment_method: string;
  payment_note: string;
  paid_at: string | null;
  activated_at: string | null;
  expires_at: string | null;
  created_at: string;
  detail?: { product: Product; price: Price };
};
export type Billing = {
  wallet: { user_id: number; balance: number };
  service: {
    product_name: string;
    product_id: number;
    base_quota: number;
    reset_unit: string;
    reset_every: number;
    next_reset_at: string | null;
    last_reset_at: string | null;
  } | null;
  queued: number;
  expires_at: string | null;
  enabled: boolean;
  entries: {
    id: number;
    amount: number;
    balance_after: number;
    note: string;
    created_at: string;
  }[];
  cycles: { id: number; upload: number; download: number; reset_at: string }[];
  total: number;
  page: number;
  page_size: number;
};
export type Listing<T> = {
  items: T[];
  total: number;
  page: number;
  page_size: number;
};
export const kinds: Record<string, string> = {
  plan: "套餐",
  time: "时间包",
  traffic: "流量包",
  topup: "余额充值",
};
export const states: Record<string, string> = {
  pending: "待支付",
  paid: "已完成",
  queued: "待生效",
  active: "使用中",
  expired: "已到期",
  cancelled: "已取消",
  refunded: "已退至余额",
};
export function money(n: number) {
  return `¥${(n / 100).toFixed(2)}`;
}
export function amount(value: string) {
  value = value.trim();
  if (!/^-?\d+(\.\d{1,2})?$/.test(value.trim()))
    throw new Error("金额最多保留两位小数");
  const negative = value.startsWith("-"),
    parts = value.replace("-", "").split(".");
  const n = Number(parts[0]) * 100 + Number((parts[1] || "").padEnd(2, "0"));
  if (!Number.isSafeInteger(n) || n > 1_000_000_000_000)
    throw new Error("金额超出允许范围");
  return negative ? -n : n;
}
export function volume(n: number) {
  return n ? `${(n / 1024 ** 3).toFixed(2)} GiB` : "不限量";
}
export function term(p: Price) {
  return p.months ? `${p.months} 个月` : p.days ? `${p.days} 天` : "按次";
}
export function resetLabel(unit: string, every: number) {
  return unit === "none"
    ? "有效期内不重置"
    : `每 ${every} ${unit === "month" ? "个月" : "天"}重置`;
}
export function when(s: string | null) {
  return s ? new Date(s).toLocaleString("zh-CN", { hour12: false }) : "—";
}
export function errorText(e: unknown) {
  return e instanceof Error ? e.message : "操作失败，请重试";
}

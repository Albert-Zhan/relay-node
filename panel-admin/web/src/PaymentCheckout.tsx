import { useEffect, useRef, useState } from "react";
import { api } from "./api";
import { userApi } from "./portal-api";
import { useCapabilities } from "./AccountEmail";
import {
  money,
  when,
  errorText,
  type Order,
  type Listing,
} from "./commerce-api";
import { Field } from "./FormField";
import { BillingPagination, CommerceDialog } from "./CommerceShared";
export type Payment = {
  wallet_amount: number;
  id: number;
  number: string;
  order_id: number;
  user_id: number;
  provider: string;
  amount: number;
  currency: string;
  status: string;
  provider_status: string;
  provider_id: string;
  checkout: string;
  issue: string;
  paid_at: string | null;
  expires_at: string;
  created_at: string;
};
type PaymentList = { order: Order; items: Payment[] };
const names: Record<string, string> = {
  alipay: "支付宝当面付",
  cryptomus: "Cryptomus",
};
const status: Record<string, string> = {
  pending: "等待付款确认",
  paid: "付款已确认",
  review: "待核对",
  closed: "已关闭",
};
export function useVisibleRefresh(ms = 10000) {
  const [tick, setTick] = useState(0);
  useEffect(() => {
    const refresh = () => {
      if (!document.hidden) setTick((v) => v + 1);
    };
    const timer = window.setInterval(refresh, ms);
    window.addEventListener("focus", refresh);
    document.addEventListener("visibilitychange", refresh);
    return () => {
      clearInterval(timer);
      window.removeEventListener("focus", refresh);
      document.removeEventListener("visibilitychange", refresh);
    };
  }, [ms]);
  return tick;
}
export function PaymentCheckout({
  order,
  changed,
}: {
  order: Order;
  changed: (order: Order) => void;
}) {
  const caps = useCapabilities(),
    [data, setData] = useState<PaymentList | null>(null),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false),
    [rev, setRev] = useState(0),
    [useWallet, setUseWallet] = useState(false),
    [balance, setBalance] = useState(0),
    tick = useVisibleRefresh(5000),
    callback = useRef(changed),
    generation = useRef(0),
    mutating = useRef(false),
    lastQuery = useRef(0),
    lastStatus = useRef(order.status);
  callback.current = changed;
  useEffect(() => {
    userApi<{ wallet: { balance: number } }>("/billing")
      .then((d) => setBalance(d.wallet.balance))
      .catch(() => {});
  }, [order.id, rev, data?.order.wallet_reserved]);
  useEffect(() => {
    if (mutating.current) return;
    let active = true;
    const version = generation.current;
    userApi<PaymentList>(`/orders/${order.id}/payments`)
      .then((d) => {
        if (!active || version !== generation.current) return;
        setData(d);
        if (lastStatus.current !== d.order.status) {
          lastStatus.current = d.order.status;
          callback.current(d.order);
        }
      })
      .catch((e) => {
        if (active && version === generation.current) setError(errorText(e));
      });
    return () => {
      active = false;
    };
  }, [order.id, tick, rev]);
  useEffect(() => {
    const pending = data?.items.find(
      (p) =>
        p.status === "pending" && new Date(p.expires_at).getTime() > Date.now(),
    );
    if (
      !pending ||
      mutating.current ||
      data?.order.status !== "pending" ||
      Date.now() - lastQuery.current < 15000
    )
      return;
    lastQuery.current = Date.now();
    let active = true;
    const version = generation.current;
    userApi<PaymentList>(`/orders/${order.id}/query-payment`, "POST", {
      payment_id: pending.id,
    })
      .then((d) => {
        if (active && version === generation.current) {
          setData(d);
          setError("");
        }
      })
      .catch((e) => {
        if (active && version === generation.current) setError(errorText(e));
      });
    return () => {
      active = false;
    };
  }, [tick, order.id]);
  async function start(provider: string) {
    if (mutating.current) return;
    mutating.current = true;
    generation.current++;
    setBusy(true);
    setError("");
    try {
      setData(
        await userApi<PaymentList>(`/orders/${order.id}/checkout`, "POST", {
          provider,
          use_wallet: data?.order.checkout_mode
            ? data.order.checkout_mode === "mixed"
            : useWallet,
        }),
      );
      setRev((v) => v + 1);
    } catch (e) {
      setError(errorText(e));
    } finally {
      mutating.current = false;
      setBusy(false);
    }
  }
  const current = data?.items[0];
  if (order.status !== "pending" && !data?.items.length) return null;
  return (
    <section className="billing-stack payment-checkout">
      <h3>{order.status === "pending" ? "在线支付" : "支付记录"}</h3>
      {caps.error && (
        <p className="error-box" role="alert">
          {caps.error}
        </p>
      )}
      {error && (
        <p className="error-box" role="alert">
          {error}
        </p>
      )}
      {order.status === "pending" &&
        (!caps.data ? (
          <p>正在加载支付方式…</p>
        ) : !caps.data.gateways.length ? (
          <p className="notice">
            在线支付尚未启用，可联系站点支持核实人工收款。
          </p>
        ) : (
          <>
            <p>
              应付 {money(order.amount)}{" "}
              CNY。付款结果由服务端核实；请勿重复付款。
            </p>
            {order.kind !== "topup" && (
              <div>
                <label className="messaging-check">
                  <input
                    type="checkbox"
                    checked={
                      data?.order.checkout_mode
                        ? data.order.checkout_mode === "mixed"
                        : useWallet
                    }
                    disabled={
                      !!data?.order.checkout_mode || balance >= order.amount
                    }
                    onChange={(e) => setUseWallet(e.target.checked)}
                  />
                  使用账户余额抵扣（当前可用 {money(balance)}）
                </label>
                <p className="muted">
                  {balance >= order.amount
                    ? "余额已足够，可直接选择余额支付。"
                    : "余额部分会先预付；取消订单或支付超时后自动退回。支付方案确定后，如需更改请取消并重新下单。"}
                </p>
                {!!data?.order.wallet_reserved && (
                  <p>
                    已预付余额 {money(data.order.wallet_reserved)}，网关需支付{" "}
                    {money(order.amount - data.order.wallet_reserved)}。
                  </p>
                )}
              </div>
            )}
            <div className="billing-actions">
              {caps.data.gateways.map((g) => (
                <button
                  type="button"
                  className="button"
                  disabled={
                    busy || (data?.order.status !== "pending" && !!data)
                  }
                  key={g.id}
                  onClick={() => start(g.id)}
                >
                  {g.name}
                </button>
              ))}
            </div>
          </>
        ))}
      {data?.items.map((p) => (
        <article className="payment-attempt" key={p.id}>
          <strong>
            {names[p.provider]} · {status[p.status] || p.status}
          </strong>
          <small>{p.number}</small>
          <p>付款单有效至 {when(p.expires_at)}</p>
          {p.issue && <p className="notice">{p.issue}</p>}
          {p.checkout &&
            p.status === "pending" &&
            new Date(p.expires_at).getTime() > Date.now() &&
            data.order.status === "pending" && (
              <>
                {p.provider === "alipay" && (
                  <img
                    width="240"
                    height="240"
                    alt="支付宝当面付二维码"
                    src={`/api/user/payments/${p.id}/qr`}
                  />
                )}
                <a
                  className="button primary"
                  href={p.checkout}
                  target="_blank"
                  rel="noopener noreferrer"
                >
                  {p.provider === "alipay"
                    ? "打开支付宝付款链接"
                    : "前往 Cryptomus 付款"}
                </a>
              </>
            )}
          {!p.paid_at && new Date(p.expires_at).getTime() <= Date.now() && (
            <p className="notice">
              付款单已过期，请勿继续付款。如已付款，可主动查单或联系支持核对。
            </p>
          )}
        </article>
      ))}
      {current && (
        <button
          type="button"
          className="button"
          disabled={busy}
          onClick={async () => {
            if (mutating.current) return;
            mutating.current = true;
            generation.current++;
            setBusy(true);
            setError("");
            try {
              setData(
                await userApi<PaymentList>(
                  `/orders/${order.id}/query-payment`,
                  "POST",
                  { payment_id: current.id },
                ),
              );
              setRev((v) => v + 1);
            } catch (e) {
              setError(errorText(e));
            } finally {
              mutating.current = false;
              setBusy(false);
            }
          }}
        >
          我已付款，查询结果
        </button>
      )}
      <small>页面自动更新；余额与服务权益将在网关核实到账后刷新。</small>
    </section>
  );
}
export function AdminPayments() {
  const [data, setData] = useState<Listing<Payment>>({
      items: [],
      total: 0,
      page: 1,
      page_size: 20,
    }),
    [page, setPage] = useState(1),
    [filter, setFilter] = useState(""),
    [error, setError] = useState(""),
    [message, setMessage] = useState(""),
    [busy, setBusy] = useState(0),
    [rev, setRev] = useState(0),
    [recovery, setRecovery] = useState<Payment | null>(null),
    [note, setNote] = useState(""),
    [confirm, setConfirm] = useState(false),
    caps = useCapabilities();
  useEffect(() => {
    let active = true;
    api<Listing<Payment>>(`/payments?page=${page}&status=${filter}`)
      .then((d) => {
        if (active) {
          setData(d);
          setError("");
        }
      })
      .catch((e) => {
        if (active) setError(errorText(e));
      });
    return () => {
      active = false;
    };
  }, [page, filter, rev]);
  return (
    <div className="billing-stack">
      <section className="card billing-panel">
        <h2>支付网关</h2>
        <p>
          已启用：{caps.data?.gateways.map((g) => g.name).join("、") || "暂无"}
          。邮件服务：{caps.data?.mail_enabled ? "已配置" : "未配置"}。
        </p>
        <p className="billing-note">
          在服务配置中设置商户凭据及 SMTP，重启后生效。回调地址使用站点 Public
          URL；密钥不会在后台返回。
        </p>
        <p className="notice">
          待核对交易不会重复开通或自动退款。核对网关实际到账后，可按订单状态人工确认收款或处理退款；已收到网关款项时，请勿再次充值余额。
        </p>
      </section>
      <section className="card billing-panel billing-stack">
        <div className="billing-actions">
          <h2>交易记录与查单</h2>
          <Field label="付款状态">
            <select
              value={filter}
              onChange={(e) => {
                setFilter(e.target.value);
                setPage(1);
              }}
            >
              <option value="">全部</option>
              <option value="pending">等待确认</option>
              <option value="paid">已确认</option>
              <option value="review">待核对</option>
            </select>
          </Field>
          <button className="button" onClick={() => setRev((v) => v + 1)}>
            刷新交易
          </button>
        </div>
        {error && (
          <p className="error-box" role="alert">
            {error}
          </p>
        )}
        {message && (
          <p className="notice" role="status">
            {message}
          </p>
        )}
        <div className="table-scroll">
          <table className="billing-table">
            <thead>
              <tr>
                <th>付款单</th>
                <th>订单 / 用户</th>
                <th>金额</th>
                <th>状态</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              {data.items.map((p) => (
                <tr key={p.id}>
                  <td>
                    <strong>{names[p.provider]}</strong>
                    <small>{p.number}</small>
                    <small>{p.provider_id || "未返回交易号"}</small>
                  </td>
                  <td>
                    #{p.order_id} / #{p.user_id}
                  </td>
                  <td>
                    {money(p.amount)} {p.currency}
                    {p.wallet_amount > 0 && (
                      <small>另有余额部分 {money(p.wallet_amount)}</small>
                    )}
                  </td>
                  <td>
                    {status[p.status]}
                    <small>{p.provider_status}</small>
                    <small>{p.issue}</small>
                  </td>
                  <td>
                    <button
                      className="button small"
                      disabled={busy !== 0}
                      onClick={async () => {
                        setBusy(p.id);
                        setError("");
                        setMessage("");
                        try {
                          const r = await api<{
                            events: { status: string; outcome: string }[];
                          }>(`/payments/${p.id}/query`, "POST");
                          setMessage(
                            `查单已完成：${r.events[0]?.status || "网关尚未找到交易"} · ${r.events[0]?.outcome || "等待后续核对"}`,
                          );
                          setRev((v) => v + 1);
                        } catch (e) {
                          setError(errorText(e));
                        } finally {
                          setBusy(0);
                        }
                      }}
                    >
                      {busy === p.id ? "正在查单…" : "查单补单"}
                    </button>
                    {p.status === "review" && p.paid_at && (
                      <button
                        className="button small"
                        onClick={() => {
                          setRecovery(p);
                          setNote("");
                          setConfirm(false);
                          setError("");
                        }}
                      >
                        重试交付
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {!data.items.length && (
            <p className="billing-empty">暂无网关付款记录</p>
          )}
        </div>
        <BillingPagination total={data.total} page={page} change={setPage} />
      </section>
      {recovery && (
        <CommerceDialog
          title="按原收款重试交付"
          close={() => setRecovery(null)}
        >
          <p>
            将向原网关重新核对收款，并按原订单权益交付。组合支付的余额部分会重新核对；不会新建网关收款或记为人工收款。取消、超时或已交付订单不能执行。
          </p>
          {error && (
            <p className="error-box" role="alert">
              {error}
            </p>
          )}
          <form
            onSubmit={async (e) => {
              e.preventDefault();
              setBusy(recovery.id);
              setError("");
              try {
                await api(`/payments/${recovery.id}/fulfill`, "POST", {
                  confirm,
                  note,
                });
                setRecovery(null);
                setMessage("原收款核对与交付已完成");
                setRev((x) => x + 1);
              } catch (e) {
                setError(errorText(e));
              } finally {
                setBusy(0);
              }
            }}
          >
            <Field label="核对收款说明">
              <textarea
                required
                maxLength={500}
                value={note}
                onChange={(e) => setNote(e.target.value)}
              />
            </Field>
            <label className="messaging-check">
              <input
                type="checkbox"
                checked={confirm}
                onChange={(e) => setConfirm(e.target.checked)}
              />
              确认按原收款和原支付方案重试交付
            </label>
            <div className="modal-foot">
              <button
                type="button"
                className="button"
                onClick={() => setRecovery(null)}
              >
                取消
              </button>
              <button className="button primary" disabled={!!busy || !confirm}>
                核对并重试交付
              </button>
            </div>
          </form>
        </CommerceDialog>
      )}
    </div>
  );
}

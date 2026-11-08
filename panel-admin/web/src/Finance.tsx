import { useEffect, useState } from "react";
import { api } from "./api";
import { Field } from "./FormField";
import { errorText, money } from "./commerce-api";
import "./messaging.css";
type Day = {
  day: string;
  external_receipts: number;
  manual_receipts: number;
  product_payments: number;
  product_orders: number;
  wallet_payments: number;
  wallet_refunds: number;
  topups: number;
  gift_redemptions: number;
};
type Report = {
  today: { gateway: number; manual: number };
  month: { gateway: number; manual: number };
  lifetime: { gateway: number; manual: number };
  from: string;
  to: string;
  currency: string;
  totals: Day;
  days: Day[];
  products: {
    product_id: number;
    product_name: string;
    orders: number;
    amount: number;
  }[];
  providers: { provider: string; count: number; amount: number }[];
  review_receipts: number;
  current_wallet_balance: number;
  current_reserved: number;
};
const iso = (d: Date) => d.toISOString().slice(0, 10);
export function Finance() {
  const today = iso(new Date()),
    [from, setFrom] = useState(today.slice(0, 8) + "01"),
    [to, setTo] = useState(today),
    [range, setRange] = useState({ from, to }),
    [report, setReport] = useState<Report | null>(null),
    [error, setError] = useState(""),
    [rev, setRev] = useState(0);
  const query = new URLSearchParams(range).toString();
  useEffect(() => {
    let live = true;
    api<Report>(`/finance?${query}`)
      .then((d) => {
        if (live) {
          setReport(d);
          setError("");
        }
      })
      .catch((e) => {
        if (live) setError(errorText(e));
      });
    return () => {
      live = false;
    };
  }, [query, rev]);
  return (
    <div className="billing-stack">
      <section className="panel messaging-card">
        <div className="messaging-heading">
          <div>
            <h2>财务统计</h2>
            <p>按 UTC 日期统计，金额单位为人民币。</p>
          </div>
          <a
            className="button"
            href={`/api/admin/finance/export?${query}`}
            download
          >
            导出每日统计 CSV
          </a>
        </div>
        <form
          className="form-grid"
          onSubmit={(e) => {
            e.preventDefault();
            setRange({ from, to });
            setRev((x) => x + 1);
          }}
        >
          <Field label="财务起始日期（UTC）">
            <input
              type="date"
              required
              value={from}
              onChange={(e) => setFrom(e.target.value)}
            />
          </Field>
          <Field label="财务结束日期（UTC）">
            <input
              type="date"
              required
              value={to}
              onChange={(e) => setTo(e.target.value)}
            />
          </Field>
          <button className="button primary">查询财务统计</button>
        </form>
        {error && (
          <p className="error-box" role="alert">
            {error}
          </p>
        )}
        {report ? (
          <>
            <p className="muted">
              收款概览不随下方日期筛选变化，按当前 UTC 日期计算。
            </p>
            <dl className="billing-details">
              <div>
                <dt>今日确认收款</dt>
                <dd>{money(report.today.gateway + report.today.manual)}</dd>
              </div>
              <div>
                <dt>本月确认收款</dt>
                <dd>{money(report.month.gateway + report.month.manual)}</dd>
              </div>
              <div>
                <dt>累计确认收款</dt>
                <dd>
                  {money(report.lifetime.gateway + report.lifetime.manual)}
                </dd>
              </div>
            </dl>
            <h3>所选日期明细</h3>
            <dl className="billing-details">
              <div>
                <dt>网关已确认收款</dt>
                <dd>{money(report.totals.external_receipts)}</dd>
              </div>
              <div>
                <dt>人工确认收款</dt>
                <dd>{money(report.totals.manual_receipts)}</dd>
              </div>
              <div>
                <dt>商品支付总额</dt>
                <dd>
                  {money(report.totals.product_payments)} ·{" "}
                  {report.totals.product_orders} 笔
                </dd>
              </div>
              <div>
                <dt>其中余额支付</dt>
                <dd>{money(report.totals.wallet_payments)}</dd>
              </div>
              <div>
                <dt>充值入账订单</dt>
                <dd>{money(report.totals.topups)}</dd>
              </div>
              <div>
                <dt>充值码兑换入账</dt>
                <dd>{money(report.totals.gift_redemptions)}</dd>
              </div>
              <div>
                <dt>套餐退款至余额</dt>
                <dd>{money(report.totals.wallet_refunds)}</dd>
              </div>
              <div>
                <dt>待核对网关收款</dt>
                <dd>{money(report.review_receipts)}</dd>
              </div>
              <div>
                <dt>当前账户余额 / 预付余额</dt>
                <dd>
                  {money(report.current_wallet_balance)} /{" "}
                  {money(report.current_reserved)}
                </dd>
              </div>
            </dl>
            <p className="notice">
              收款与商品消费是不同口径，请勿相加。充值码兑换不表示新增现金收款；退到余额不等于网关退款。网关收款未扣手续费及网关侧退款；当前余额为查询时快照。
            </p>
            <div className="messaging-log">
              <table>
                <thead>
                  <tr>
                    <th>UTC 日期</th>
                    <th>网关收款</th>
                    <th>人工收款</th>
                    <th>商品支付</th>
                    <th>商品订单</th>
                    <th>余额支付</th>
                    <th>充值</th>
                    <th>退到余额</th>
                    <th>充值码兑换</th>
                  </tr>
                </thead>
                <tbody>
                  {report.days.map((d) => (
                    <tr key={d.day}>
                      <td>{d.day}</td>
                      <td>{money(d.external_receipts)}</td>
                      <td>{money(d.manual_receipts)}</td>
                      <td>{money(d.product_payments)}</td>
                      <td>{d.product_orders}</td>
                      <td>{money(d.wallet_payments)}</td>
                      <td>{money(d.topups)}</td>
                      <td>{money(d.wallet_refunds)}</td>
                      <td>{money(d.gift_redemptions)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </>
        ) : (
          <p className="muted">正在读取财务统计…</p>
        )}
      </section>
      {report && (
        <div className="messaging-columns">
          <section className="panel messaging-card">
            <h3>商品销售汇总</h3>
            {report.products.map((p, i) => (
              <div className="notice-item" key={`${p.product_id}-${i}`}>
                <h4>{p.product_name}</h4>
                <p>
                  {p.orders} 笔 · {money(p.amount)}
                </p>
              </div>
            ))}
            {!report.products.length && (
              <p className="muted">所选日期没有商品支付记录。</p>
            )}
          </section>
          <section className="panel messaging-card">
            <h3>网关收款汇总</h3>
            {report.providers.map((p) => (
              <div className="notice-item" key={p.provider}>
                <h4>
                  {p.provider === "alipay"
                    ? "支付宝当面付"
                    : p.provider === "cryptomus"
                      ? "Cryptomus"
                      : p.provider}
                </h4>
                <p>
                  {p.count} 笔 · {money(p.amount)}
                </p>
              </div>
            ))}
            {!report.providers.length && (
              <p className="muted">所选日期没有已确认的网关收款。</p>
            )}
          </section>
        </div>
      )}
    </div>
  );
}

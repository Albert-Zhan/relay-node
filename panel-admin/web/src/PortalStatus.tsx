import { useEffect, useState } from "react";
import { BillingPolicyDialog } from "./BillingPolicy";
import { userApi } from "./portal-api";
import { Field } from "./FormField";
import { errorText, when } from "./commerce-api";
import { useVisibleRefresh } from "./PaymentCheckout";
import type { Maintenance } from "./services-api";
import "./services.css";
type NodeState = {
  id: number;
  name: string;
  protocol: string;
  state: string;
  last_report_at: string | null;
  last_sync_at: string | null;
  maintenance: boolean;
};
type Status = {
  now: string;
  access_state: string;
  nodes: NodeState[];
  maintenance: Maintenance[];
  online: {
    node_id: number;
    node_name: string;
    ip: string;
    last_seen_at: string;
  }[];
  online_unavailable: boolean;
  online_truncated: boolean;
  window_seconds: number;
};
type Usage = {
  from: string;
  to: string;
  timezone: string;
  daily: {
    day: string;
    upload: number;
    download: number;
    billed_upload: number;
    billed_download: number;
    billing_complete: boolean;
  }[];
  nodes: { id: number; name: string; upload: number; download: number }[];
  upload: number;
  download: number;
  billed_upload: number;
  billed_download: number;
  quota: number;
};
const nodeStates: Record<string, string> = {
  online: "监听在线",
  degraded: "监听在线 · 部分异常",
  unavailable: "监听未就绪",
  stale: "上报过期",
  unknown: "尚未上报",
  disabled: "节点不可准入",
};
const access: Record<string, string> = {
  available: "服务可用",
  disabled: "待开通 / 已停用",
  expired: "服务已到期",
  quota_exhausted: "流量已用尽",
};
function bytes(n: number) {
  if (!n) return "0 B";
  const i = Math.min(5, Math.floor(Math.log(n) / Math.log(1024)));
  return `${(n / 1024 ** i).toFixed(i ? 2 : 0)} ${["B", "KiB", "MiB", "GiB", "TiB", "PiB"][i]}`;
}
export function PortalStatus() {
  const [billingNode, setBillingNode] = useState<{
    id: number;
    name: string;
  } | null>(null);
  const [data, setData] = useState<Status | null>(null),
    [error, setError] = useState(""),
    [rev, setRev] = useState(0),
    tick = useVisibleRefresh(30000);
  useEffect(() => {
    let active = true;
    userApi<Status>("/status")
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
  }, [tick, rev]);
  return (
    <div className="billing-stack">
      <div className="page-heading">
        <div>
          <span className="eyebrow">SERVICE STATUS</span>
          <h1>服务状态与用量</h1>
          <p>查看自己的节点状态、维护提示、在线 IP 和流量记录。</p>
        </div>
        <button className="button" onClick={() => setRev((v) => v + 1)}>
          刷新服务状态
        </button>
      </div>
      {error && (
        <p className="error-box" role="alert">
          {error}
        </p>
      )}
      {data && (
        <>
          <p className="notice">
            {access[data.access_state] || data.access_state} · 状态更新于{" "}
            {when(data.now)}。节点监听状态来自运行上报，不表示端到端网络测速。
          </p>
          {data.maintenance.map((m) => (
            <article className="services-maintenance" key={m.id}>
              <strong>
                {new Date(m.starts_at) <= new Date(data.now)
                  ? "维护中"
                  : "计划维护"}{" "}
                · {m.title}
              </strong>
              <p>
                {m.node_id
                  ? data.nodes.find((n) => n.id === m.node_id)?.name
                  : "全站通知"}{" "}
                · {when(m.starts_at)} 至{" "}
                {m.ends_at ? when(m.ends_at) : "另行通知"}
              </p>
              <p>{m.body}</p>
            </article>
          ))}
          <div className="services-status-grid">
            {data.nodes.map((n) => (
              <article className="card services-status-node" key={n.id}>
                <div className="services-list-meta">
                  <span
                    className={`badge ${n.state === "online" ? "green" : "blue"}`}
                  >
                    {nodeStates[n.state] || n.state}
                  </span>
                  {n.maintenance && (
                    <span className="badge amber">维护提示</span>
                  )}
                </div>
                <h2>{n.name}</h2>
                <p>{n.protocol.toUpperCase()}</p>
                <small>运行上报 {when(n.last_report_at)}</small>
                <small>接口访问 {when(n.last_sync_at)}</small>
                <button
                  className="button small"
                  onClick={() => setBillingNode(n)}
                >
                  查看倍率曲线
                </button>
              </article>
            ))}
          </div>
          {!data.nodes.length && (
            <div className="card billing-panel">
              当前没有分配的节点，可先选购套餐或联系支持。
            </div>
          )}
          <section className="card billing-panel billing-stack">
            <h2>我的在线 IP</h2>
            <p className="subtle">
              只展示节点最近 {data.window_seconds} 秒上报的本账户
              IP。没有记录表示未收到近期上报；登录设备 IP 与代理连接 IP
              分别统计。
            </p>
            {data.online_unavailable ? (
              <p className="error-box" role="alert">
                在线记录暂时不可用，请稍后刷新。
              </p>
            ) : (
              <div className="table-scroll">
                <table className="billing-table">
                  <thead>
                    <tr>
                      <th>来源 IP</th>
                      <th>节点</th>
                      <th>最后上报</th>
                    </tr>
                  </thead>
                  <tbody>
                    {data.online.map((v, i) => (
                      <tr key={`${v.node_id}-${v.ip}-${i}`}>
                        <td>{v.ip}</td>
                        <td>{v.node_name}</td>
                        <td>{when(v.last_seen_at)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
                {!data.online.length && (
                  <p className="billing-empty">暂无近期在线 IP 上报</p>
                )}
                {data.online_truncated && (
                  <p className="notice">仅显示最近 500 条记录。</p>
                )}
              </div>
            )}
          </section>
        </>
      )}
      <UsageQuery revision={rev} />
      {billingNode && (
        <BillingPolicyDialog
          node={billingNode}
          userMode
          close={() => setBillingNode(null)}
        />
      )}
    </div>
  );
}
function UsageQuery({ revision }: { revision: number }) {
  const today = new Date().toISOString().slice(0, 10),
    [from, setFrom] = useState(() =>
      new Date(Date.now() - 29 * 86400000).toISOString().slice(0, 10),
    ),
    [to, setTo] = useState(today),
    [node, setNode] = useState(""),
    [range, setRange] = useState({ from, to, node }),
    [data, setData] = useState<Usage | null>(null),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  useEffect(() => {
    let active = true;
    setBusy(true);
    userApi<Usage>(
      `/usage?from=${range.from}&to=${range.to}${range.node ? `&node_id=${range.node}` : ""}`,
    )
      .then((d) => {
        if (active) {
          setData(d);
          setError("");
        }
      })
      .catch((e) => {
        if (active) setError(errorText(e));
      })
      .finally(() => {
        if (active) setBusy(false);
      });
    return () => {
      active = false;
    };
  }, [range, revision]);
  function quick(days: number) {
    const f = new Date(Date.now() - (days - 1) * 86400000)
      .toISOString()
      .slice(0, 10);
    setFrom(f);
    setTo(today);
    setRange({ from: f, to: today, node });
  }
  const max = Math.max(
    1,
    ...(data?.daily.map((d) => d.upload + d.download) || []),
  );
  return (
    <section className="card billing-panel billing-stack">
      <div>
        <h2>用量查询</h2>
        <p className="subtle">
          按 UTC 日期查询最近区间，每次最多 93
          天。原始流量与倍率计费用量分别展示；账户当前计费流量可能随套餐周期重置。历史未采集的计费用量不会倒算。
        </p>
      </div>
      <form
        className="services-filter"
        onSubmit={(e) => {
          e.preventDefault();
          setRange({ from, to, node });
        }}
      >
        <Field label="用量开始日期 / UTC">
          <input
            type="date"
            required
            max={to}
            value={from}
            onChange={(e) => setFrom(e.target.value)}
          />
        </Field>
        <Field label="用量结束日期 / UTC">
          <input
            type="date"
            required
            min={from}
            max={today}
            value={to}
            onChange={(e) => setTo(e.target.value)}
          />
        </Field>
        <Field label="用量节点">
          <select value={node} onChange={(e) => setNode(e.target.value)}>
            <option value="">全部节点</option>
            {data?.nodes.map((n) => (
              <option key={n.id} value={n.id}>
                {n.name}
              </option>
            ))}
          </select>
        </Field>
        <button className="button primary" disabled={busy}>
          {busy ? "正在查询…" : "查询用量"}
        </button>
      </form>
      <div className="billing-actions">
        {[7, 30, 90].map((d) => (
          <button className="button small" key={d} onClick={() => quick(d)}>
            最近 {d} 天
          </button>
        ))}
      </div>
      {error && (
        <p className="error-box" role="alert">
          {error}
        </p>
      )}
      {data && (
        <>
          <div className="services-usage">
            <article className="card">
              <small>区间原始上传</small>
              <strong>{bytes(data.upload)}</strong>
            </article>
            <article className="card">
              <small>区间原始下载</small>
              <strong>{bytes(data.download)}</strong>
            </article>
            <article className="card">
              <small>当前已用计费流量</small>
              <strong>
                {bytes(data.billed_upload + data.billed_download)}
              </strong>
            </article>
          </div>
          {!!data.daily.length && (
            <svg
              viewBox="0 0 1000 160"
              role="img"
              aria-label="所选区间每日原始流量柱状图"
              className="services-trend"
            >
              {data.daily.map((d, i) => {
                const h = ((d.upload + d.download) / max) * 130,
                  w = Math.max(2, 960 / data.daily.length - 4);
                return (
                  <rect
                    key={d.day}
                    x={20 + (i * 960) / data.daily.length}
                    y={145 - h}
                    width={w}
                    height={Math.max(1, h)}
                    fill="#6078ff"
                    rx="2"
                  >
                    <title>
                      {d.day} 上传 {bytes(d.upload)}，下载 {bytes(d.download)}
                    </title>
                  </rect>
                );
              })}
            </svg>
          )}
          <div className="table-scroll">
            <table className="billing-table">
              <thead>
                <tr>
                  <th>日期 / UTC</th>
                  <th>原始上传</th>
                  <th>原始下载</th>
                  <th>总计</th>
                  <th>倍率计费用量</th>
                </tr>
              </thead>
              <tbody>
                {data.daily.map((d) => (
                  <tr key={d.day}>
                    <td>{d.day}</td>
                    <td>{bytes(d.upload)}</td>
                    <td>{bytes(d.download)}</td>
                    <td>{bytes(d.upload + d.download)}</td>
                    <td>
                      {bytes((d.billed_upload || 0) + (d.billed_download || 0))}
                      {!d.billing_complete && <small>历史计费数据不完整</small>}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
            {!data.daily.length && (
              <p className="billing-empty">此区间没有已上报的流量</p>
            )}
          </div>
        </>
      )}
    </section>
  );
}

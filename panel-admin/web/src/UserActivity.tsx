import { useEffect, useState } from "react";
import { api } from "./api";
import { userApi } from "./portal-api";
import { Field } from "./FormField";
import { BillingPagination, CommerceError } from "./CommerceShared";
import { errorText, when, type Listing } from "./commerce-api";
import "./activity.css";

type Access = {
  id: number;
  at: string;
  ip: string;
  client: string;
  format: string;
  status: number;
};
export function SubscriptionHistory({
  request = userApi,
  path = "/subscription/history",
}: {
  request?: typeof api;
  path?: string;
}) {
  const [data, setData] = useState<
      (Listing<Access> & { retention_days: number }) | null
    >(null),
    [page, setPage] = useState(1),
    [from, setFrom] = useState(""),
    [to, setTo] = useState(""),
    [status, setStatus] = useState(""),
    [filter, setFilter] = useState(""),
    [error, setError] = useState(""),
    [rev, setRev] = useState(0);
  useEffect(() => {
    let live = true;
    request<Listing<Access> & { retention_days: number }>(
      `${path}?page=${page}&${filter}`,
    )
      .then((d) => {
        if (live) {
          setData(d);
          setError("");
        }
      })
      .catch((e) => {
        if (live) setError(errorText(e));
      });
    return () => {
      live = false;
    };
  }, [request, path, page, filter, rev]);
  return (
    <section className="billing-stack">
      <div className="billing-toolbar">
        <h3>长期订阅历史</h3>
        <button className="button" onClick={() => setRev((v) => v + 1)}>
          刷新订阅历史
        </button>
      </div>
      <p className="billing-note">
        记录客户端、来源和响应状态，不包含订阅地址或连接密钥。
        {data && `当前保留 ${data.retention_days} 天。`}
      </p>
      <form
        className="form-grid"
        onSubmit={(e) => {
          e.preventDefault();
          setFilter(
            new URLSearchParams({
              ...(from ? { from } : {}),
              ...(to ? { to } : {}),
              ...(status ? { status } : {}),
            }).toString(),
          );
          setPage(1);
          setRev((v) => v + 1);
        }}
      >
        <Field label="订阅历史开始日期（UTC）">
          <input
            type="date"
            value={from}
            onChange={(e) => setFrom(e.target.value)}
          />
        </Field>
        <Field label="订阅历史结束日期（UTC）">
          <input
            type="date"
            value={to}
            onChange={(e) => setTo(e.target.value)}
          />
        </Field>
        <Field label="订阅历史响应状态">
          <input
            type="number"
            min="100"
            max="599"
            value={status}
            onChange={(e) => setStatus(e.target.value)}
            placeholder="全部状态"
          />
        </Field>
        <button className="button primary">查询订阅历史</button>
      </form>
      <CommerceError error={error} />
      <div className="table-scroll">
        <table className="billing-table">
          <thead>
            <tr>
              <th>时间</th>
              <th>来源 IP</th>
              <th>客户端 / 格式</th>
              <th>响应</th>
            </tr>
          </thead>
          <tbody>
            {data?.items.map((r) => (
              <tr key={r.id}>
                <td>{when(r.at)}</td>
                <td>{r.ip}</td>
                <td>
                  {r.client || "其他"} / {r.format}
                </td>
                <td>{r.status}</td>
              </tr>
            ))}
          </tbody>
        </table>
        {!data?.items.length && (
          <div className="billing-empty">暂无持久化订阅记录</div>
        )}
      </div>
      <BillingPagination
        page={page}
        total={data?.total || 0}
        change={setPage}
      />
    </section>
  );
}
type Rule = {
  id: number;
  name: string;
  match_type: string;
  value: string;
  action: string;
  node_id: number;
};
type Hit = {
  id: number;
  node_id: number;
  rule_name: string;
  destination: string;
  action: string;
  count: number;
  first_seen: string;
  last_seen: string;
};
export function UserActivity() {
  const [tab, setTab] = useState("logs"),
    [page, setPage] = useState(1),
    [rules, setRules] = useState<Listing<Rule> | null>(null),
    [logs, setLogs] = useState<
      | (Listing<Hit> & { retention_enabled: boolean; retention_days: number })
      | null
    >(null),
    [from, setFrom] = useState(""),
    [to, setTo] = useState(""),
    [action, setAction] = useState(""),
    [filter, setFilter] = useState(""),
    [rev, setRev] = useState(0),
    [error, setError] = useState("");
  useEffect(() => {
    let live = true;
    userApi<
      | Listing<Rule>
      | (Listing<Hit> & { retention_enabled: boolean; retention_days: number })
    >(`/audit/${tab}?page=${page}&${filter}`)
      .then((d) => {
        if (live) {
          if (tab === "rules") setRules(d as Listing<Rule>);
          else
            setLogs(
              d as Listing<Hit> & {
                retention_enabled: boolean;
                retention_days: number;
              },
            );
          setError("");
        }
      })
      .catch((e) => {
        if (live) setError(errorText(e));
      });
    return () => {
      live = false;
    };
  }, [tab, page, filter, rev]);
  return (
    <div className="billing-stack">
      <div className="page-heading">
        <div>
          <span className="eyebrow">YOUR ACTIVITY</span>
          <h1>审计规则与记录</h1>
          <p>查看分配给你的节点适用的规则，以及本人的命中记录。</p>
        </div>
        <button className="button" onClick={() => setRev((v) => v + 1)}>
          刷新审计记录
        </button>
      </div>
      <nav className="billing-tabs" aria-label="用户审计导航">
        {[
          ["logs", "本人命中记录"],
          ["rules", "适用审计规则"],
        ].map(([id, name]) => (
          <button
            key={id}
            className={`button ${tab === id ? "active" : ""}`}
            aria-pressed={tab === id}
            onClick={() => {
              setTab(id);
              setPage(1);
            }}
          >
            {name}
          </button>
        ))}
      </nav>
      <CommerceError error={error} />
      <section className="card billing-panel billing-stack">
        {tab === "logs" ? (
          <>
            <form
              className="form-grid"
              onSubmit={(e) => {
                e.preventDefault();
                setFilter(
                  new URLSearchParams({
                    ...(from ? { from } : {}),
                    ...(to ? { to } : {}),
                    ...(action ? { action } : {}),
                  }).toString(),
                );
                setPage(1);
                setRev((v) => v + 1);
              }}
            >
              <Field label="审计开始日期（UTC）">
                <input
                  type="date"
                  value={from}
                  onChange={(e) => setFrom(e.target.value)}
                />
              </Field>
              <Field label="审计结束日期（UTC）">
                <input
                  type="date"
                  value={to}
                  onChange={(e) => setTo(e.target.value)}
                />
              </Field>
              <Field label="审计命中动作">
                <select
                  value={action}
                  onChange={(e) => setAction(e.target.value)}
                >
                  <option value="">全部动作</option>
                  <option value="block">阻断</option>
                  <option value="log">记录</option>
                </select>
              </Field>
              <button className="button primary">查询本人命中</button>
            </form>
            {logs && (
              <p className="billing-note">
                {logs.retention_enabled
                  ? `当前命中记录保留 ${logs.retention_days} 天。`
                  : "管理员暂未启用自动清理。"}{" "}
                这里只显示节点实际采集并上报的命中。
              </p>
            )}
            <div className="table-scroll">
              <table className="billing-table">
                <thead>
                  <tr>
                    <th>最近命中</th>
                    <th>规则 / 节点</th>
                    <th>目标</th>
                    <th>动作 / 次数</th>
                  </tr>
                </thead>
                <tbody>
                  {logs?.items.map((r) => (
                    <tr key={r.id}>
                      <td>
                        {when(r.last_seen)}
                        <small>首次 {when(r.first_seen)}</small>
                      </td>
                      <td>
                        {r.rule_name}
                        <small>节点 #{r.node_id}</small>
                      </td>
                      <td className="activity-rule">
                        {r.destination || "旧记录未采集目标"}
                      </td>
                      <td>
                        {r.action === "block" ? "阻断" : "记录"} · {r.count}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
              {!logs?.items.length && (
                <div className="billing-empty">暂无本人命中记录</div>
              )}
            </div>
          </>
        ) : (
          <div className="table-scroll">
            <table className="billing-table">
              <thead>
                <tr>
                  <th>规则</th>
                  <th>匹配类型 / 内容</th>
                  <th>动作</th>
                  <th>范围</th>
                </tr>
              </thead>
              <tbody>
                {rules?.items.map((r) => (
                  <tr key={r.id}>
                    <td>{r.name}</td>
                    <td>
                      <small>{r.match_type}</small>
                      <div className="activity-rule">{r.value}</div>
                    </td>
                    <td>{r.action === "block" ? "阻断" : "记录"}</td>
                    <td>{r.node_id ? `节点 #${r.node_id}` : "全局规则"}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            {!rules?.items.length && (
              <div className="billing-empty">暂无适用的启用规则</div>
            )}
          </div>
        )}
        <BillingPagination
          page={page}
          total={(tab === "logs" ? logs : rules)?.total || 0}
          change={setPage}
        />
      </section>
      <p className="notice">
        每日用量报告可在“消息与
        Telegram”中自行开启；用量明细及计费倍率曲线请查看“服务状态与用量”。
      </p>
    </div>
  );
}
export function ActivitySettings({
  notify,
}: {
  notify: (text: string) => void;
}) {
  const [data, setData] = useState<{
      subscription_retention_days: number;
      daily_report_hour_utc: number;
      version: number;
    } | null>(null),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false),
    [rev, setRev] = useState(0);
  useEffect(() => {
    let live = true;
    api<typeof data>("/activity/settings")
      .then((d) => {
        if (live) setData(d);
      })
      .catch((e) => {
        if (live) setError(errorText(e));
      });
    return () => {
      live = false;
    };
  }, [rev]);
  return (
    <section className="card billing-panel billing-stack">
      <h2>用户日志与用量日报</h2>
      <CommerceError error={error} />
      {data && (
        <form
          className="billing-stack"
          onSubmit={async (e) => {
            e.preventDefault();
            setBusy(true);
            setError("");
            try {
              await api("/activity/settings", "PUT", data);
              setRev((v) => v + 1);
              notify("用户日志与日报设置已保存");
            } catch (e) {
              setError(errorText(e));
            } finally {
              setBusy(false);
            }
          }}
        >
          <div className="form-grid">
            <Field label="订阅历史保留天数">
              <input
                required
                type="number"
                min="7"
                max="730"
                value={data.subscription_retention_days}
                onChange={(e) =>
                  setData({
                    ...data,
                    subscription_retention_days: Number(e.target.value),
                  })
                }
              />
            </Field>
            <Field label="用量日报发送小时（UTC）">
              <input
                required
                type="number"
                min="0"
                max="23"
                value={data.daily_report_hour_utc}
                onChange={(e) =>
                  setData({
                    ...data,
                    daily_report_hour_utc: Number(e.target.value),
                  })
                }
              />
            </Field>
          </div>
          <p className="notice">
            日报只发送给自行开启该偏好的用户，统计上一完整 UTC
            自然日。只补最近一天，重启不会批量追发历史日报。清理历史为分批执行。
          </p>
          <button className="button primary" disabled={busy}>
            保存用户日志设置
          </button>
        </form>
      )}
    </section>
  );
}

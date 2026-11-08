import { useEffect, useState, type FormEvent } from "react";
import { api } from "./api";
import { Field } from "./FormField";
import { errorText, when } from "./commerce-api";
import { Finance } from "./Finance";
import { ActivitySettings } from "./UserActivity";
import "./messaging.css";
type Policy = {
  alerts_enabled: boolean;
  grace_seconds: number;
  node_group_ids: number[];
  finance_group_ids: number[];
  daily_finance: boolean;
  weekly_finance: boolean;
  monthly_finance: boolean;
  report_hour_utc: number;
  version: number;
};
type Group = {
  id: number;
  title: string;
  enabled: boolean;
  announcements: boolean;
};
export function OperationsAdmin({ notify }: { notify: (s: string) => void }) {
  const [tab, setTab] = useState("alerts");
  return (
    <div className="billing-stack">
      <nav className="billing-tabs" aria-label="运营管理导航">
        {[
          ["alerts", "告警与定期报告"],
          ["finance", "财务统计"],
          ["registration", "注册防刷"],
          ["activity", "用户日志与日报"],
        ].map(([id, label]) => (
          <button
            key={id}
            className={`button ${tab === id ? "active" : ""}`}
            aria-pressed={tab === id}
            onClick={() => setTab(id)}
          >
            {label}
          </button>
        ))}
      </nav>
      {tab === "activity" ? (
        <ActivitySettings notify={notify} />
      ) : tab === "finance" ? (
        <Finance />
      ) : tab === "registration" ? (
        <RegistrationPolicy notify={notify} />
      ) : (
        <OperationsPolicy notify={notify} />
      )}
    </div>
  );
}
function OperationsPolicy({ notify }: { notify: (s: string) => void }) {
  const [policy, setPolicy] = useState<Policy | null>(null),
    [groups, setGroups] = useState<Group[]>([]),
    [emails, setEmails] = useState<string[]>([]),
    [mail, setMail] = useState(false),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false),
    [rev, setRev] = useState(0),
    [events, setEvents] = useState<
      { id: number; title: string; body: string; created_at: string }[]
    >([]),
    [page, setPage] = useState(1);
  useEffect(() => {
    let live = true;
    Promise.all([
      api<{
        settings: Policy;
        email_recipients: string[];
        mail_enabled: boolean;
      }>("/operations/settings"),
      api<{ items: Group[] }>("/messaging/groups"),
    ])
      .then(([p, g]) => {
        if (live) {
          setPolicy(p.settings);
          setEmails(p.email_recipients || []);
          setMail(p.mail_enabled);
          setGroups(g.items);
        }
      })
      .catch((e) => {
        if (live) setError(errorText(e));
      });
    return () => {
      live = false;
    };
  }, [rev]);
  useEffect(() => {
    let live = true;
    api<{ items: typeof events }>(`/operations/events?page=${page}`)
      .then((d) => {
        if (live) setEvents(d.items);
      })
      .catch((e) => {
        if (live) setError(errorText(e));
      });
    return () => {
      live = false;
    };
  }, [page, rev]);
  async function save(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const { version, ...rest } = policy!;
      await api("/operations/settings", "PUT", { ...rest, version });
      notify("运营告警与报告设置已保存");
      setRev((x) => x + 1);
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  function select(
    key: "node_group_ids" | "finance_group_ids",
    id: number,
    checked: boolean,
  ) {
    if (policy)
      setPolicy({
        ...policy,
        [key]: checked
          ? [...policy[key], id]
          : policy[key].filter((x) => x !== id),
      });
  }
  return (
    <>
      <section className="panel messaging-card">
        <h2>运营告警与财务报告</h2>
        {error && (
          <p className="error-box" role="alert">
            {error}
          </p>
        )}
        {policy && (
          <form onSubmit={save}>
            <p className="messaging-info">
              运营邮件收件人：
              {emails.length
                ? emails.join("、")
                : "尚未配置 PANEL_OPERATIONS_EMAILS"}{" "}
              · {mail ? "邮件服务已配置" : "邮件服务未配置"}
            </p>
            <p className="muted">
              运营邮件独立于普通用户消息偏好。群组需先在通知管理中开启公告权限；财务群单独选择，报告只包含汇总数据。
            </p>
            <fieldset className="messaging-checks">
              <legend>节点状态</legend>
              <label>
                <input
                  type="checkbox"
                  checked={policy.alerts_enabled}
                  onChange={(e) =>
                    setPolicy({ ...policy, alerts_enabled: e.target.checked })
                  }
                />
                启用节点离线及恢复上线通知
              </label>
              <Field label="状态稳定时间（秒）">
                <input
                  type="number"
                  min={0}
                  max={3600}
                  required
                  value={policy.grace_seconds}
                  onChange={(e) =>
                    setPolicy({
                      ...policy,
                      grace_seconds: Number(e.target.value),
                    })
                  }
                />
              </Field>
              <p className="muted">
                在节点已成功运行后跟踪状态变化；未接入和主动停用的节点不告警，短暂抖动在稳定时间内恢复时不发送。
              </p>
              {groups
                .filter(
                  (g) =>
                    (g.enabled && g.announcements) ||
                    policy.node_group_ids.includes(g.id),
                )
                .map((g) => (
                  <label key={g.id}>
                    <input
                      type="checkbox"
                      checked={policy.node_group_ids.includes(g.id)}
                      onChange={(e) =>
                        select("node_group_ids", g.id, e.target.checked)
                      }
                    />
                    节点告警群：{g.title}
                  </label>
                ))}
            </fieldset>
            <fieldset className="messaging-checks">
              <legend>财务定期报告</legend>
              {[
                ["daily_finance", "财务日报"],
                ["weekly_finance", "财务周报"],
                ["monthly_finance", "财务月报"],
              ].map(([key, label]) => (
                <label key={key}>
                  <input
                    type="checkbox"
                    checked={policy[key as keyof Policy] as boolean}
                    onChange={(e) =>
                      setPolicy({ ...policy, [key]: e.target.checked })
                    }
                  />
                  {label}
                </label>
              ))}
              <Field label="报告发送时间（UTC 小时）">
                <input
                  type="number"
                  min={0}
                  max={23}
                  required
                  value={policy.report_hour_utc}
                  onChange={(e) =>
                    setPolicy({
                      ...policy,
                      report_hour_utc: Number(e.target.value),
                    })
                  }
                />
              </Field>
              <p className="muted">
                统计最近一个已完成的自然日、自然周或自然月。启用或重启后会补发最近一个未发送周期；同一周期不重复生成报告。
              </p>
              {groups
                .filter(
                  (g) =>
                    (g.enabled && g.announcements) ||
                    policy.finance_group_ids.includes(g.id),
                )
                .map((g) => (
                  <label key={g.id}>
                    <input
                      type="checkbox"
                      checked={policy.finance_group_ids.includes(g.id)}
                      onChange={(e) =>
                        select("finance_group_ids", g.id, e.target.checked)
                      }
                    />
                    财务报告群：{g.title}
                  </label>
                ))}
            </fieldset>
            <button className="button primary" disabled={busy}>
              保存运营设置
            </button>
          </form>
        )}
      </section>
      <section className="panel messaging-card">
        <div className="messaging-heading">
          <h3>运营事件记录</h3>
          <button className="button" onClick={() => setRev((x) => x + 1)}>
            刷新运营记录
          </button>
        </div>
        {events.map((e) => (
          <article className="notice-item" key={e.id}>
            <h4>{e.title}</h4>
            <time>{when(e.created_at)}</time>
            <p>{e.body}</p>
          </article>
        ))}
        {!events.length && (
          <p className="muted">
            暂无运营事件；投递状态可在通知发送记录中查看。
          </p>
        )}
        <div className="messaging-pages">
          <button
            className="button"
            disabled={page === 1}
            onClick={() => setPage((x) => x - 1)}
          >
            上一页
          </button>
          <span>第 {page} 页</span>
          <button
            className="button"
            disabled={events.length < 20}
            onClick={() => setPage((x) => x + 1)}
          >
            下一页
          </button>
        </div>
      </section>
    </>
  );
}
function RegistrationPolicy({ notify }: { notify: (s: string) => void }) {
  type Registration = {
    captcha_enabled: boolean;
    domain_mode: string;
    domains: string[];
    version: number;
  };
  const [p, setP] = useState<Registration | null>(null),
    [domains, setDomains] = useState(""),
    [configured, setConfigured] = useState(false),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false),
    [rev, setRev] = useState(0);
  useEffect(() => {
    let live = true;
    api<{ policy: Registration; captcha_configured: boolean }>(
      "/registration-policy",
    )
      .then((d) => {
        if (live) {
          setP(d.policy);
          setDomains(d.policy.domains.join("\n"));
          setConfigured(d.captcha_configured);
        }
      })
      .catch((e) => {
        if (live) setError(errorText(e));
      });
    return () => {
      live = false;
    };
  }, [rev]);
  async function save(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await api("/registration-policy", "PUT", {
        ...p,
        domains: domains
          .split(/[\n,]/)
          .map((x) => x.trim())
          .filter(Boolean),
      });
      notify("注册防刷设置已保存");
      setRev((x) => x + 1);
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <section className="panel messaging-card">
      <h2>注册防刷</h2>
      {error && (
        <p className="error-box" role="alert">
          {error}
        </p>
      )}
      {p && (
        <form className="settings-form" onSubmit={save}>
          <label className="messaging-check">
            <input
              type="checkbox"
              disabled={!configured && !p.captcha_enabled}
              checked={p.captcha_enabled}
              onChange={(e) =>
                setP({ ...p, captcha_enabled: e.target.checked })
              }
            />
            启用 Turnstile 注册人机验证
          </label>
          <p className="muted">
            {configured
              ? "Turnstile 已配置。服务端验证挑战结果、站点域名与注册用途。"
              : "请先配置 PANEL_TURNSTILE_SITE_KEY 和 PANEL_TURNSTILE_SECRET，再重启服务。"}
            使用邮件注册时，在发送注册验证码前验证人机挑战。
          </p>
          <Field label="注册邮箱域名过滤">
            <select
              value={p.domain_mode}
              onChange={(e) => setP({ ...p, domain_mode: e.target.value })}
            >
              <option value="off">关闭域名过滤</option>
              <option value="allow">仅允许白名单域名</option>
              <option value="deny">拒绝黑名单域名</option>
            </select>
          </Field>
          <Field label="邮箱域名（每行一个）">
            <textarea
              rows={8}
              maxLength={50000}
              value={domains}
              onChange={(e) => setDomains(e.target.value)}
              placeholder={"example.com\nexample.org"}
            />
          </Field>
          <p className="muted">
            最多 200 项，填写域名即可，无需 @
            或通配符，包含其子域名。仅影响新注册和注册验证码发送，不改变已有用户登录。
          </p>
          <button className="button primary" disabled={busy}>
            保存注册防刷设置
          </button>
        </form>
      )}
    </section>
  );
}

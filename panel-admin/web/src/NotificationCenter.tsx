import { useEffect, useState, type FormEvent } from "react";
import { userApi } from "./portal-api";
import { publicGet } from "./services-api";
import { Field } from "./FormField";
import { errorText, when } from "./commerce-api";
import "./messaging.css";
export type Notice = {
  id: number;
  kind: string;
  title: string;
  body: string;
  read_at: string | null;
  created_at: string;
};
type Preferences = {
  daily_usage: boolean;
  email_enabled: boolean;
  telegram_enabled: boolean;
  low_traffic: boolean;
  expiry: boolean;
  payments: boolean;
  plans: boolean;
  tickets: boolean;
  maintenance: boolean;
  announcements: boolean;
  bot_subscription: boolean;
  low_traffic_percent: number;
  expiry_days: number;
};
type Binding = {
  enabled: boolean;
  username: string;
  binding: {
    telegram_id: number;
    username: string;
    created_at: string;
    login_enabled?: boolean;
  } | null;
};
const kinds: Record<string, string> = {
  daily_usage: "每日用量报告",
  low_traffic: "流量提醒",
  expiry: "到期提醒",
  payment: "到账与支付",
  plan: "套餐与附加包",
  ticket: "工单回复",
  maintenance: "维护通知",
  announcement: "站点公告",
};
export function NotificationCenter({
  notify,
  onUnread,
}: {
  notify: (s: string) => void;
  onUnread: (n: number) => void;
}) {
  const [items, setItems] = useState<Notice[]>([]),
    [total, setTotal] = useState(0),
    [unread, setUnread] = useState(0),
    [page, setPage] = useState(1),
    [rev, setRev] = useState(0),
    [error, setError] = useState("");
  const [prefs, setPrefs] = useState<Preferences | null>(null),
    [binding, setBinding] = useState<Binding | null>(null),
    [mail, setMail] = useState(false),
    [busy, setBusy] = useState(false),
    [password, setPassword] = useState(""),
    [code, setCode] = useState(""),
    [link, setLink] = useState(""),
    [expires, setExpires] = useState(0),
    [confirm, setConfirm] = useState(false);
  useEffect(() => {
    let live = true;
    Promise.all([
      userApi<Preferences>("/notification-preferences"),
      userApi<Binding>("/telegram"),
      publicGet<{ mail_enabled: boolean }>("/capabilities"),
    ])
      .then(([p, b, c]) => {
        if (live) {
          setPrefs(p);
          setBinding(b);
          setMail(c.mail_enabled);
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
    userApi<{ items: Notice[]; total: number; unread: number }>(
      `/notifications?page=${page}`,
    )
      .then((d) => {
        if (live) {
          setItems(d.items);
          setTotal(d.total);
          setUnread(d.unread);
          onUnread(d.unread);
        }
      })
      .catch((e) => {
        if (live) setError(errorText(e));
      });
    return () => {
      live = false;
    };
  }, [page, rev, onUnread]);
  useEffect(() => {
    if (!link) return;
    const timer = window.setTimeout(
      () => setLink(""),
      Math.max(0, expires - Date.now()),
    );
    return () => window.clearTimeout(timer);
  }, [link, expires]);
  async function save(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await userApi("/notification-preferences", "PUT", prefs);
      notify("消息偏好已保存");
      setRev((x) => x + 1);
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  async function change(action: "bind" | "unbind") {
    setBusy(true);
    setError("");
    try {
      const d = await userApi<{ url: string; expires_in: number }>(
        `/telegram/${action}`,
        "POST",
        { password, code },
      );
      setPassword("");
      setCode("");
      setConfirm(false);
      setLink(d.url);
      setExpires(Date.now() + d.expires_in * 1000);
      if (action === "unbind") notify("Telegram 已解绑");
      setRev((x) => x + 1);
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  async function toggleLogin() {
    if (!password) {
      setError("请输入当前密码后修改 Telegram 登录设置");
      return;
    }
    setBusy(true);
    setError("");
    try {
      const enabled = !binding?.binding?.login_enabled;
      await userApi("/telegram/login", "POST", { enabled, password, code });
      setPassword("");
      setCode("");
      setRev((v) => v + 1);
      notify(
        enabled
          ? "Telegram 登录已开启"
          : "Telegram 登录已关闭，相关登录会话已撤销",
      );
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  async function read(id: number) {
    try {
      await userApi("/notifications/read", "POST", { id });
      setRev((x) => x + 1);
    } catch (e) {
      setError(errorText(e));
    }
  }
  const checks: [keyof Preferences, string][] = [
    ["daily_usage", "每日用量报告（上一 UTC 自然日）"],
    ["low_traffic", "流量不足"],
    ["expiry", "到期与已到期"],
    ["payments", "余额到账与订单支付"],
    ["plans", "套餐、附加包生效"],
    ["tickets", "客服工单回复"],
    ["maintenance", "节点维护开始与结束"],
    ["announcements", "管理员公告"],
  ];
  return (
    <div className="billing-stack">
      <div className="messaging-heading">
        <div>
          <h2>消息与 Telegram</h2>
          <p>管理消息、接收渠道和机器人账户。</p>
        </div>
        <button className="button" onClick={() => setRev((x) => x + 1)}>
          刷新消息与绑定状态
        </button>
      </div>
      {error && (
        <div className="error-box" role="alert">
          {error}
        </div>
      )}
      <section className="panel messaging-card">
        <div className="messaging-heading">
          <h3>
            站内消息 <span className="tag">{unread} 条未读</span>
          </h3>
          <button className="button" disabled={!unread} onClick={() => read(0)}>
            全部标为已读
          </button>
        </div>
        {items.length === 0 ? (
          <p className="muted">
            暂无消息。到账、套餐生效和服务提醒会显示在这里。
          </p>
        ) : (
          <div className="notice-list">
            {items.map((n) => (
              <article
                className={`notice-item ${n.read_at ? "" : "unread"}`}
                key={n.id}
              >
                <div>
                  <span className="tag">{kinds[n.kind] || n.kind}</span>
                  <time>{when(n.created_at)}</time>
                </div>
                <h4>{n.title}</h4>
                <p>{n.body}</p>
                {!n.read_at && (
                  <button className="button" onClick={() => read(n.id)}>
                    标为已读
                  </button>
                )}
              </article>
            ))}
          </div>
        )}
        <div className="messaging-pages">
          <button
            className="button"
            disabled={page <= 1}
            onClick={() => setPage((p) => p - 1)}
          >
            上一页
          </button>
          <span>
            第 {page} 页 · 共 {total} 条
          </span>
          <button
            className="button"
            disabled={page * 20 >= total}
            onClick={() => setPage((p) => p + 1)}
          >
            下一页
          </button>
        </div>
      </section>
      <div className="messaging-columns">
        <section className="panel messaging-card">
          <h3>消息偏好</h3>
          {prefs && (
            <form onSubmit={save}>
              <fieldset className="messaging-checks">
                <legend>接收渠道</legend>
                <p className="muted">
                  选中的消息类型会显示在站内。邮件与 Telegram 需单独开启。
                </p>
                <label>
                  <input
                    type="checkbox"
                    checked={prefs.email_enabled}
                    disabled={!mail}
                    onChange={(e) =>
                      setPrefs({ ...prefs, email_enabled: e.target.checked })
                    }
                  />
                  邮件通知{!mail && "（暂未开放）"}
                </label>
                <label>
                  <input
                    type="checkbox"
                    checked={prefs.telegram_enabled}
                    disabled={!binding?.enabled || !binding.binding}
                    onChange={(e) =>
                      setPrefs({ ...prefs, telegram_enabled: e.target.checked })
                    }
                  />
                  Telegram 私聊通知
                </label>
                <p className="muted">
                  邮件通知要求已验证邮箱；绑定成功后，Telegram
                  通知仍需在此开启。
                </p>
              </fieldset>
              <fieldset className="messaging-checks">
                <legend>消息类型</legend>
                {checks.map(([key, label]) => (
                  <label key={key}>
                    <input
                      type="checkbox"
                      checked={prefs[key] as boolean}
                      onChange={(e) =>
                        setPrefs({ ...prefs, [key]: e.target.checked })
                      }
                    />
                    {label}
                  </label>
                ))}
              </fieldset>
              <div className="form-grid">
                <Field label="剩余流量阈值（%）">
                  <input
                    type="number"
                    min="1"
                    max="50"
                    required
                    value={prefs.low_traffic_percent}
                    onChange={(e) =>
                      setPrefs({
                        ...prefs,
                        low_traffic_percent: Number(e.target.value),
                      })
                    }
                  />
                </Field>
                <Field label="提前提醒天数">
                  <input
                    type="number"
                    min="1"
                    max="30"
                    required
                    value={prefs.expiry_days}
                    onChange={(e) =>
                      setPrefs({
                        ...prefs,
                        expiry_days: Number(e.target.value),
                      })
                    }
                  />
                </Field>
              </div>
              <label className="messaging-check">
                <input
                  type="checkbox"
                  checked={prefs.bot_subscription}
                  onChange={(e) =>
                    setPrefs({ ...prefs, bot_subscription: e.target.checked })
                  }
                />
                允许机器人在私聊中发送完整订阅地址
              </label>
              <p className="muted">
                订阅地址可直接使用你的服务，仅在你需要时开启。
              </p>
              <button className="button primary" disabled={busy}>
                保存消息偏好
              </button>
            </form>
          )}
        </section>
        <section className="panel messaging-card">
          <h3>Telegram 账户</h3>
          {binding?.binding ? (
            <p>
              已绑定：
              {binding.binding.username
                ? `@${binding.binding.username}`
                : binding.binding.telegram_id}{" "}
              <span className="tag">{when(binding.binding.created_at)}</span>
            </p>
          ) : (
            <p className="muted">
              {binding?.enabled
                ? "当前未绑定 Telegram。生成链接后，请用你的 Telegram 账户在机器人私聊中完成绑定。"
                : "管理员尚未启用 Telegram 机器人。"}
            </p>
          )}
          {(binding?.enabled || binding?.binding) && (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                if (binding.binding) {
                  setConfirm(true);
                } else void change("bind");
              }}
            >
              <Field label="当前密码">
                <input
                  type="password"
                  autoComplete="current-password"
                  required
                  maxLength={72}
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                />
              </Field>
              <Field label="双重认证码 / 恢复码（已开启时必填）">
                <input
                  autoComplete="one-time-code"
                  value={code}
                  onChange={(e) => setCode(e.target.value)}
                  maxLength={30}
                />
              </Field>
              <button className="button" disabled={busy}>
                {binding.binding ? "解除绑定" : "生成绑定链接"}
              </button>
              {binding.binding && (
                <>
                  <p className="muted">
                    Telegram 登录：
                    {binding.binding.login_enabled ? "已开启" : "未开启"}
                    。开启后可用机器人确认登录，仍保留网站双重认证；关闭或解绑会撤销
                    Telegram 登录会话。
                  </p>
                  <button
                    type="button"
                    className="button"
                    disabled={busy}
                    onClick={toggleLogin}
                  >
                    {binding.binding.login_enabled
                      ? "关闭 Telegram 登录"
                      : "开启 Telegram 登录"}
                  </button>
                </>
              )}
              {confirm && (
                <div className="messaging-confirm">
                  <p>
                    确认解绑？Telegram
                    通知将停止，已启用解绑校验的群可能移出此账户。
                  </p>
                  <button
                    type="button"
                    className="button danger"
                    disabled={busy}
                    onClick={() => change("unbind")}
                  >
                    确认解除绑定
                  </button>
                  <button
                    type="button"
                    className="button"
                    onClick={() => setConfirm(false)}
                  >
                    取消
                  </button>
                </div>
              )}
            </form>
          )}
          {link && (
            <div className="messaging-confirm">
              <p>链接 10 分钟内有效，仅可使用一次。</p>
              <a
                className="button primary"
                href={link}
                target="_blank"
                rel="noopener noreferrer"
              >
                打开 Telegram 完成绑定
              </a>
              <p className="muted">完成后点击“刷新消息与绑定状态”。</p>
            </div>
          )}
          {binding?.enabled && (
            <>
              <h4>机器人私聊菜单</h4>
              <p className="muted">
                /login 登录网站；/logins 登录记录；/online 在线连接；/subhistory
                订阅历史；/usage 昨日用量；/audit 审计命中；/rates
                倍率。账户、流量、余额、订单、订阅、状态和解绑菜单也可继续使用。
              </p>
              <a
                href={`https://t.me/${binding.username}`}
                target="_blank"
                rel="noopener noreferrer"
                className="button"
              >
                打开 @{binding.username}
              </a>
            </>
          )}
        </section>
      </div>
    </div>
  );
}

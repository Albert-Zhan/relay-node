import { OperationsAdmin } from "./OperationsAdmin";
import { BillingPolicyDialog } from "./BillingPolicy";
import { AdminSecurity } from "./AdminSecurity";
import { MessagingAdmin } from "./MessagingAdmin";
import { SupportAdmin } from "./SupportAdmin";
import { CommerceAdmin } from "./CommerceAdmin";
import { SiteSettings, PortalAccountEditor } from "./PortalAdmin";
import { SubscriptionPanel, accessLabels } from "./Subscription";
import { NodeRuntime } from "./NodeRuntime";
import { Detection } from "./Detection";
import { Certificates, type Certificate } from "./Certificates";
import { Field } from "./FormField";
import { NodeProtocolFields } from "./NodeProtocolFields";
import {
  useCallback,
  useEffect,
  useId,
  useRef,
  useState,
  type FormEvent,
  type ReactNode,
} from "react";
import {
  api,
  setSession,
  type Audit,
  type Dashboard,
  type Node,
  type Online,
  type Page,
  type Session,
  type Settings,
  type User,
} from "./api";

const GiB = 1024 ** 3;
const protocols: Record<string, string> = {
  vmess: "VMess",
  vless: "VLESS",
  trojan: "Trojan",
  ss2022: "SS2022",
};
const routes = [
  ["overview", "概览", "grid"],
  ["nodes", "节点管理", "server"],
  ["certificates", "证书管理", "shield"],
  ["users", "用户管理", "users"],
  ["commerce", "业务管理", "billing"],
  ["support", "支持与教程", "support"],
  ["messaging", "通知与 Telegram", "support"],
  ["operations", "运营管理", "settings"],
  ["online", "在线 IP", "globe"],
  ["detection", "访问审计", "shield"],
  ["audits", "操作日志", "history"],
  ["settings", "设置", "settings"],
] as const;
function Icon({ name, size = 20 }: { name: string; size?: number }) {
  const paths: Record<string, ReactNode> = {
    support: (
      <>
        <path d="M5 4h14v13H9l-4 4V4ZM8 8h8M8 12h6" />
      </>
    ),
    billing: (
      <>
        <rect x="3" y="6" width="18" height="14" rx="2" />
        <path d="M3 9V5a2 2 0 0 1 2-2h12v3M16 11h5v5h-5z" />
      </>
    ),
    grid: (
      <>
        <rect x="3" y="3" width="7" height="7" rx="1.5" />
        <rect x="14" y="3" width="7" height="7" rx="1.5" />
        <rect x="3" y="14" width="7" height="7" rx="1.5" />
        <rect x="14" y="14" width="7" height="7" rx="1.5" />
      </>
    ),
    server: (
      <>
        <rect x="3" y="3" width="18" height="7" rx="2" />
        <rect x="3" y="14" width="18" height="7" rx="2" />
        <path d="M7 6.5h.01M7 17.5h.01M11 6.5h6M11 17.5h6" />
      </>
    ),
    users: (
      <>
        <path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2M22 21v-2a4 4 0 0 0-3-3.87" />
        <circle cx="9" cy="7" r="4" />
        <path d="M16 3.13a4 4 0 0 1 0 7.75" />
      </>
    ),
    globe: (
      <>
        <circle cx="12" cy="12" r="9" />
        <path d="M3 12h18M12 3c5 5 5 13 0 18-5-5-5-13 0-18" />
      </>
    ),
    history: (
      <>
        <path d="M3 11a9 9 0 1 1 2 7M3 4v7h7M12 7v5l3 2" />
      </>
    ),
    settings: (
      <>
        <path d="m12 3 2 3 4-1 1 4 3 3-3 3-1 4-4-1-2 3-2-3-4 1-1-4-3-3 3-3 1-4 4 1Z" />
        <circle cx="12" cy="12" r="3" />
      </>
    ),
    plus: <path d="M12 5v14M5 12h14" />,
    arrow: <path d="M7 17 17 7M7 7h10v10" />,
    refresh: (
      <>
        <path d="M20 7v5h-5M4 17v-5h5M6 6a8 8 0 0 1 13 2M18 18a8 8 0 0 1-13-2" />
      </>
    ),
    search: (
      <>
        <circle cx="10.5" cy="10.5" r="6.5" />
        <path d="m16 16 5 5" />
      </>
    ),
    logout: (
      <>
        <path d="M9 4H4v16h5M13 8l4 4-4 4M8 12h13" />
      </>
    ),
    copy: (
      <>
        <rect x="8" y="8" width="12" height="12" rx="2" />
        <path d="M16 8V4H4v12h4" />
      </>
    ),
    shield: (
      <>
        <path d="m12 3 8 3v6c0 5-8 9-8 9s-8-4-8-9V6Z" />
        <path d="m8 12 3 3 5-6" />
      </>
    ),
    close: <path d="m6 6 12 12M18 6 6 18" />,
  };
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.7"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      {paths[name] || paths.grid}
    </svg>
  );
}
function bytes(n: number) {
  if (!n) return "0 B";
  const i = Math.max(0, Math.min(Math.floor(Math.log(n) / Math.log(1024)), 5));
  return `${(n / 1024 ** i).toFixed(i ? 2 : 0)} ${["B", "KiB", "MiB", "GiB", "TiB", "PiB"][i]}`;
}
function date(value: string | null) {
  return value
    ? new Date(value).toLocaleString("zh-CN", { hour12: false })
    : "尚未接入";
}
function message(error: unknown) {
  return error instanceof Error ? error.message : "操作失败，请稍后重试";
}
function Badge({
  children,
  tone = "muted",
}: {
  children: ReactNode;
  tone?: string;
}) {
  return <span className={`badge ${tone}`}>{children}</span>;
}
function Empty({
  title,
  text,
  action,
}: {
  title: string;
  text: string;
  action?: ReactNode;
}) {
  return (
    <div className="empty">
      <span className="empty-icon">
        <Icon name="server" size={28} />
      </span>
      <h3>{title}</h3>
      <p>{text}</p>
      {action}
    </div>
  );
}
function Modal({
  title,
  children,
  onClose,
  wide = false,
}: {
  title: string;
  children: ReactNode;
  onClose: () => void;
  wide?: boolean;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const id = useId();
  useEffect(() => {
    const el = ref.current!;
    el.showModal();
    return () => el.close();
  }, []);
  return (
    <dialog
      ref={ref}
      className={wide ? "wide" : ""}
      aria-labelledby={id}
      onCancel={onClose}
    >
      <div className="modal-head">
        <h2 id={id}>{title}</h2>
        <button className="icon-button" aria-label="关闭" onClick={onClose}>
          <Icon name="close" />
        </button>
      </div>
      {children}
    </dialog>
  );
}
function ErrorBox({ value }: { value: string }) {
  return value ? (
    <div role="alert" className="error-box">
      {value}
    </div>
  ) : null;
}
function Pagination({
  total,
  page,
  setPage,
}: {
  total: number;
  page: number;
  setPage: (page: number) => void;
}) {
  return (
    <div className="pagination">
      <span>共 {total} 条记录</span>
      <div>
        <button
          className="button small"
          disabled={page === 1}
          onClick={() => setPage(page - 1)}
        >
          上一页
        </button>
        <span>
          第 {page} / {Math.max(1, Math.ceil(total / 20))} 页
        </span>
        <button
          className="button small"
          disabled={page * 20 >= total}
          onClick={() => setPage(page + 1)}
        >
          下一页
        </button>
      </div>
    </div>
  );
}
function usePage<T>(path: string, revision: number) {
  const [data, setData] = useState<Page<T>>({
    items: [],
    total: 0,
    page: 1,
    page_size: 20,
  });
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  useEffect(() => {
    let active = true;
    const load = () =>
      api<Page<T>>(path)
        .then((value) => {
          if (active) {
            setData(value);
            setError("");
          }
        })
        .catch((e) => {
          if (active) setError(message(e));
        })
        .finally(() => {
          if (active) setLoading(false);
        });
    setLoading(true);
    void load();
    const timer = window.setInterval(load, 30000);
    return () => {
      active = false;
      clearInterval(timer);
    };
  }, [path, revision]);
  return { data, error, loading };
}

function Login({ onLogin }: { onLogin: (s: Session) => void }) {
  const [name, setName] = useState("admin");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [mfa, setMFA] = useState(false),
    [code, setCode] = useState("");
  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const r = await api<Session & { mfa_required?: boolean }>(
        "/login",
        "POST",
        { name, password, code },
      );
      if (r.mfa_required) {
        setMFA(true);
        return;
      }
      onLogin(r);
    } catch (e) {
      setError(message(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <main className="login-page">
      <section className="login-brand">
        <div className="wordmark">
          <span className="brand-symbol">p</span>Panel Admin
        </div>
        <div>
          <span className="eyebrow">YOUR NETWORK, IN VIEW</span>
          <h1>
            专注节点。
            <br />
            管理访问。
          </h1>
          <p>
            节点配置、用户权限与使用情况，
            <br />
            在同一个工作台中管理。
          </p>
          <div className="login-decoration">
            <span />
            <span />
            <span />
            <span />
            <span />
          </div>
        </div>
        <small>SSPanel 兼容管理后台 · v0.1</small>
      </section>
      <section className="login-form-wrap">
        <form onSubmit={submit} className="login-form">
          <span className="login-shield">
            <Icon name="shield" size={26} />
          </span>
          <h2>管理员登录</h2>
          <p>使用部署时创建的管理员账户。</p>
          <ErrorBox value={error} />
          <Field label="用户名">
            <input
              autoComplete="username"
              value={name}
              onChange={(e) => setName(e.target.value)}
              required
              autoFocus
              maxLength={64}
            />
          </Field>
          <Field label="密码">
            <input
              type="password"
              autoComplete="current-password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              required
              maxLength={72}
            />
          </Field>
          {mfa && (
            <Field label="管理员动态验证码 / 恢复码">
              <input
                required
                autoComplete="one-time-code"
                maxLength={30}
                value={code}
                onChange={(e) => setCode(e.target.value)}
              />
            </Field>
          )}
          <button className="button primary login-submit" disabled={busy}>
            {busy ? "正在登录…" : "登录管理后台"}
            <Icon name="arrow" size={17} />
          </button>
          <p className="login-note">
            <a href="/login">用户登录</a> · <a href="/">返回官网</a>
          </p>
        </form>
      </section>
    </main>
  );
}

export default function App() {
  useEffect(() => {
    document.title = "Panel Admin · 管理后台";
  }, []);
  const [session, updateSession] = useState<Session | null>(null);
  const [checking, setChecking] = useState(true);
  const [route, setRoute] = useState(location.hash.slice(2) || "overview");
  const [revision, revise] = useState(0);
  const [toast, setToast] = useState("");
  const [nodeForm, setNodeForm] = useState<Node | "new" | null>(null);
  const [userForm, setUserForm] = useState<User | "new" | null>(null);
  const [portalAccountUser, setPortalAccountUser] = useState<User | null>(null);
  const [subscription, setSubscription] = useState<User | null>(null);
  const [connection, setConnection] = useState<{
    title: string;
    value: string;
    note: string;
    choices?: { name: string; value: string }[];
  } | null>(null);
  const [confirm, setConfirm] = useState<{
    title: string;
    text: string;
    run: () => Promise<void>;
  } | null>(null);
  const [busy, setBusy] = useState(false);
  const [confirmError, setConfirmError] = useState("");
  const [nodeOptions, setNodeOptions] = useState<Node[]>([]);
  const notify = useCallback((value: string) => {
    setToast(value);
    window.setTimeout(() => setToast(""), 4000);
  }, []);
  const loggedIn = useCallback((value: Session) => {
    updateSession(value);
    setSession(value.csrf_token, () => updateSession(null));
  }, []);
  useEffect(() => {
    api<Session>("/session")
      .then(loggedIn)
      .catch(() => {})
      .finally(() => setChecking(false));
  }, [loggedIn]);
  useEffect(() => {
    const change = () => setRoute(location.hash.slice(2) || "overview");
    window.addEventListener("hashchange", change);
    return () => window.removeEventListener("hashchange", change);
  }, []);
  useEffect(() => {
    if (!session) return;
    let active = true;
    void (async () => {
      const nodes: Node[] = [];
      let page = 1;
      while (page <= 100) {
        const result = await api<Page<Node>>(
          `/nodes?page=${page}&page_size=100`,
        );
        nodes.push(...result.items);
        if (nodes.length >= result.total) break;
        page++;
      }
      if (active) setNodeOptions(nodes);
    })().catch(() => {});
    return () => {
      active = false;
    };
  }, [session, revision]);
  const refresh = () => revise((n) => n + 1);
  async function copy(value: string) {
    try {
      if (navigator.clipboard) await navigator.clipboard.writeText(value);
      else {
        const el = document.createElement("textarea");
        el.value = value;
        document.body.append(el);
        el.select();
        if (!document.execCommand("copy")) throw new Error();
        el.remove();
      }
      notify("已复制到剪贴板");
    } catch {
      notify("复制失败，请手动选择文本复制");
    }
  }
  async function openNode(node: Node) {
    try {
      const detail = await api<{ node: Node }>(`/nodes/${node.id}`);
      setNodeForm(detail.node);
    } catch (e) {
      notify(message(e));
    }
  }
  async function connectNode(node: Node) {
    try {
      const data = await api<{ xrayr_config: string }>(`/nodes/${node.id}`);
      setConnection({
        title: `${node.name} · 节点接入`,
        value: data.xrayr_config,
        note: "将配置保存到节点的 config.yml。已绑定托管证书的 TLS 节点会自动拉取；未绑定时使用节点本地证书。接入密钥请妥善保管。",
      });
    } catch (e) {
      notify(message(e));
    }
  }
  async function userConnections(user: User) {
    try {
      const data = await api<{
        access_state: string;
        items: {
          name: string;
          config: unknown;
          share_link?: string;
          share_error?: string;
        }[];
      }>(`/users/${user.id}/connections`);
      const choices = data.items.flatMap((item) => [
        {
          name: `${item.name} · Xray 配置`,
          value: JSON.stringify(item.config, null, 2),
        },
        ...(item.share_link
          ? [{ name: `${item.name} · 分享链接`, value: item.share_link }]
          : []),
      ]);
      const warnings = data.items
        .filter((item) => item.share_error)
        .map((item) => `${item.name}：${item.share_error}`)
        .join("；");
      setConnection({
        title: `${user.name} · 客户端配置`,
        value:
          choices[0]?.value ??
          `当前没有可用配置。用户准入：${accessLabels[data.access_state] || data.access_state}；请检查节点启用、配额和分配。`,
        choices,
        note: `只展示当前允许使用的节点。Xray 出站配置需自行配合客户端入站；分享链接需使用支持对应协议和传输的客户端。${warnings}`,
      });
    } catch (e) {
      notify(message(e));
    }
  }
  async function status(kind: string, id: number, enabled: boolean) {
    try {
      await api(`/${kind}/${id}/status`, "POST", { enabled });
      refresh();
      notify(enabled ? "已启用，等待节点同步" : "已停用，等待节点同步");
    } catch (e) {
      notify(message(e));
    }
  }
  function action(
    kind: "nodes" | "users",
    id: number,
    suffix: string,
    title: string,
    text: string,
  ) {
    setConfirmError("");
    setConfirm({
      title,
      text,
      run: async () => {
        await api(`/${kind}/${id}${suffix}`, suffix ? "POST" : "DELETE");
        refresh();
        notify("操作已完成");
      },
    });
  }
  if (checking)
    return (
      <div className="boot">
        <span className="brand-symbol">p</span>
        <p>正在加载管理后台…</p>
      </div>
    );
  if (!session) return <Login onLogin={loggedIn} />;
  const title = routes.find((r) => r[0] === route)?.[1] || "概览";
  return (
    <div className="shell">
      <aside className="sidebar">
        <a className="wordmark" href="#/overview">
          <span className="brand-symbol">p</span>
          <span>
            Panel Admin<small>NODE CONTROL</small>
          </span>
        </a>
        <span className="nav-heading">管理工作台</span>
        <nav>
          {routes.map(([id, label, icon]) => (
            <a
              key={id}
              className={route === id ? "active" : ""}
              href={`#/${id}`}
              aria-label={label}
            >
              <Icon name={icon} />
              <span>{label}</span>
              {route === id && <i />}
            </a>
          ))}
        </nav>
        <div className="sidebar-bottom">
          <div className="compat">
            <Icon name="shield" size={17} />
            <span>SSPanel 兼容接口</span>
          </div>
          <span>Panel Admin / v0.1.0</span>
        </div>
      </aside>
      <div className="workspace">
        <header className="topbar">
          <div>
            <span>工作台</span>
            <b>/</b>
            <strong>{title}</strong>
          </div>
          <div className="account">
            <span className="avatar">{session.name[0]?.toUpperCase()}</span>
            <span>
              {session.name}
              <small>管理员</small>
            </span>
            <button
              className="icon-button"
              title="退出登录"
              aria-label="退出登录"
              onClick={() =>
                void api("/logout", "POST")
                  .then(() => updateSession(null))
                  .catch((e) => notify(message(e)))
              }
            >
              <Icon name="logout" size={18} />
            </button>
          </div>
        </header>
        <main className="main">
          <div className="page-heading">
            <div>
              <span className="eyebrow">CONTROL CENTER</span>
              <h1>{title}</h1>
              <p>
                {
                  (
                    {
                      overview: "查看节点运行情况与近期流量。",
                      nodes: "配置节点参数，复制接入信息并查看同步状态。",
                      certificates: "集中签发、续期和分发节点 TLS 证书。",
                      users: "分配节点访问权限，设置配额、有效期与限制。",
                      commerce:
                        "管理套餐、价格周期、订单收款、优惠码和余额账户。",
                      online: "查看节点最近上报的用户来源 IP。",
                      detection: "管理目标访问规则，查看节点上报的命中记录。",
                      audits: "追踪管理员的配置变更与关键操作。",
                      settings: "管理官网、注册开关、登录凭据与部署信息。",
                    } as Record<string, string>
                  )[route]
                }
              </p>
            </div>
            <div className="heading-actions">
              <button className="button" onClick={refresh}>
                <Icon name="refresh" size={16} />
                刷新
              </button>
              {route === "nodes" && (
                <button
                  className="button primary"
                  onClick={() => setNodeForm("new")}
                >
                  <Icon name="plus" size={17} />
                  新建节点
                </button>
              )}
              {route === "users" && (
                <button
                  className="button primary"
                  onClick={() => setUserForm("new")}
                >
                  <Icon name="plus" size={17} />
                  新建用户
                </button>
              )}
            </div>
          </div>
          {route === "overview" && <Overview revision={revision} />}
          {route === "certificates" && <Certificates revision={revision} />}
          {route === "nodes" && (
            <Nodes
              revision={revision}
              notify={notify}
              edit={openNode}
              connect={connectNode}
              status={status}
              create={() => setNodeForm("new")}
              action={action}
            />
          )}
          {route === "users" && (
            <Users
              revision={revision}
              nodes={nodeOptions}
              edit={setUserForm}
              connect={userConnections}
              subscribe={setSubscription}
              account={setPortalAccountUser}
              status={status}
              create={() => setUserForm("new")}
              action={action}
            />
          )}
          {route === "online" && (
            <OnlinePage revision={revision} nodes={nodeOptions} />
          )}
          {route === "detection" && (
            <Detection revision={revision} nodes={nodeOptions} />
          )}
          {route === "commerce" && (
            <CommerceAdmin revision={revision} notify={notify} />
          )}
          {route === "support" && (
            <SupportAdmin nodes={nodeOptions} notify={notify} />
          )}
          {route === "messaging" && (
            <MessagingAdmin notify={notify} nodes={nodeOptions} />
          )}
          {route === "operations" && <OperationsAdmin notify={notify} />}
          {route === "audits" && <Audits revision={revision} />}
          {route === "settings" && (
            <SettingsPage
              onLogout={() => updateSession(null)}
              notify={notify}
            />
          )}
        </main>
        <footer className="page-footer">
          <span>Panel Admin</span>
          <span>管理员工作台 · SSPanel 兼容模式</span>
        </footer>
      </div>
      {nodeForm && (
        <NodeForm
          node={nodeForm === "new" ? null : nodeForm}
          onClose={() => setNodeForm(null)}
          saved={() => {
            setNodeForm(null);
            refresh();
            notify("节点已保存，等待后端同步");
          }}
        />
      )}
      {userForm && (
        <UserForm
          user={userForm === "new" ? null : userForm}
          nodes={nodeOptions}
          onClose={() => setUserForm(null)}
          saved={() => {
            setUserForm(null);
            refresh();
            notify("用户已保存，等待后端同步");
          }}
        />
      )}
      {portalAccountUser && (
        <Modal
          title={`${portalAccountUser.name} · 门户账户`}
          onClose={() => setPortalAccountUser(null)}
        >
          <PortalAccountEditor
            user={portalAccountUser}
            saved={() => {
              setPortalAccountUser(null);
              refresh();
              notify("门户账户已保存，原登录会话已失效");
            }}
          />
        </Modal>
      )}
      {subscription && (
        <Modal
          title={`${subscription.name} · 订阅管理`}
          wide
          onClose={() => setSubscription(null)}
        >
          <SubscriptionPanel user={subscription} notify={notify} />
        </Modal>
      )}
      {connection && (
        <Modal
          title={connection.title}
          wide
          onClose={() => setConnection(null)}
        >
          <div className="modal-body">
            <p className="notice">{connection.note}</p>
            {connection.choices && connection.choices.length > 0 && (
              <Field label="选择节点">
                <select
                  value={connection.value}
                  onChange={(e) =>
                    setConnection({ ...connection, value: e.target.value })
                  }
                >
                  {connection.choices.map((item, i) => (
                    <option key={i} value={item.value}>
                      {item.name}
                    </option>
                  ))}
                </select>
              </Field>
            )}
            <textarea
              className="code"
              aria-label="配置内容"
              readOnly
              value={connection.value}
              rows={15}
              spellCheck={false}
            />
          </div>
          <div className="modal-actions">
            <button className="button" onClick={() => setConnection(null)}>
              关闭
            </button>
            <button
              className="button primary"
              onClick={() => void copy(connection.value)}
            >
              <Icon name="copy" size={16} />
              复制配置
            </button>
          </div>
        </Modal>
      )}
      {confirm && (
        <Modal
          title={confirm.title}
          onClose={() => {
            if (!busy) setConfirm(null);
          }}
        >
          <div className="modal-body">
            <p>{confirm.text}</p>
            <ErrorBox value={confirmError} />
          </div>
          <div className="modal-actions">
            <button
              className="button"
              disabled={busy}
              onClick={() => setConfirm(null)}
            >
              取消
            </button>
            <button
              className="button danger"
              disabled={busy}
              onClick={async () => {
                setBusy(true);
                try {
                  await confirm.run();
                  setConfirm(null);
                } catch (e) {
                  setConfirmError(message(e));
                } finally {
                  setBusy(false);
                }
              }}
            >
              {busy ? "处理中…" : "确定操作"}
            </button>
          </div>
        </Modal>
      )}
      {toast && (
        <div className="toast" role="status">
          <Icon name="shield" size={17} />
          {toast}
        </div>
      )}
    </div>
  );
}

function Overview({ revision }: { revision: number }) {
  const [data, setData] = useState<Dashboard | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    let active = true;
    const load = () =>
      api<Dashboard>("/dashboard")
        .then((d) => {
          if (active) {
            setData(d);
            setError("");
          }
        })
        .catch((e) => {
          if (active) setError(message(e));
        });
    void load();
    const t = setInterval(load, 30000);
    return () => {
      active = false;
      clearInterval(t);
    };
  }, [revision]);
  const cards = [
    {
      label: "可用在线节点",
      value: data ? `${data.online_nodes}` : "—",
      sub: data
        ? `共 ${data.nodes} 个 · ${data.listening_nodes} 个监听在线`
        : "正在读取",
      icon: "server",
      color: "blue",
    },
    {
      label: "可用用户",
      value: data ? `${data.enabled_users}` : "—",
      sub: data ? `共 ${data.users} 个用户` : "正在读取",
      icon: "users",
      color: "purple",
    },
    {
      label: "近期在线 IP",
      value: data ? `${data.online_ips}` : "—",
      sub: data ? `${data.online_users} 位用户 · 近 3 分钟` : "正在读取",
      icon: "globe",
      color: "green",
    },
    {
      label: "累计原始流量",
      value: data ? bytes(data.traffic.upload + data.traffic.download) : "—",
      sub: "上传与下载合计 · 含历史记录",
      icon: "arrow",
      color: "orange",
    },
  ];
  const days = Array.from({ length: 7 }, (_, i) => {
    const d = new Date();
    d.setUTCDate(d.getUTCDate() - 6 + i);
    const day = d.toISOString().slice(0, 10);
    const row = data?.daily?.find((r) => r.day === day);
    return { day, up: row?.upload || 0, down: row?.download || 0 };
  });
  const max = Math.max(1, ...days.map((d) => d.up + d.down));
  return (
    <>
      <ErrorBox value={error} />
      <div className="stats-grid">
        {cards.map((card) => (
          <section className="stat-card" key={card.label}>
            <div>
              <span>{card.label}</span>
              <span className={`stat-icon ${card.color}`}>
                <Icon name={card.icon} size={19} />
              </span>
            </div>
            <strong>{card.value}</strong>
            <small>{card.sub}</small>
          </section>
        ))}
      </div>
      <div className="overview-grid">
        <section className="card traffic-card">
          <div className="card-heading">
            <div>
              <h2>流量趋势</h2>
              <p>最近 7 天 · UTC 日统计</p>
            </div>
            <Badge>原始流量</Badge>
          </div>
          <div className="chart-legend">
            <span>
              <i className="up" />
              上传
            </span>
            <span>
              <i className="down" />
              下载
            </span>
          </div>
          <svg
            className="traffic-chart"
            viewBox="0 0 700 250"
            role="img"
            aria-label="最近七天上传和下载流量柱状图"
          >
            {[0, 1, 2, 3].map((i) => (
              <g key={i}>
                <line
                  x1="65"
                  y1={30 + i * 55}
                  x2="680"
                  y2={30 + i * 55}
                  stroke="#e8edf4"
                  strokeDasharray="4 5"
                />
                <text
                  x="55"
                  y={34 + i * 55}
                  textAnchor="end"
                  fill="#8a94a6"
                  fontSize="11"
                >
                  {bytes((max * (3 - i)) / 3)}
                </text>
              </g>
            ))}
            {days.map((day, i) => (
              <g key={day.day}>
                <rect
                  x={92 + i * 84}
                  y={195 - (day.up / max) * 165}
                  width="17"
                  height={Math.max(day.up ? 2 : 0, (day.up / max) * 165)}
                  rx="3"
                  fill="#4c6fff"
                >
                  <title>
                    {day.day} 上传 {bytes(day.up)}
                  </title>
                </rect>
                <rect
                  x={114 + i * 84}
                  y={195 - (day.down / max) * 165}
                  width="17"
                  height={Math.max(day.down ? 2 : 0, (day.down / max) * 165)}
                  rx="3"
                  fill="#a9baff"
                >
                  <title>
                    {day.day} 下载 {bytes(day.down)}
                  </title>
                </rect>
                <text
                  x={110 + i * 84}
                  y="226"
                  textAnchor="middle"
                  fill="#8993a5"
                  fontSize="12"
                >
                  {day.day.slice(5).replace("-", "/")}
                </text>
              </g>
            ))}
          </svg>
          {data && !days.some((d) => d.up + d.down) && (
            <p className="chart-empty">
              暂无流量记录，节点上报后将在这里显示。
            </p>
          )}
        </section>
        <section className="card status-card">
          <div className="card-heading">
            <h2>接入与同步</h2>
            <Icon name="shield" size={21} />
          </div>
          <div className="status-orbit">
            <Icon name="server" size={40} />
          </div>
          <h3>
            {data?.nodes
              ? `${data.online_nodes} / ${data.nodes} 个节点已在线`
              : "等待第一个节点接入"}
          </h3>
          <p>
            节点成功拉取用户后更新心跳。
            <br />
            运行状态过期后不再计入可用节点；查看节点详情可区分接口访问与监听状态。
          </p>
          <a className="button primary" href="#/nodes">
            前往节点管理
            <Icon name="arrow" size={15} />
          </a>
          <div className="support-protocols">
            <span>当前开放协议</span>
            <div>
              <Badge tone="green">VLESS / REALITY</Badge>
              <Badge tone="blue">VMess</Badge>
              <Badge tone="purple">Trojan</Badge>
              <Badge>SS2022</Badge>
            </div>
          </div>
        </section>
      </div>
      <section className="card quick-guide">
        <div className="quick-guide-icon">
          <Icon name="plus" size={24} />
        </div>
        <div>
          <h3>从创建节点开始</h3>
          <p>创建节点 → 分配用户 → 复制三字段接入配置 → 查看同步与流量。</p>
        </div>
        <a href="#/nodes" className="text-link">
          管理节点 <Icon name="arrow" size={15} />
        </a>
      </section>
    </>
  );
}

type Actions = (
  kind: "nodes" | "users",
  id: number,
  suffix: string,
  title: string,
  text: string,
) => void;
function Nodes({
  revision,
  notify,
  edit,
  connect,
  status,
  create,
  action,
}: {
  revision: number;
  notify: (text: string) => void;
  edit: (n: Node) => void;
  connect: (n: Node) => void;
  status: (k: string, id: number, value: boolean) => void;
  create: () => void;
  action: Actions;
}) {
  const [q, setQ] = useState("");
  const [page, setPage] = useState(1);
  const [billingNode, setBillingNode] = useState<Node | null>(null),
    [billingRevision, setBillingRevision] = useState(0);
  const { data, error, loading } = usePage<Node>(
    `/nodes?page=${page}&q=${encodeURIComponent(q)}`,
    revision + billingRevision,
  );
  return (
    <section className="card">
      <div className="table-tools">
        <div className="search-input">
          <Icon name="search" size={17} />
          <input
            aria-label="搜索节点"
            placeholder="搜索节点名称或地址…"
            value={q}
            onChange={(e) => {
              setQ(e.target.value);
              setPage(1);
            }}
          />
        </div>
        <span className="subtle">心跳有效期 10 分钟</span>
      </div>
      <ErrorBox value={error} />
      {loading && !data.items.length ? (
        <p className="loading">正在读取节点…</p>
      ) : data.items.length === 0 ? (
        <Empty
          title="还没有匹配的节点"
          text="创建节点后，即可获取供 XrayR 使用的接入配置。"
          action={
            <button className="button primary" onClick={create}>
              创建节点
            </button>
          }
        />
      ) : (
        <div className="table-scroll">
          <table>
            <thead>
              <tr>
                <th>节点</th>
                <th>协议 / 传输</th>
                <th>状态</th>
                <th>流量 / 配额</th>
                <th>最近接口访问</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              {data.items.map((node) => (
                <tr key={node.id}>
                  <td>
                    <div className="entity">
                      <span className="entity-icon">
                        <Icon name="server" size={18} />
                      </span>
                      <div>
                        <strong>{node.name}</strong>
                        <small>
                          #{node.id} · {node.address}:
                          {node.settings.public_port || node.settings.port}
                        </small>
                      </div>
                    </div>
                  </td>
                  <td>
                    <Badge tone="blue">{protocols[node.protocol]}</Badge>
                    <small className="undertext">
                      {node.settings.transport.toUpperCase()} ·{" "}
                      {node.settings.security === "reality"
                        ? "REALITY"
                        : node.settings.security === "tls"
                          ? "TLS"
                          : "无 TLS"}
                    </small>
                  </td>
                  <td>
                    <button
                      className={`status-toggle ${node.enabled ? "on" : ""}`}
                      onClick={() => status("nodes", node.id, !node.enabled)}
                      title="切换启用状态"
                    >
                      <i />
                      {node.enabled ? "已启用" : "已停用"}
                    </button>
                    {node.access_state === "quota_exhausted" && (
                      <small className="undertext danger-text">
                        配额已用尽
                      </small>
                    )}
                    <NodeRuntime node={node} />
                  </td>
                  <td>
                    <strong className="table-number">
                      {bytes(node.upload + node.download)}
                    </strong>
                    <small className="undertext">
                      {node.traffic_limit
                        ? `/ ${bytes(node.traffic_limit)}`
                        : "不限制流量"}{" "}
                      · {node.traffic_rate}×
                      {node.traffic_reset_day > 0 && (
                        <span className="undertext">
                          每月 {node.traffic_reset_day} 日重置 · 下次{" "}
                          {node.next_traffic_reset_at
                            ? new Date(
                                node.next_traffic_reset_at,
                              ).toLocaleString("zh-CN", {
                                timeZone: "UTC",
                                hour12: false,
                              }) + " UTC"
                            : "未安排"}
                        </span>
                      )}
                    </small>
                  </td>
                  <td className="date-cell">{date(node.last_seen_at)}</td>
                  <td>
                    <div className="row-actions">
                      <button onClick={() => edit(node)}>编辑</button>
                      <button onClick={() => setBillingNode(node)}>
                        计费策略
                      </button>
                      <button onClick={() => connect(node)}>接入配置</button>
                      <details>
                        <summary aria-label={`${node.name}更多操作`}>
                          ···
                        </summary>
                        <div className="dropdown">
                          <button
                            onClick={() =>
                              action(
                                "nodes",
                                node.id,
                                "/reset-traffic",
                                "重置节点流量",
                                "只重置当前节点配额计数，历史每日流量保留。",
                              )
                            }
                          >
                            重置流量
                          </button>
                          <button
                            onClick={() =>
                              action(
                                "nodes",
                                node.id,
                                "/rotate-key",
                                "轮换接入密钥",
                                "旧 ApiKey 将立即失效。操作后请重新复制接入配置并同步到节点。",
                              )
                            }
                          >
                            轮换密钥
                          </button>
                          <button
                            className="danger-text"
                            onClick={() =>
                              action(
                                "nodes",
                                node.id,
                                "",
                                "删除节点",
                                "节点将停止接入；保留历史流量与审计记录。",
                              )
                            }
                          >
                            删除节点
                          </button>
                        </div>
                      </details>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <Pagination total={data.total} page={page} setPage={setPage} />
      {billingNode && (
        <BillingPolicyDialog
          node={billingNode}
          close={() => setBillingNode(null)}
          saved={() => {
            setBillingNode(null);
            setBillingRevision((v) => v + 1);
            notify("计费策略已保存");
          }}
        />
      )}
    </section>
  );
}

function Users({
  account,
  subscribe,
  revision,
  nodes,
  edit,
  connect,
  status,
  create,
  action,
}: {
  revision: number;
  nodes: Node[];
  edit: (u: User) => void;
  connect: (u: User) => void;
  subscribe: (u: User) => void;
  account: (u: User) => void;
  status: (k: string, id: number, value: boolean) => void;
  create: () => void;
  action: Actions;
}) {
  const [q, setQ] = useState("");
  const [page, setPage] = useState(1);
  const { data, error, loading } = usePage<User>(
    `/users?page=${page}&q=${encodeURIComponent(q)}`,
    revision,
  );
  return (
    <section className="card">
      <div className="table-tools">
        <div className="search-input">
          <Icon name="search" size={17} />
          <input
            aria-label="搜索用户"
            placeholder="搜索用户名称或登录邮箱…"
            value={q}
            onChange={(e) => {
              setQ(e.target.value);
              setPage(1);
            }}
          />
        </div>
        <span className="subtle">配置变更将在节点下一轮同步生效</span>
      </div>
      <ErrorBox value={error} />
      {loading && !data.items.length ? (
        <p className="loading">正在读取用户…</p>
      ) : !data.items.length ? (
        <Empty
          title="还没有匹配的用户"
          text="为用户分配节点，并配置流量配额、有效期和访问限制。"
          action={
            <button className="button primary" onClick={create}>
              创建用户
            </button>
          }
        />
      ) : (
        <div className="table-scroll">
          <table>
            <thead>
              <tr>
                <th>用户</th>
                <th>状态</th>
                <th>流量配额</th>
                <th>限制</th>
                <th>可用节点 / 到期时间</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              {data.items.map((user) => {
                const used = user.upload + user.download;
                return (
                  <tr key={user.id}>
                    <td>
                      <div className="entity">
                        <span className="user-avatar">{user.name[0]}</span>
                        <div>
                          <strong>{user.name}</strong>
                          <small>
                            {user.portal_email || `用户 #${user.id}`}
                          </small>
                        </div>
                      </div>
                    </td>
                    <td>
                      <button
                        className={`status-toggle ${user.enabled ? "on" : ""}`}
                        onClick={() => status("users", user.id, !user.enabled)}
                      >
                        <i />
                        {user.enabled ? "已启用" : "已停用"}
                      </button>
                      {user.access_state !== "available" && (
                        <small className="undertext danger-text">
                          {accessLabels[user.access_state] || user.access_state}
                        </small>
                      )}
                    </td>
                    <td>
                      <strong className="table-number">{bytes(used)}</strong>
                      <small className="undertext">
                        {user.quota ? `/ ${bytes(user.quota)}` : "无限制"}
                      </small>
                      {user.quota > 0 && (
                        <progress
                          value={used}
                          max={user.quota}
                          aria-label={`${user.name}流量使用比例`}
                        />
                      )}
                    </td>
                    <td>
                      <span>
                        {user.speed_limit
                          ? `${user.speed_limit} Mbps`
                          : "不限速"}
                      </span>
                      <small className="undertext">
                        {user.ip_limit
                          ? `最多 ${user.ip_limit} 个来源 IP`
                          : "不限制来源 IP 数"}
                      </small>
                    </td>
                    <td>
                      <span className="node-tags">
                        {user.node_ids.length
                          ? user.node_ids
                              .map(
                                (id) =>
                                  nodes.find((n) => n.id === id)?.name ||
                                  `#${id}`,
                              )
                              .join("、")
                          : "未分配节点"}
                      </span>
                      <small className="undertext">
                        {user.expires_at ? date(user.expires_at) : "长期有效"}
                      </small>
                    </td>
                    <td>
                      <div className="row-actions">
                        <button onClick={() => edit(user)}>编辑</button>
                        <button onClick={() => account(user)}>门户账户</button>
                        <button onClick={() => connect(user)}>
                          客户端配置
                        </button>
                        <button onClick={() => subscribe(user)}>
                          订阅管理
                        </button>
                        <details>
                          <summary aria-label={`${user.name}更多操作`}>
                            ···
                          </summary>
                          <div className="dropdown">
                            <button
                              onClick={() =>
                                action(
                                  "users",
                                  user.id,
                                  "/reset-traffic",
                                  "重置用户流量",
                                  "重置当前配额计数，保留历史每日流量。已耗尽配额的用户可在下一轮同步后恢复使用。",
                                )
                              }
                            >
                              重置流量
                            </button>
                            <button
                              onClick={() =>
                                action(
                                  "users",
                                  user.id,
                                  "/rotate-credentials",
                                  "重置用户凭据",
                                  "将生成新的 UUID 和密码。旧凭据不再接受新连接，请重新导出客户端配置。",
                                )
                              }
                            >
                              重置凭据
                            </button>
                            <button
                              className="danger-text"
                              onClick={() =>
                                action(
                                  "users",
                                  user.id,
                                  "",
                                  "删除用户",
                                  "停止该用户后续准入并保留历史计量。已建立连接由节点生命周期处理。",
                                )
                              }
                            >
                              删除用户
                            </button>
                          </div>
                        </details>
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
      <Pagination total={data.total} page={page} setPage={setPage} />
    </section>
  );
}

function NodeForm({
  node,
  onClose,
  saved,
}: {
  node: Node | null;
  onClose: () => void;
  saved: () => void;
}) {
  const [form, setForm] = useState({
    certificate_id: node?.certificate_id || 0,
    name: node?.name || "",
    address: node?.address || "",
    protocol: node?.protocol || "vmess",
    enabled: node?.enabled ?? true,
    speed_limit: node?.speed_limit || 0,
    traffic_limit: node ? node.traffic_limit / GiB : 0,
    traffic_rate: node?.traffic_rate || 1,
    traffic_reset_day: node?.traffic_reset_day || 0,
    allowed_ips: node?.allowed_ips?.join("\n") || "",
  });
  const [settings, setSettings] = useState<Settings>(
    node?.settings || {
      port: 10086,
      public_port: 0,
      transport: "tcp",
      security: "none",
      server_name: "",
      path: "",
      service_name: "",
      method: "2022-blake3-aes-128-gcm",
      server_key: "",
      udp: true,
    },
  );
  const [certificates, setCertificates] = useState<Certificate[]>([]);
  useEffect(() => {
    void api<{ items: Certificate[] }>("/certificates")
      .then((v) => setCertificates(v.items))
      .catch((e) => setError(message(e)));
  }, []);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const change = (key: keyof Settings, value: unknown) =>
    setSettings((s) => ({ ...s, [key]: value }));
  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await api(`/nodes${node ? `/${node.id}` : ""}`, node ? "PUT" : "POST", {
        ...form,
        certificate_id:
          form.protocol === "trojan" || settings.security === "tls"
            ? form.certificate_id
            : 0,
        traffic_limit: Math.round(form.traffic_limit * GiB),
        allowed_ips: form.allowed_ips
          .split(/[\n,]/)
          .map((s) => s.trim())
          .filter(Boolean),
        settings: {
          ...settings,
          reality: settings.reality
            ? {
                ...settings.reality,
                server_names: settings.reality.server_names
                  .map((v) => v.trim())
                  .filter(Boolean),
                short_ids: settings.reality.short_ids
                  .map((v) => v.trim())
                  .filter(Boolean),
              }
            : undefined,
          transport: form.protocol === "ss2022" ? "tcp" : settings.transport,
          security:
            form.protocol === "trojan"
              ? "tls"
              : form.protocol === "ss2022"
                ? "none"
                : settings.security,
        },
      });
      saved();
    } catch (e) {
      setError(message(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <Modal
      title={node ? `编辑节点 · ${node.name}` : "新建节点"}
      onClose={onClose}
      wide
    >
      <form onSubmit={submit}>
        <div className="modal-body">
          <ErrorBox value={error} />
          <div className="form-section">
            <h3>基本信息</h3>
            <div className="form-grid">
              <Field label="节点名称">
                <input
                  value={form.name}
                  onChange={(e) => setForm({ ...form, name: e.target.value })}
                  required
                  placeholder="例如：香港 · 01"
                  maxLength={100}
                  autoFocus
                />
              </Field>
              <Field
                label="连接地址"
                hint="客户端可访问的域名或 IP，不包含协议和端口"
              >
                <input
                  value={form.address}
                  onChange={(e) =>
                    setForm({ ...form, address: e.target.value })
                  }
                  required
                  placeholder="node.example.com"
                />
              </Field>
              <Field label="协议">
                <select
                  value={form.protocol}
                  onChange={(e) =>
                    (() => {
                      const protocol = e.target.value;
                      setForm({ ...form, protocol });
                      setSettings((s) => ({
                        ...s,
                        flow: protocol === "vless" ? "xtls-rprx-vision" : "",
                        transport:
                          protocol === "vless" || protocol === "ss2022"
                            ? "tcp"
                            : s.transport,
                        security:
                          protocol === "vless"
                            ? "reality"
                            : protocol === "trojan"
                              ? "tls"
                              : "none",
                        reality: undefined,
                        vless_encryption: false,
                        vless_private_key: "",
                      }));
                    })()
                  }
                >
                  <option value="vless">VLESS</option>
                  <option value="vmess">VMess</option>
                  <option value="trojan">Trojan</option>
                  <option value="ss2022">Shadowsocks2022</option>
                </select>
              </Field>
              <Field label="状态">
                <select
                  value={form.enabled ? "on" : "off"}
                  onChange={(e) =>
                    setForm({ ...form, enabled: e.target.value === "on" })
                  }
                >
                  <option value="on">启用</option>
                  <option value="off">停用</option>
                </select>
              </Field>
              <Field label="实际监听端口">
                <input
                  type="number"
                  min="1"
                  max="65535"
                  required
                  value={settings.port}
                  onChange={(e) => change("port", +e.target.value)}
                />
              </Field>
              <Field
                label="对外端口"
                hint="0 表示与实际监听端口相同；端口转发需自行配置"
              >
                <input
                  type="number"
                  min="0"
                  max="65535"
                  value={settings.public_port}
                  onChange={(e) => change("public_port", +e.target.value)}
                />
              </Field>
            </div>
          </div>
          <div className="form-section">
            <h3>传输与安全</h3>
            <NodeProtocolFields
              protocol={form.protocol}
              settings={settings}
              change={change}
            />
          </div>
          {(form.protocol === "trojan" || settings.security === "tls") && (
            <div className="form-section">
              <h3>TLS 证书</h3>
              <Field
                label="证书来源"
                hint="未绑定时沿用节点本地文件；自动拉取托管证书，DNS 模式由面板续期。域名必须覆盖 TLS SNI / 连接域名。"
              >
                <select
                  value={form.certificate_id}
                  onChange={(e) =>
                    setForm({ ...form, certificate_id: +e.target.value })
                  }
                >
                  <option value={0}>节点本地证书（默认）</option>
                  {certificates.map((cert) => (
                    <option key={cert.id} value={cert.id}>
                      {cert.name} · {cert.domains.join(", ")}
                      {cert.revision ? "" : " · 等待签发"}
                    </option>
                  ))}
                </select>
              </Field>
            </div>
          )}
          <div className="form-section">
            <h3>流量与访问限制</h3>
            <div className="form-grid">
              <Field label="节点流量配额 / GiB" hint="0 表示不限制">
                <input
                  type="number"
                  min="0"
                  step="0.01"
                  value={form.traffic_limit}
                  onChange={(e) =>
                    setForm({ ...form, traffic_limit: +e.target.value })
                  }
                />
              </Field>
              <Field label="节点限速 / Mbps" hint="0 表示不限制">
                <input
                  type="number"
                  min="0"
                  step="0.1"
                  value={form.speed_limit}
                  onChange={(e) =>
                    setForm({ ...form, speed_limit: +e.target.value })
                  }
                />
              </Field>
              <Field
                label="节点每月流量重置日"
                hint="0 关闭；1–31，每月 UTC 00:00 重置，月底不足该日时使用最后一天"
              >
                <input
                  type="number"
                  min="0"
                  max="31"
                  required
                  value={form.traffic_reset_day}
                  onChange={(e) =>
                    setForm({
                      ...form,
                      traffic_reset_day: Number(e.target.value),
                    })
                  }
                />
              </Field>
              <Field label="流量倍率" hint="影响用户配额计费，节点记录原始字节">
                <input
                  type="number"
                  min="0.001"
                  max="100"
                  step="0.001"
                  value={form.traffic_rate}
                  onChange={(e) =>
                    setForm({ ...form, traffic_rate: +e.target.value })
                  }
                />
              </Field>
            </div>
            <Field
              label="节点来源 IP 白名单"
              hint="限制连接面板 API 的节点出口 IP；每行一个 IP 或 CIDR，留空不限制"
            >
              <textarea
                rows={3}
                value={form.allowed_ips}
                onChange={(e) =>
                  setForm({ ...form, allowed_ips: e.target.value })
                }
                placeholder="203.0.113.10&#10;2001:db8::/64"
              />
            </Field>
          </div>
        </div>
        <div className="modal-actions">
          <button type="button" className="button" onClick={onClose}>
            取消
          </button>
          <button className="button primary" disabled={busy}>
            {busy ? "保存中…" : "保存节点"}
          </button>
        </div>
      </form>
    </Modal>
  );
}

function UserForm({
  user,
  nodes,
  onClose,
  saved,
}: {
  user: User | null;
  nodes: Node[];
  onClose: () => void;
  saved: () => void;
}) {
  const local = (value: string | null | undefined) => {
    if (!value) return "";
    const d = new Date(value);
    return new Date(d.getTime() - d.getTimezoneOffset() * 60000)
      .toISOString()
      .slice(0, 16);
  };
  const [form, setForm] = useState({
    name: user?.name || "",
    enabled: user?.enabled ?? true,
    quota: user ? user.quota / GiB : 0,
    speed_limit: user?.speed_limit || 0,
    ip_limit: user?.ip_limit || 0,
    expires_at: local(user?.expires_at),
    node_ids: user?.node_ids || [],
  });
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await api(`/users${user ? `/${user.id}` : ""}`, user ? "PUT" : "POST", {
        ...form,
        quota: Math.round(form.quota * GiB),
        expires_at: form.expires_at
          ? new Date(form.expires_at).toISOString()
          : null,
      });
      saved();
    } catch (e) {
      setError(message(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <Modal
      title={user ? `编辑用户 · ${user.name}` : "新建用户"}
      onClose={onClose}
      wide
    >
      <form onSubmit={submit}>
        <div className="modal-body">
          <ErrorBox value={error} />
          <div className="form-grid">
            <Field label="用户名称">
              <input
                value={form.name}
                onChange={(e) => setForm({ ...form, name: e.target.value })}
                required
                autoFocus
                placeholder="例如：开发组 · Alex"
                maxLength={100}
              />
            </Field>
            <Field label="状态">
              <select
                value={form.enabled ? "on" : "off"}
                onChange={(e) =>
                  setForm({ ...form, enabled: e.target.value === "on" })
                }
              >
                <option value="on">启用</option>
                <option value="off">停用</option>
              </select>
            </Field>
            <Field label="流量配额 / GiB" hint="0 表示无限制">
              <input
                type="number"
                min="0"
                step="0.01"
                value={form.quota}
                onChange={(e) => setForm({ ...form, quota: +e.target.value })}
              />
            </Field>
            <Field label="限速 / Mbps" hint="0 表示不限速">
              <input
                type="number"
                min="0"
                step="0.1"
                value={form.speed_limit}
                onChange={(e) =>
                  setForm({ ...form, speed_limit: +e.target.value })
                }
              />
            </Field>
            <Field
              label="来源 IP 数上限"
              hint="0 表示不限制；由节点执行，非物理设备数量"
            >
              <input
                type="number"
                min="0"
                max="10000"
                value={form.ip_limit}
                onChange={(e) =>
                  setForm({ ...form, ip_limit: +e.target.value })
                }
              />
            </Field>
            <Field label="到期时间" hint="按当前浏览器时区填写；留空为长期有效">
              <input
                type="datetime-local"
                value={form.expires_at}
                onChange={(e) =>
                  setForm({ ...form, expires_at: e.target.value })
                }
              />
            </Field>
          </div>
          <div className="form-section">
            <h3>
              分配节点 <small>{form.node_ids.length} 个已选</small>
            </h3>
            {nodes.length ? (
              <div className="node-checks">
                {nodes.map((node) => (
                  <label key={node.id}>
                    <input
                      type="checkbox"
                      checked={form.node_ids.includes(node.id)}
                      onChange={(e) =>
                        setForm({
                          ...form,
                          node_ids: e.target.checked
                            ? [...form.node_ids, node.id]
                            : form.node_ids.filter((id) => id !== node.id),
                        })
                      }
                    />
                    <span>
                      <strong>{node.name}</strong>
                      <small>
                        {protocols[node.protocol]} · {node.address}
                      </small>
                    </span>
                    {!node.enabled && <Badge>已停用</Badge>}
                  </label>
                ))}
              </div>
            ) : (
              <p className="notice">
                尚无节点，可先保存用户，创建节点后再分配访问权限。
              </p>
            )}
          </div>
          <p className="notice">
            UUID 与协议凭据自动生成。保存后可在用户列表查看、复制客户端配置。
          </p>
        </div>
        <div className="modal-actions">
          <button type="button" className="button" onClick={onClose}>
            取消
          </button>
          <button className="button primary" disabled={busy}>
            {busy ? "保存中…" : "保存用户"}
          </button>
        </div>
      </form>
    </Modal>
  );
}

function OnlinePage({ revision, nodes }: { revision: number; nodes: Node[] }) {
  const [page, setPage] = useState(1);
  const [node, setNode] = useState("");
  const { data, error } = usePage<Online>(
    `/online?page=${page}&node_id=${node}`,
    revision,
  );
  return (
    <section className="card">
      <div className="table-tools">
        <select
          aria-label="筛选在线节点"
          value={node}
          onChange={(e) => {
            setNode(e.target.value);
            setPage(1);
          }}
        >
          <option value="">全部节点</option>
          {nodes.map((n) => (
            <option key={n.id} value={n.id}>
              {n.name}
            </option>
          ))}
        </select>
        <span className="subtle">保留近 3 分钟上报 · 不代表实时连接数</span>
      </div>
      <ErrorBox value={error} />
      {data.items.length ? (
        <div className="table-scroll">
          <table>
            <thead>
              <tr>
                <th>来源 IP</th>
                <th>用户</th>
                <th>节点</th>
                <th>最近上报</th>
              </tr>
            </thead>
            <tbody>
              {data.items.map((row) => (
                <tr key={`${row.node_id}/${row.user_id}/${row.ip}`}>
                  <td>
                    <code>{row.ip}</code>
                  </td>
                  <td>用户 #{row.user_id}</td>
                  <td>
                    {nodes.find((n) => n.id === row.node_id)?.name ||
                      `节点 #${row.node_id}`}
                  </td>
                  <td>{date(row.last_seen_at)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        <Empty
          title="暂无近期在线 IP"
          text="节点收到用户连接并上报后，将在此显示来源 IP。"
        />
      )}
      <Pagination total={data.total} page={page} setPage={setPage} />
    </section>
  );
}
const actionLabels: Record<string, string> = {
  "activity.settings": "修改用户日志与日报设置",
  "node.billing_policy": "修改节点时段计费策略",
  "commerce.gift_generate": "批量生成充值码",
  "commerce.gift_disable": "停用充值码",
  "commerce.gift_disable_batch": "停用整批充值码",
  "commerce.gift_redeem": "兑换充值码至余额",
  "payment.retry_delivery": "核对原收款并重试交付",
  "admin.mfa_enable": "启用管理员双重认证",
  "admin.mfa_disable": "关闭管理员双重认证",
  "admin.mfa_recovery": "重新生成管理员恢复码",
  "admin.mfa_reset_cli": "命令行重置管理员双重认证",
  "node.traffic_cycle": "自动重置节点流量周期",
  "operations.settings": "修改运营通知设置",
  "registration.policy": "修改注册防刷设置",
  "telegram.group_save": "保存 Telegram 群规则",
  "telegram.check": "检查 Telegram 接入",
  "telegram.register": "注册 Telegram 回调",
  "telegram.delete": "停用 Telegram 回调",
  "notification.broadcast": "创建消息公告",
  "notification.retry": "重试通知发送",
  "ticket.reply": "回复用户工单",
  "ticket.close": "关闭用户工单",
  "ticket.reopen": "重新打开工单",
  "help.save": "保存帮助文章",
  "client_guide.save": "保存客户端指引",
  "maintenance.save": "保存维护公告",
  "user.mfa_reset": "重置用户双重认证",
  "user.subscription_create": "创建用户订阅",
  "user.subscription_rotate": "重置订阅链接",
  "user.subscription_reset": "重置订阅与连接凭据",
  "user.subscription_status": "修改订阅状态",
  "detection.retention": "修改审计清理策略",
  "detection.save": "保存访问规则",
  "detection.delete": "删除访问规则",
  "detection.cleanup": "清理命中日志",
  "portal.site_update": "更新站点设置",
  "user.portal_account": "管理门户账户",
  "admin.login": "管理员登录",
  "admin.password": "修改管理员密码",
  "node.create": "创建节点",
  "certificate.create": "创建证书",
  "certificate.update": "更新证书",
  "certificate.delete": "删除证书",
  "certificate.check": "检查证书续期",
  "node.update": "更新节点",
  "node.delete": "删除节点",
  "node.status": "切换节点状态",
  "node.rotate_key": "轮换节点密钥",
  "node.reset_traffic": "重置节点流量",
  "user.create": "创建用户",
  "user.update": "更新用户",
  "user.delete": "删除用户",
  "user.status": "切换用户状态",
  "user.reset_traffic": "重置用户流量",
  "user.rotate_credentials": "重置用户凭据",
};
function Audits({ revision }: { revision: number }) {
  const [page, setPage] = useState(1);
  const { data, error } = usePage<Audit>(`/audits?page=${page}`, revision);
  return (
    <section className="card">
      <div className="table-tools">
        <strong>关键操作记录</strong>
        <span className="subtle">不记录密钥、密码和配置正文</span>
      </div>
      <ErrorBox value={error} />
      {data.items.length ? (
        <div className="table-scroll">
          <table>
            <thead>
              <tr>
                <th>操作</th>
                <th>资源</th>
                <th>操作者</th>
                <th>来源 IP</th>
                <th>时间</th>
              </tr>
            </thead>
            <tbody>
              {data.items.map((row) => (
                <tr key={row.id}>
                  <td>
                    <strong>{actionLabels[row.action] || row.action}</strong>
                  </td>
                  <td>
                    <Badge>#{row.resource}</Badge>
                  </td>
                  <td>管理员 #{row.admin_id}</td>
                  <td>
                    <code>{row.ip}</code>
                  </td>
                  <td>{date(row.created_at)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        <Empty
          title="暂无操作记录"
          text="创建、更新、重置和删除等操作将在这里保留记录。"
        />
      )}
      <Pagination total={data.total} page={page} setPage={setPage} />
    </section>
  );
}
function SettingsPage({
  onLogout,
  notify,
}: {
  onLogout: () => void;
  notify: (message: string) => void;
}) {
  const [current, setCurrent] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  async function save(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await api("/password", "POST", { current, password });
      notify("密码已更新，请重新登录");
      onLogout();
    } catch (e) {
      setError(message(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="settings-grid">
      <SiteSettings notify={notify} />
      <AdminSecurity notify={notify} />
      <section className="card">
        <div className="card-heading">
          <div>
            <h2>修改登录密码</h2>
            <p>修改后，所有已登录会话将失效。</p>
          </div>
          <Icon name="shield" />
        </div>
        <form className="settings-form" onSubmit={save}>
          <ErrorBox value={error} />
          <Field label="当前密码">
            <input
              type="password"
              required
              autoComplete="current-password"
              value={current}
              onChange={(e) => setCurrent(e.target.value)}
            />
          </Field>
          <Field label="新密码" hint="12–72 字节，建议使用独立的长密码">
            <input
              type="password"
              required
              minLength={12}
              maxLength={72}
              autoComplete="new-password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
            />
          </Field>
          <button className="button primary" disabled={busy}>
            {busy ? "更新中…" : "更新密码"}
          </button>
        </form>
      </section>
      <section className="card deployment-notes">
        <h2>接入说明</h2>
        <p>节点使用独立接入密钥，轮换密钥后需同步更新节点配置。</p>
        <p>
          用户的来源 IP 数限制由节点执行；跨节点共享上限需要在 XrayR 配置 Redis
          全局限制。
        </p>
        <p>
          普通 TLS 可在证书管理中托管并绑定节点，也可继续使用节点本地文件。DNS
          模式由面板自动续期，上传模式需自行更新。
        </p>
        <div className="support-protocols">
          <span>当前版本 · 0.1.0</span>
          <div>
            <Badge tone="green">VLESS / REALITY</Badge>
            <Badge tone="blue">VMess</Badge>
            <Badge tone="purple">Trojan</Badge>
            <Badge>SS2022</Badge>
          </div>
        </div>
      </section>
    </div>
  );
}

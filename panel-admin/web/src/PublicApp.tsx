import { Turnstile } from "./Turnstile";
import { TelegramLogin } from "./TelegramLogin";
import { UserActivity } from "./UserActivity";
import { NotificationCenter } from "./NotificationCenter";
import { AccountSafety } from "./AccountSafety";
import { HelpCenter } from "./HelpCenter";
import { SupportTickets } from "./SupportTickets";
import { PortalStatus } from "./PortalStatus";
import {
  EmailCode,
  EmailSettings,
  ForgotPassword,
  useCapabilities,
  type Proof,
} from "./AccountEmail";
import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import {
  PublicPlans,
  ServiceSummary,
  Shop,
  MyOrders,
  MyWallet,
} from "./CommercePortal";
import { Field } from "./FormField";
import { SubscriptionPanel } from "./Subscription";
import {
  publicSite,
  setUserSession,
  userApi,
  type PortalProfile,
  type PublicSite,
  type UserSession,
} from "./portal-api";
import "./portal.css";

const protocols: Record<string, string> = {
  vless: "VLESS",
  vmess: "VMess",
  trojan: "Trojan",
  ss2022: "SS2022",
};
const access: Record<string, string> = {
  available: "服务可用",
  disabled: "待开通 / 已停用",
  expired: "服务已到期",
  quota_exhausted: "流量已用尽",
  deleted: "账户已删除",
};
function bytes(n: number) {
  if (!n) return "0 B";
  const i = Math.min(5, Math.floor(Math.log(n) / Math.log(1024)));
  return `${(n / 1024 ** i).toFixed(i ? 2 : 0)} ${["B", "KiB", "MiB", "GiB", "TiB", "PiB"][i]}`;
}
function date(n: string | null) {
  return n
    ? new Date(n).toLocaleString("zh-CN", { hour12: false })
    : "长期有效";
}
function ErrorBox({ message }: { message: string }) {
  return message ? (
    <div className="error-box" role="alert">
      {message}
    </div>
  ) : null;
}
function Mark({ site }: { site: PublicSite }) {
  return (
    <a href="/" className="wordmark">
      <span className="brand-symbol">p</span>
      <span>{site.name}</span>
    </a>
  );
}
function Glyph({ kind }: { kind: string }) {
  const paths: Record<string, ReactNode> = {
    notification: (
      <path d="M18 8a6 6 0 0 0-12 0c0 7-3 7-3 9h18c0-2-3-2-3-9ZM10 21h4" />
    ),
    support: (
      <>
        <path d="M5 4h14v13H9l-4 4V4ZM8 8h8M8 12h6" />
      </>
    ),
    book: (
      <>
        <path d="M12 5C9 3 5 3 3 4v15c3-1 6-1 9 1 3-2 6-2 9-1V4c-3-1-6-1-9 1ZM12 5v15" />
      </>
    ),
    status: (
      <>
        <path d="M3 12h4l3-8 4 16 3-8h4" />
      </>
    ),
    cart: (
      <>
        <path d="M3 3h2l2 12h12l2-8H6" />
        <circle cx="9" cy="20" r="1" />
        <circle cx="18" cy="20" r="1" />
      </>
    ),
    receipt: (
      <>
        <path d="M6 3h12v18l-3-2-3 2-3-2-3 2ZM9 7h6M9 11h6M9 15h3" />
      </>
    ),
    wallet: (
      <>
        <rect x="3" y="6" width="18" height="14" rx="2" />
        <path d="M3 9V5a2 2 0 0 1 2-2h12v3M16 11h5v5h-5z" />
      </>
    ),
    usage: (
      <>
        <path d="M4 19h16M7 15V9m5 6V5m5 10v-7" />
        <circle cx="17" cy="4" r="1" />
      </>
    ),
    nodes: (
      <>
        <rect x="3" y="3" width="18" height="7" rx="2" />
        <rect x="3" y="14" width="18" height="7" rx="2" />
        <path d="M7 6.5h.01M7 17.5h.01M12 6.5h6M12 17.5h6" />
      </>
    ),
    security: (
      <>
        <path d="m12 3 8 3v6c0 5-8 9-8 9s-8-4-8-9V6Z" />
        <path d="m8 12 3 3 5-6" />
      </>
    ),
    link: (
      <>
        <path d="m9 15 6-6M7 17l-1 1a4 4 0 0 1-5-5l4-4a4 4 0 0 1 5 0M17 7l1-1a4 4 0 0 1 5 5l-4 4a4 4 0 0 1-5 0" />
      </>
    ),
  };
  return (
    <svg
      width="24"
      height="24"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.7"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      {paths[kind] || paths.usage}
    </svg>
  );
}
function Footer({ site }: { site: PublicSite }) {
  return (
    <footer className="public-footer">
      <Mark site={site} />
      <span>{site.tagline}</span>
      <nav aria-label="页脚导航">
        <a href="/guide">使用指南</a>
        {site.support_url && (
          <a href={site.support_url} target="_blank" rel="noopener noreferrer">
            联系支持
          </a>
        )}
        <a href="/admin">管理员入口</a>
      </nav>
    </footer>
  );
}
function PublicHeader({ site }: { site: PublicSite }) {
  return (
    <header className="public-header">
      <Mark site={site} />
      <nav aria-label="官网导航">
        <a href="/#features">服务介绍</a>
        <a href="/plans">套餐价格</a>
        <a href="/guide">使用指南</a>
        <a className="button" href="/login">
          用户登录
        </a>
        <a className="button primary" href="/register">
          注册账户
        </a>
      </nav>
    </header>
  );
}
function Guide() {
  return <HelpCenter />;
}

function Home({ site }: { site: PublicSite }) {
  return (
    <>
      <section className="public-hero">
        <div>
          <span className="eyebrow">YOUR CONNECTION, IN VIEW</span>
          <h1>
            一个账户，
            <br />
            <span>管理你的连接。</span>
          </h1>
          <p>{site.description}</p>
          <div className="hero-actions">
            <a className="button primary" href="/login">
              进入用户中心 <span aria-hidden="true">↗</span>
            </a>
            <a className="button" href="/register">
              创建账户
            </a>
          </div>
          <div className="protocol-pills">
            {["VLESS / REALITY", "VMess", "Trojan", "SS2022"].map((p) => (
              <span key={p}>{p}</span>
            ))}
          </div>
        </div>
        <div className="hero-console" aria-label="用户中心功能介绍">
          <div className="console-top">
            <span className="console-dots">
              <i />
              <i />
              <i />
            </span>
            <span>YOUR PERSONAL SPACE</span>
          </div>
          <div className="console-heading">
            <span className="hero-avatar">p</span>
            <div>
              <h2>连接工作台</h2>
              <p>登录后查看属于你的服务</p>
            </div>
            <span className="badge blue">用户中心</span>
          </div>
          <div className="console-items">
            {[
              ["usage", "使用情况", "剩余流量 · 已用流量 · 到期时间"],
              ["nodes", "我的节点", "查看已开通和分配的可用节点"],
              ["link", "客户端订阅", "导入配置，持续更新"],
              ["security", "账户安全", "独立登录，管理自己的凭据"],
            ].map(([icon, title, text]) => (
              <div key={title}>
                <span className={`feature-icon ${icon}`}>
                  <Glyph kind={icon} />
                </span>
                <div>
                  <strong>{title}</strong>
                  <p>{text}</p>
                </div>
                <span aria-hidden="true">↗</span>
              </div>
            ))}
          </div>
          <p className="console-bottom">ACCOUNT · SUBSCRIPTION · CONNECTION</p>
        </div>
      </section>
      <section id="features" className="public-features">
        <div className="section-heading">
          <span className="eyebrow">SIMPLE BY DESIGN</span>
          <h2>需要的信息，都在眼前。</h2>
          <p>{site.tagline}</p>
        </div>
        <div className="feature-grid">
          {[
            [
              "usage",
              "用量清晰可见",
              "查看上传、下载、剩余额度和近期流量，及时了解服务状态。",
            ],
            [
              "link",
              "订阅集中管理",
              "按客户端选择格式，复制链接；需要时重置连接凭据。",
            ],
            [
              "security",
              "账户由你掌握",
              "在用户中心管理登录密码与个人订阅，查看自己的登录记录。",
            ],
          ].map(([icon, title, text]) => (
            <article className="card" key={title}>
              <span className={`feature-icon ${icon}`}>
                <Glyph kind={icon} />
              </span>
              <h3>{title}</h3>
              <p>{text}</p>
            </article>
          ))}
        </div>
      </section>
      {site.announcement && (
        <section className="public-announcement card">
          <span className="eyebrow">ANNOUNCEMENT</span>
          <h2>站点公告</h2>
          <p className="plain-text">{site.announcement}</p>
        </section>
      )}
      <section className="public-start">
        <div>
          <h2>准备好开始了吗？</h2>
          <p>
            {site.registration_enabled
              ? "创建账户，登录后选购套餐并管理节点订阅。"
              : "已有账户可直接登录；暂未开放注册时，请联系管理员开通。"}
          </p>
        </div>
        <a
          href={site.registration_enabled ? "/register" : "/login"}
          className="button primary"
        >
          {site.registration_enabled ? "注册账户" : "用户登录"}
          <span aria-hidden="true">↗</span>
        </a>
      </section>
    </>
  );
}
function Auth({ site, register }: { site: PublicSite; register: boolean }) {
  const caps = useCapabilities();
  const [captchaToken, setCaptchaToken] = useState(""),
    [captchaRev, setCaptchaRev] = useState(0);
  const directCaptcha =
    register && caps.data?.captcha?.enabled && !caps.data?.mail_enabled;
  const [proof, setProof] = useState<Proof>({ challenge_id: "", code: "" });
  const [name, setName] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [confirmation, setConfirmation] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [created, setCreated] = useState(false);
  const [mfa, setMFA] = useState(false),
    [factor, setFactor] = useState("");
  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      if (register) {
        await userApi("/register", "POST", {
          name,
          email,
          captcha_token: captchaToken,
          ...proof,
          password,
          password_confirmation: confirmation,
        });
        setPassword("");
        setConfirmation("");
        setCreated(true);
      } else {
        const result = await userApi<UserSession & { mfa_required?: boolean }>(
          "/login",
          "POST",
          { email, password, code: factor },
        );
        if (result.mfa_required) {
          setMFA(true);
          return;
        }
        window.location.assign("/user");
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : "账户操作失败");
    } finally {
      setBusy(false);
      if (directCaptcha) setCaptchaRev((x) => x + 1);
    }
  }
  return (
    <main className="login-page public-auth">
      <section className="login-brand">
        <Mark site={site} />
        <div>
          <span className="eyebrow">YOUR PERSONAL SPACE</span>
          <h1>
            你的账户。
            <br />
            你的连接。
          </h1>
          <p>{site.tagline}</p>
          <div className="login-decoration">
            <span />
            <span />
            <span />
            <span />
            <span />
          </div>
        </div>
        <a href="/">← 返回官网</a>
      </section>
      <section className="login-form-wrap">
        <div className="login-form">
          <span className="login-shield">
            <Glyph kind="security" />
          </span>
          <h2>
            {created ? "注册成功" : register ? "创建用户账户" : "用户登录"}
          </h2>
          <p>
            {register
              ? "注册后即可选购套餐，付款后按订单规则开通服务。"
              : "使用你的登录邮箱和密码进入用户中心。"}
          </p>
          <ErrorBox message={error || caps.error} />
          {created ? (
            <div role="status">
              <p>账户已创建，请登录选购套餐并查看服务状态。</p>
              <a className="button primary login-submit" href="/login">
                前往登录
              </a>
            </div>
          ) : register && !site.registration_enabled ? (
            <div className="notice">
              <p>当前暂未开放注册，请联系站点管理员。</p>
              {site.support_url && (
                <a className="button" href={site.support_url}>
                  联系支持
                </a>
              )}
              <a className="button" href="/login">
                已有账户，去登录
              </a>
            </div>
          ) : (
            <form onSubmit={submit}>
              {!register &&
                new URLSearchParams(location.search).get("password") ===
                  "changed" && (
                  <p className="notice" role="status">
                    密码已更新，请重新登录。
                  </p>
                )}
              {register && (
                <Field label="姓名">
                  <input
                    autoComplete="name"
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    required
                    maxLength={100}
                  />
                </Field>
              )}
              <Field label="登录邮箱">
                <input
                  type="email"
                  autoComplete="username"
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  required
                  maxLength={254}
                />
              </Field>
              <Field
                label="登录密码"
                hint={register ? "12–72 字节，建议使用独立的长密码" : undefined}
              >
                <input
                  type="password"
                  autoComplete={register ? "new-password" : "current-password"}
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  required
                  maxLength={72}
                />
              </Field>
              {register && (
                <Field label="确认密码">
                  <input
                    type="password"
                    autoComplete="new-password"
                    value={confirmation}
                    onChange={(e) => setConfirmation(e.target.value)}
                    required
                    maxLength={72}
                  />
                </Field>
              )}
              {!register && mfa && (
                <Field
                  label="登录动态验证码或恢复码"
                  hint="使用当前未用过的认证器验证码，或一条未使用的恢复码。"
                >
                  <input
                    required
                    autoComplete="one-time-code"
                    autoFocus
                    maxLength={40}
                    value={factor}
                    onChange={(e) => setFactor(e.target.value)}
                  />
                </Field>
              )}
              {directCaptcha &&
                (caps.data?.captcha?.available ? (
                  <Turnstile
                    siteKey={caps.data.captcha.site_key}
                    change={setCaptchaToken}
                    revision={captchaRev}
                  />
                ) : (
                  <p className="error-box">
                    注册验证暂时不可用，请联系管理员。
                  </p>
                ))}
              {register && caps.data?.registration_verification && (
                <EmailCode email={email} purpose="register" change={setProof} />
              )}
              {!register &&
                new URLSearchParams(location.search).get("email") ===
                  "changed" && (
                  <p className="notice">邮箱已更换，请使用新邮箱登录。</p>
                )}
              <button
                className="button primary login-submit"
                disabled={
                  busy ||
                  (register &&
                    (!caps.data ||
                      (caps.data.registration_verification &&
                        !proof.challenge_id)))
                }
              >
                {busy
                  ? "正在处理…"
                  : register
                    ? "创建用户账户"
                    : mfa
                      ? "验证并登录"
                      : "登录用户中心"}{" "}
                <span aria-hidden="true">↗</span>
              </button>
              <p className="auth-alternate">
                {register ? "已经有账户？" : "还没有账户？"}
                <a href={register ? "/login" : "/register"}>
                  {register ? "前往登录" : "注册账户"}
                </a>
              </p>
              {!register && (
                <p className="subtle">
                  忘记密码？<a href="/forgot-password">通过邮箱找回</a>。
                  <a href="/admin">管理员登录</a>
                </p>
              )}
            </form>
          )}
          {!register && caps.data?.telegram_login_enabled && <TelegramLogin />}
        </div>
      </section>
    </main>
  );
}
const portalRoutes = [
  ["overview", "账户概览", "usage"],
  ["shop", "购买套餐", "cart"],
  ["orders", "订单账单", "receipt"],
  ["wallet", "我的钱包", "wallet"],
  ["nodes", "我的节点", "nodes"],
  ["subscription", "我的订阅", "link"],
  ["activity", "审计规则与记录", "security"],
  ["security", "账户安全", "security"],
  ["notifications", "消息与 Telegram", "notification"],
  ["guide", "帮助中心", "book"],
  ["tickets", "我的工单", "support"],
  ["status", "服务状态与用量", "status"],
];
function UserPortal({ site }: { site: PublicSite }) {
  const [data, setData] = useState<PortalProfile | null>(null);
  const [error, setError] = useState("");
  const [route, setRoute] = useState(location.hash.slice(2) || "overview");
  const [revision, setRevision] = useState(0);
  const [toast, setToast] = useState("");
  const [unread, setUnread] = useState(0);
  const notify = (message: string) => {
    setToast(message);
    window.setTimeout(() => setToast(""), 4500);
  };
  useEffect(() => {
    let active = true;
    setUserSession(undefined, () => window.location.assign("/login"));
    userApi<UserSession>("/session")
      .then((session) => {
        setUserSession(session.csrf_token, () =>
          window.location.assign("/login"),
        );
        return userApi<PortalProfile>("/profile");
      })
      .then((value) => {
        if (active) {
          setData(value);
          userApi<{ unread: number }>("/notifications?page_size=1")
            .then((d) => {
              if (active) setUnread(d.unread);
            })
            .catch(() => {});
          setError("");
        }
      })
      .catch((e) => {
        if (active) setError(e.message);
      });
    return () => {
      active = false;
    };
  }, [revision]);
  useEffect(() => {
    const change = () => setRoute(location.hash.slice(2) || "overview");
    window.addEventListener("hashchange", change);
    return () => window.removeEventListener("hashchange", change);
  }, []);
  useEffect(() => {
    const timer = window.setInterval(() => setRevision((v) => v + 1), 30000);
    return () => window.clearInterval(timer);
  }, []);
  if (!data)
    return (
      <main className="boot">
        <span className="brand-symbol">p</span>
        {error ? (
          <>
            <ErrorBox message={error} />
            <button
              className="button"
              onClick={() => setRevision((v) => v + 1)}
            >
              重新加载
            </button>
            <a href="/login">前往登录</a>
          </>
        ) : (
          <p>正在加载用户中心…</p>
        )}
      </main>
    );
  const user = data.user,
    used = user.upload + user.download,
    remaining = user.quota ? Math.max(0, user.quota - used) : 0;
  return (
    <div className="shell user-portal">
      <aside className="sidebar">
        <Mark site={site} />
        <span className="nav-heading">我的工作台</span>
        <nav aria-label="用户中心导航">
          {portalRoutes.map(([key, title, icon]) => (
            <a
              className={route === key ? "active" : ""}
              aria-label={title}
              aria-current={route === key ? "page" : undefined}
              key={key}
              href={`#/` + key}
            >
              <Glyph kind={icon} />
              <span>{title}</span>
              {key === "notifications" && unread > 0 && (
                <b className="messaging-badge">
                  {unread > 99 ? "99+" : unread}
                </b>
              )}
              {route === key && <i />}
            </a>
          ))}
        </nav>
        <div className="sidebar-bottom">
          <a href="/">← 返回官网</a>
          <small>用户中心</small>
          {site.support_url && (
            <a
              href={site.support_url}
              target="_blank"
              rel="noopener noreferrer"
            >
              联系支持 ↗
            </a>
          )}
        </div>
      </aside>
      <div className="workspace">
        <header className="topbar">
          <div>
            <span>用户中心</span>
            <b>/</b>
            <strong>
              {portalRoutes.find(([key]) => key === route)?.[1] || "账户概览"}
            </strong>
          </div>
          <div className="topbar-actions">
            <span className="badge blue">用户</span>
            <span className="portal-email">{user.email}</span>
            <button
              className="button"
              onClick={async () => {
                try {
                  await userApi("/logout", "POST");
                  window.location.assign("/login");
                } catch (e) {
                  notify(e instanceof Error ? e.message : "退出失败");
                }
              }}
            >
              退出登录
            </button>
          </div>
        </header>
        <main className="main portal-content">
          <ErrorBox message={error} />
          {route === "shop" ? (
            <Shop notify={notify} changed={() => setRevision((v) => v + 1)} />
          ) : route === "orders" ? (
            <MyOrders
              notify={notify}
              changed={() => setRevision((v) => v + 1)}
            />
          ) : route === "wallet" ? (
            <MyWallet notify={notify} revision={revision} />
          ) : route === "nodes" ? (
            <PortalNodes />
          ) : route === "subscription" ? (
            <section className="card portal-subscription">
              <div className="card-heading">
                <div>
                  <h1>我的订阅</h1>
                  <p>选择客户端格式，管理属于你的订阅和连接凭据。</p>
                </div>
              </div>
              <SubscriptionPanel
                user={user}
                notify={notify}
                request={userApi}
                pathOverride="/subscription"
                userMode
              />
            </section>
          ) : route === "activity" ? (
            <UserActivity />
          ) : route === "security" ? (
            <div className="billing-stack">
              <AccountSafety
                name={user.name}
                notify={notify}
                changed={() => setRevision((v) => v + 1)}
              />
              <PortalSecurity notify={notify} email={user.email} />
            </div>
          ) : route === "notifications" ? (
            <NotificationCenter notify={notify} onUnread={setUnread} />
          ) : route === "tickets" ? (
            <SupportTickets notify={notify} />
          ) : route === "status" ? (
            <PortalStatus />
          ) : route === "guide" ? (
            <Guide />
          ) : (
            <>
              <div className="page-heading">
                <div>
                  <span className="eyebrow">MY ACCOUNT</span>
                  <h1>你好，{user.name}</h1>
                  <p>在这里查看你的服务状态与使用情况。</p>
                </div>
                <button
                  className="button"
                  onClick={() => setRevision((v) => v + 1)}
                >
                  刷新数据
                </button>
              </div>
              <ServiceSummary revision={revision} />
              {site.announcement && (
                <section className="card portal-notice">
                  <span className="badge blue">站点公告</span>
                  <p className="plain-text">{site.announcement}</p>
                </section>
              )}
              {user.access_state !== "available" && (
                <div className="notice" role="status">
                  {access[user.access_state] || user.access_state}
                  。你仍可查看账户信息；服务权限请联系管理员处理。
                </div>
              )}
              <div className="stats-grid">
                {[
                  [
                    "剩余流量",
                    !user.enabled
                      ? "待开通"
                      : user.quota
                        ? bytes(remaining)
                        : "不限量",
                    "当前服务额度",
                    "blue",
                  ],
                  [
                    "已用计费流量",
                    bytes(used),
                    `上传 ${bytes(user.upload)} · 下载 ${bytes(user.download)}`,
                    "purple",
                  ],
                  [
                    "服务到期",
                    !user.enabled ? "尚未开通" : date(user.expires_at),
                    access[user.access_state],
                    "green",
                  ],
                  [
                    "可用节点",
                    `${data.eligible_nodes}`,
                    "当前可使用的已分配节点",
                    "orange",
                  ],
                ].map(([title, value, note, tone]) => (
                  <section className={`stat-card ${tone}`} key={title}>
                    <span>{title}</span>
                    <strong className="portal-stat-value">{value}</strong>
                    <small>{note}</small>
                  </section>
                ))}
              </div>
              <div className="portal-overview-grid">
                <section className="card">
                  <div className="card-heading">
                    <div>
                      <h2>服务与限制</h2>
                      <p>权限变更会在节点同步后生效。</p>
                    </div>
                    <Glyph kind="security" />
                  </div>
                  <dl className="portal-limits">
                    <div>
                      <dt>账户状态</dt>
                      <dd>{access[user.access_state]}</dd>
                    </div>
                    <div>
                      <dt>总流量配额</dt>
                      <dd>
                        {!user.enabled
                          ? "待开通"
                          : user.quota
                            ? bytes(user.quota)
                            : "不限量"}
                      </dd>
                    </div>
                    <div>
                      <dt>速率上限</dt>
                      <dd>
                        {user.speed_limit
                          ? `${user.speed_limit} Mbps`
                          : "不限速"}
                      </dd>
                    </div>
                    <div>
                      <dt>来源 IP 上限</dt>
                      <dd>
                        {user.ip_limit ? `${user.ip_limit} 个` : "不限制"}
                      </dd>
                    </div>
                    <div>
                      <dt>登录邮箱</dt>
                      <dd>{user.email}</dd>
                    </div>
                  </dl>
                  {user.quota > 0 && (
                    <progress
                      value={Math.min(used, user.quota)}
                      max={user.quota}
                      aria-label="流量使用比例"
                    />
                  )}
                  <a href="#/subscription" className="button primary">
                    管理我的订阅 ↗
                  </a>
                </section>
                <section className="card">
                  <div className="card-heading">
                    <div>
                      <h2>最近七天原始流量</h2>
                      <p>按 UTC 日期统计；计费额度可能包含倍率。</p>
                    </div>
                    <Glyph kind="usage" />
                  </div>
                  {data.daily.length ? (
                    <div className="table-scroll">
                      <table>
                        <thead>
                          <tr>
                            <th>日期</th>
                            <th>上传</th>
                            <th>下载</th>
                          </tr>
                        </thead>
                        <tbody>
                          {data.daily.map((row) => (
                            <tr key={row.day}>
                              <td>{row.day}</td>
                              <td>{bytes(row.upload)}</td>
                              <td>{bytes(row.download)}</td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  ) : (
                    <div className="empty">
                      <Glyph kind="usage" />
                      <h3>暂无流量记录</h3>
                      <p>节点上报后，使用情况会显示在这里。</p>
                    </div>
                  )}
                </section>
              </div>
            </>
          )}
        </main>
        <footer className="page-footer">
          <span>{site.name} · 用户中心</span>
          <a href="/guide">使用帮助</a>
        </footer>
      </div>
      {toast && (
        <div role="status" className="toast">
          {toast}
        </div>
      )}
    </div>
  );
}
function PortalNodes() {
  const [rows, setRows] = useState<
    {
      id: number;
      name: string;
      protocol: string;
      transport: string;
      security: string;
    }[]
  >([]);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const [connection, setConnection] = useState<{
    name: string;
    value: string;
    node_id: number;
    hasLink: boolean;
    qr: boolean;
  } | null>(null);
  useEffect(() => {
    let active = true;
    userApi<{ items: typeof rows }>("/nodes")
      .then((d) => {
        if (active) setRows(d.items);
      })
      .catch((e) => {
        if (active) setError(e.message);
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, []);
  async function connect(id: number) {
    try {
      const data = await userApi<{
        items: {
          node_id: number;
          name: string;
          share_link?: string;
          config: unknown;
        }[];
      }>("/connections");
      const node = data.items.find((n) => n.node_id === id);
      if (!node) throw new Error("节点权限已变化，请刷新页面");
      setConnection({
        name: node.name,
        node_id: id,
        hasLink: !!node.share_link,
        qr: false,
        value: node.share_link || JSON.stringify(node.config, null, 2),
      });
    } catch (e) {
      setError(e instanceof Error ? e.message : "配置读取失败");
    }
  }
  return (
    <section className="card">
      <div className="card-heading">
        <div>
          <h1>我的节点</h1>
          <p>只展示当前服务权限内可用的节点。</p>
        </div>
        <a className="button primary" href="#/subscription">
          导入订阅
        </a>
      </div>
      <ErrorBox message={error} />
      {loading ? (
        <p className="loading">正在读取节点…</p>
      ) : !rows.length ? (
        <div className="empty">
          <Glyph kind="nodes" />
          <h2>暂时没有可用节点</h2>
          <p>请确认服务已开通、配额与有效期，并联系管理员分配节点。</p>
        </div>
      ) : (
        <div className="portal-node-grid">
          {rows.map((n) => (
            <article key={n.id} className="portal-node">
              <span className="feature-icon nodes">
                <Glyph kind="nodes" />
              </span>
              <h2>{n.name}</h2>
              <span className="badge blue">
                {protocols[n.protocol] || n.protocol}
              </span>
              <p>
                {n.transport.toUpperCase()} ·{" "}
                {n.security === "none"
                  ? "无传输 TLS"
                  : n.security.toUpperCase()}
              </p>
              <button className="button" onClick={() => void connect(n.id)}>
                查看连接配置
              </button>
            </article>
          ))}
        </div>
      )}
      {connection && (
        <section className="portal-connection" aria-label="节点连接配置">
          <h2>{connection.name}</h2>
          <p>连接配置包含你的凭据，请妥善保管。</p>
          <Field label="连接配置">
            <textarea
              className="code"
              readOnly
              rows={6}
              value={connection.value}
            />
          </Field>
          {connection.hasLink && (
            <>
              <button
                className="button"
                onClick={() =>
                  setConnection((c) => (c ? { ...c, qr: !c.qr } : c))
                }
              >
                {connection.qr ? "收起节点二维码" : "显示节点二维码"}
              </button>
              {connection.qr && (
                <img
                  className="services-qr"
                  width="240"
                  height="240"
                  src={`/api/user/connections/${connection.node_id}/qr`}
                  alt="本账户节点分享二维码"
                />
              )}
            </>
          )}
          <button className="button" onClick={() => setConnection(null)}>
            关闭配置
          </button>
        </section>
      )}
    </section>
  );
}
function PortalSecurity({
  notify,
  email,
}: {
  notify: (message: string) => void;
  email: string;
}) {
  const [current, setCurrent] = useState("");
  const [password, setPassword] = useState("");
  const [confirmation, setConfirmation] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [activity, setActivity] = useState<
    { id: number; action: string; ip: string; created_at: string }[]
  >([]);
  const [activityError, setActivityError] = useState("");
  useEffect(() => {
    let active = true;
    userApi<{ items: typeof activity }>("/activity")
      .then((d) => {
        if (active) setActivity(d.items);
      })
      .catch((e) => {
        if (active) setActivityError(e.message);
      });
    return () => {
      active = false;
    };
  }, []);
  async function save(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await userApi("/password", "POST", {
        current,
        password,
        password_confirmation: confirmation,
      });
      setCurrent("");
      setPassword("");
      setConfirmation("");
      window.location.assign("/login?password=changed");
    } catch (e) {
      setError(e instanceof Error ? e.message : "密码更新失败");
    } finally {
      setBusy(false);
    }
  }
  const actions: Record<string, string> = {
    "account.profile": "修改个人资料",
    "notification.preferences": "修改消息偏好",
    "telegram.bind_request": "申请绑定 Telegram",
    "telegram.bind": "绑定 Telegram",
    "telegram.unbind": "解绑 Telegram",
    "account.mfa_enable": "启用双重认证",
    "account.mfa_disable": "关闭双重认证",
    "account.mfa_recovery": "重新生成恢复码",
    "account.session_revoke": "退出登录会话",
    "account.sessions_others": "退出其他会话",
    "ticket.create": "提交工单",
    "ticket.reply": "回复工单",
    "ticket.close": "关闭工单",
    "ticket.reopen": "重新打开工单",
    "account.register": "注册账户",
    "account.login": "登录用户中心",
    "account.telegram_login": "通过 Telegram 登录",
    "telegram.login_enable": "开启 Telegram 登录",
    "telegram.login_disable": "关闭 Telegram 登录",
    "account.password": "修改登录密码",
    "account.email_verify": "验证登录邮箱",
    "account.email_change": "更换登录邮箱",
    "account.email_reset": "通过邮箱重置密码",
    "user.subscription_create": "创建订阅",
    "user.subscription_reset": "重置订阅与连接凭据",
    "user.subscription_status": "更改订阅状态",
  };
  return (
    <div className="portal-overview-grid">
      <EmailSettings email={email} notify={notify} />
      <section className="card">
        <div className="card-heading">
          <div>
            <h1>账户安全</h1>
            <p>{email}</p>
          </div>
          <Glyph kind="security" />
        </div>
        <form className="settings-form" onSubmit={save}>
          <ErrorBox message={error} />
          <p className="notice">
            网页登录密码与节点连接凭据分别管理。修改登录密码后，所有门户会话都需要重新登录。
          </p>
          <Field label="当前密码">
            <input
              type="password"
              required
              autoComplete="current-password"
              value={current}
              onChange={(e) => setCurrent(e.target.value)}
            />
          </Field>
          <Field label="新登录密码" hint="12–72 字节">
            <input
              type="password"
              required
              autoComplete="new-password"
              maxLength={72}
              value={password}
              onChange={(e) => setPassword(e.target.value)}
            />
          </Field>
          <Field label="确认新密码">
            <input
              type="password"
              required
              autoComplete="new-password"
              maxLength={72}
              value={confirmation}
              onChange={(e) => setConfirmation(e.target.value)}
            />
          </Field>
          <button className="button primary" disabled={busy}>
            {busy ? "正在更新…" : "更新登录密码"}
          </button>
        </form>
      </section>
      <section className="card">
        <div className="card-heading">
          <div>
            <h2>最近账户活动</h2>
            <p>只显示你自己的最近 20 条账户与订阅记录。</p>
          </div>
        </div>
        <ErrorBox message={activityError} />
        <div className="table-scroll">
          <table>
            <thead>
              <tr>
                <th>时间</th>
                <th>操作</th>
                <th>来源 IP</th>
              </tr>
            </thead>
            <tbody>
              {activity.map((row) => (
                <tr key={row.id}>
                  <td>{date(row.created_at)}</td>
                  <td>{actions[row.action] || "账户操作"}</td>
                  <td>{row.ip}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>
    </div>
  );
}
export default function PublicApp() {
  const [site, setSite] = useState<PublicSite | null>(null);
  const [error, setError] = useState("");
  const [revision, setRevision] = useState(0);
  useEffect(() => {
    let active = true;
    publicSite()
      .then((value) => {
        if (active) {
          setSite(value);
          setError("");
          document
            .querySelector('meta[name="description"]')
            ?.setAttribute("content", value.description);
          document.title = `${value.name} · ${location.pathname.startsWith("/user") ? "用户中心" : "连接与订阅"}`;
        }
      })
      .catch((e) => {
        if (active) setError(e.message);
      });
    return () => {
      active = false;
    };
  }, [revision]);
  if (!site)
    return (
      <main className="boot">
        <span className="brand-symbol">p</span>
        {error ? (
          <>
            <ErrorBox message={error} />
            <button
              className="button"
              onClick={() => setRevision((v) => v + 1)}
            >
              重试
            </button>
          </>
        ) : (
          <p>正在加载站点…</p>
        )}
      </main>
    );
  const path = location.pathname.replace(/\/$/, "") || "/";
  if (path === "/login" || path === "/register")
    return <Auth site={site} register={path === "/register"} />;
  if (path === "/user") return <UserPortal site={site} />;
  return (
    <div className="public-page">
      <PublicHeader site={site} />
      <main>
        {path === "/" ? (
          <>
            <Home site={site} />
            <PublicPlans compact />
          </>
        ) : path === "/plans" ? (
          <PublicPlans />
        ) : path === "/guide" ? (
          <Guide />
        ) : path === "/forgot-password" ? (
          <ForgotPassword />
        ) : (
          <section className="empty">
            <h1>页面不存在</h1>
            <a className="button primary" href="/">
              返回官网
            </a>
          </section>
        )}
      </main>
      <Footer site={site} />
    </div>
  );
}

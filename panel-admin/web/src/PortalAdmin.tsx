import { useEffect, useState, type FormEvent } from "react";
import { api, type User } from "./api";
import { Field } from "./FormField";
import type { PublicSite } from "./portal-api";
export function SiteSettings({
  notify,
}: {
  notify: (message: string) => void;
}) {
  const [site, setSite] = useState<PublicSite | null>(null),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  useEffect(() => {
    let active = true;
    api<PublicSite>("/site")
      .then((value) => {
        if (active) setSite(value);
      })
      .catch((e) => {
        if (active) setError(e.message);
      });
    return () => {
      active = false;
    };
  }, []);
  async function save(e: FormEvent) {
    e.preventDefault();
    if (!site) return;
    setBusy(true);
    setError("");
    try {
      const {
        name,
        tagline,
        description,
        announcement,
        support_url,
        registration_enabled,
      } = site;
      setSite(
        await api<PublicSite>("/site", "PUT", {
          name,
          tagline,
          description,
          announcement,
          support_url,
          registration_enabled,
        }),
      );
      notify("官网与注册设置已保存");
    } catch (e) {
      setError(e instanceof Error ? e.message : "保存失败");
    } finally {
      setBusy(false);
    }
  }
  return (
    <section className="card">
      <div className="card-heading">
        <div>
          <h2>官网与用户门户</h2>
          <p>设置公开站点信息，管理新用户注册。</p>
        </div>
        <a
          href="/"
          target="_blank"
          rel="noopener noreferrer"
          className="button"
        >
          预览官网
        </a>
      </div>
      <form className="settings-form" onSubmit={save}>
        {error && (
          <div className="error-box" role="alert">
            {error}
          </div>
        )}
        {!site ? (
          <p>正在读取站点设置…</p>
        ) : (
          <>
            <Field label="站点名称">
              <input
                required
                maxLength={100}
                value={site.name}
                onChange={(e) => setSite({ ...site, name: e.target.value })}
              />
            </Field>
            <Field label="站点标语">
              <input
                maxLength={160}
                value={site.tagline}
                onChange={(e) => setSite({ ...site, tagline: e.target.value })}
              />
            </Field>
            <Field label="官网介绍">
              <textarea
                rows={3}
                maxLength={2000}
                value={site.description}
                onChange={(e) =>
                  setSite({ ...site, description: e.target.value })
                }
              />
            </Field>
            <Field label="站点公告" hint="公开显示的纯文本，不支持 HTML。">
              <textarea
                rows={4}
                maxLength={8000}
                value={site.announcement}
                onChange={(e) =>
                  setSite({ ...site, announcement: e.target.value })
                }
              />
            </Field>
            <Field label="支持链接" hint="可选，完整的 HTTPS 地址。">
              <input
                type="url"
                maxLength={2048}
                value={site.support_url}
                onChange={(e) =>
                  setSite({ ...site, support_url: e.target.value })
                }
              />
            </Field>
            <label className="check-row">
              <input
                type="checkbox"
                checked={site.registration_enabled}
                onChange={(e) =>
                  setSite({ ...site, registration_enabled: e.target.checked })
                }
              />
              开放用户注册
            </label>
            <p className="notice">
              新账户没有免费节点与配额，可购买套餐开通，也可由管理员分配。配置
              SMTP 后启用注册邮箱验证与邮件找回。
            </p>
            <button className="button primary" disabled={busy}>
              {busy ? "正在保存…" : "保存站点设置"}
            </button>
          </>
        )}
      </form>
    </section>
  );
}
export function PortalAccountEditor({
  user,
  saved,
}: {
  user: User;
  saved: () => void;
}) {
  const [loaded, setLoaded] = useState(false),
    [initialized, setInitialized] = useState(false),
    [email, setEmail] = useState(""),
    [password, setPassword] = useState(""),
    [disabled, setDisabled] = useState(false),
    [mfa, setMFA] = useState(false),
    [resetNote, setResetNote] = useState(""),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  useEffect(() => {
    let active = true;
    api<{
      initialized: boolean;
      account?: {
        email: string;
        disabled: boolean;
        totp_enabled_at: string | null;
      };
    }>(`/users/${user.id}/account`)
      .then((data) => {
        if (active) {
          setInitialized(data.initialized);
          setMFA(!!data.account?.totp_enabled_at);
          setEmail(data.account?.email || "");
          setDisabled(data.account?.disabled || false);
          setLoaded(true);
        }
      })
      .catch((e) => {
        if (active) setError(e.message);
      });
    return () => {
      active = false;
    };
  }, [user.id]);
  async function save(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await api(`/users/${user.id}/account`, "PUT", {
        email,
        password,
        disabled,
      });
      setPassword("");
      saved();
    } catch (e) {
      setError(e instanceof Error ? e.message : "保存失败");
    } finally {
      setBusy(false);
    }
  }
  return (
    <form onSubmit={save}>
      <div className="modal-body">
        {error && (
          <div className="error-box" role="alert">
            {error}
          </div>
        )}
        {!loaded ? (
          <p>正在读取门户账户…</p>
        ) : (
          <>
            <p className="notice">
              将网页登录账户绑定到 {user.name}
              。已有代理用户可在此创建门户账户；修改登录密码不会更换 UUID
              或节点协议密码。
            </p>
            {mfa && (
              <section className="billing-stack services-recovery">
                <h3>此账户已启用双重认证</h3>
                <p>
                  用户无法使用认证器和恢复码时，核对身份后可重置。重置会撤销全部登录会话。
                </p>
                <Field label="双重认证重置核对说明">
                  <input
                    maxLength={500}
                    value={resetNote}
                    onChange={(e) => setResetNote(e.target.value)}
                  />
                </Field>
                <button
                  type="button"
                  className="button danger"
                  disabled={busy || !resetNote.trim()}
                  onClick={async () => {
                    setBusy(true);
                    setError("");
                    try {
                      await api(`/users/${user.id}/mfa/reset`, "POST", {
                        note: resetNote,
                      });
                      setMFA(false);
                      setResetNote("");
                    } catch (e) {
                      setError(e instanceof Error ? e.message : "重置失败");
                    } finally {
                      setBusy(false);
                    }
                  }}
                >
                  核对后重置双重认证
                </button>
              </section>
            )}
            <Field label="登录邮箱">
              <input
                required
                type="email"
                autoComplete="off"
                maxLength={254}
                value={email}
                onChange={(e) => setEmail(e.target.value)}
              />
            </Field>
            <Field
              label={initialized ? "新登录密码" : "初始登录密码"}
              hint={
                initialized
                  ? "留空保留原密码；设置时为 12–72 字节。"
                  : "12–72 字节。"
              }
            >
              <input
                required={!initialized}
                type="password"
                autoComplete="new-password"
                maxLength={72}
                value={password}
                onChange={(e) => setPassword(e.target.value)}
              />
            </Field>
            <label className="check-row">
              <input
                type="checkbox"
                checked={disabled}
                onChange={(e) => setDisabled(e.target.checked)}
              />
              停用门户登录
            </label>
            <p className="notice">
              保存后该用户的所有门户会话失效。停用门户登录不影响网络服务；停用网络服务请使用用户列表中的服务开关。
            </p>
          </>
        )}
      </div>
      <div className="modal-actions">
        <button className="button primary" disabled={!loaded || busy}>
          {busy ? "正在保存…" : "保存门户账户"}
        </button>
      </div>
    </form>
  );
}

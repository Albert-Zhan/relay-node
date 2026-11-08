import { useEffect, useState, type FormEvent } from "react";
import { userApi } from "./portal-api";
import { Field } from "./FormField";
import { errorText, when } from "./commerce-api";
import { useVisibleRefresh } from "./PaymentCheckout";
import "./services.css";

type FactorState = {
  totp_enabled: boolean;
  enabled_at: string | null;
  recovery_remaining: number;
};
type LoginSession = {
  auth_method: string;
  id: string;
  ip: string;
  user_agent: string;
  created_at: string;
  last_seen_at: string;
  expires_at: string;
  current: boolean;
};
export function AccountSafety({
  name,
  notify,
  changed,
}: {
  name: string;
  notify: (s: string) => void;
  changed: () => void;
}) {
  const [value, setValue] = useState(name),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  async function save(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await userApi("/profile", "PUT", { name: value });
      changed();
      notify("个人资料已更新");
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="services-security">
      <section className="card billing-panel billing-stack">
        <h2>个人资料</h2>
        <form className="billing-stack" onSubmit={save}>
          {error && (
            <p className="error-box" role="alert">
              {error}
            </p>
          )}
          <Field label="显示名称">
            <input
              required
              autoComplete="name"
              maxLength={100}
              value={value}
              onChange={(e) => setValue(e.target.value)}
            />
          </Field>
          <p className="subtle">登录邮箱在下方邮箱设置中单独验证和更换。</p>
          <button className="button primary" disabled={busy}>
            保存个人资料
          </button>
        </form>
      </section>
      <MFASettings notify={notify} />
      <SessionManager notify={notify} />
    </div>
  );
}
function MFASettings({ notify }: { notify: (s: string) => void }) {
  const [state, setState] = useState<FactorState | null>(null),
    [setup, setSetup] = useState<{ secret: string; qr: string } | null>(null),
    [password, setPassword] = useState(""),
    [code, setCode] = useState(""),
    [codes, setCodes] = useState<string[]>([]),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false),
    [rev, setRev] = useState(0);
  useEffect(() => {
    let active = true;
    userApi<FactorState>("/security")
      .then((d) => {
        if (active) setState(d);
      })
      .catch((e) => {
        if (active) setError(errorText(e));
      });
    return () => {
      active = false;
    };
  }, [rev]);
  async function begin() {
    setBusy(true);
    setError("");
    try {
      setSetup(await userApi("/security/setup", "POST", { password }));
      setCode("");
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  async function action(kind: string) {
    setBusy(true);
    setError("");
    try {
      const r = await userApi<{ recovery_codes: string[] }>(
        `/security/${kind}`,
        "POST",
        { password, code },
      );
      setCodes(r.recovery_codes || []);
      setSetup(null);
      setPassword("");
      setCode("");
      setRev((v) => v + 1);
      notify(
        kind === "enable"
          ? "双重认证已启用，其他会话已退出"
          : kind === "disable"
            ? "双重认证已关闭，其他会话已退出"
            : "恢复码已重新生成，原恢复码已失效",
      );
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  function download() {
    const url = URL.createObjectURL(
      new Blob(
        [
          "一次性恢复码，请离线妥善保存。每条仅能使用一次。\n\n" +
            codes.join("\n"),
        ],
        { type: "text/plain;charset=utf-8" },
      ),
    );
    const a = document.createElement("a");
    a.href = url;
    a.download = "account-recovery-codes.txt";
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }
  return (
    <section className="card billing-panel billing-stack">
      <div className="billing-actions">
        <h2>双重认证</h2>
        <span className={`badge ${state?.totp_enabled ? "green" : "blue"}`}>
          {state?.totp_enabled ? "已启用" : "未启用"}
        </span>
      </div>
      {error && (
        <p className="error-box" role="alert">
          {error}
        </p>
      )}
      {!state ? (
        <p>正在读取安全设置…</p>
      ) : (
        <>
          <p className="subtle">
            使用兼容 TOTP 的认证器。验证码每 30
            秒更新，同一验证码只能使用一次；也可使用一次性恢复码。
          </p>
          {state.totp_enabled && (
            <p>
              启用于 {when(state.enabled_at)} · 剩余恢复码{" "}
              {state.recovery_remaining} 条
            </p>
          )}
          {!!codes.length && (
            <section className="services-recovery" aria-label="一次性恢复码">
              <h3>保存你的恢复码</h3>
              <p>
                仅在本次显示。手机无法使用时，可用其中一条代替动态验证码登录。
              </p>
              <div className="services-code-grid">
                {codes.map((c) => (
                  <code key={c}>{c}</code>
                ))}
              </div>
              <div className="billing-actions">
                <button className="button" onClick={download}>
                  下载恢复码
                </button>
                <button className="button" onClick={() => setCodes([])}>
                  已保存，隐藏恢复码
                </button>
              </div>
            </section>
          )}
          <Field label="双重认证操作密码">
            <input
              type="password"
              autoComplete="current-password"
              maxLength={72}
              value={password}
              onChange={(e) => setPassword(e.target.value)}
            />
          </Field>
          {!state.totp_enabled && !setup && (
            <button
              className="button primary"
              disabled={busy || !password}
              onClick={begin}
            >
              设置双重认证
            </button>
          )}
          {setup && (
            <>
              <p>
                在认证器中扫描二维码，或手动添加下方密钥。设置在 10
                分钟内有效，输入验证码后才会启用。
              </p>
              <img
                className="services-qr"
                width="240"
                height="240"
                src={setup.qr}
                alt="双重认证设置二维码"
              />
              <Field label="认证器手动密钥">
                <input className="code" readOnly value={setup.secret} />
              </Field>
            </>
          )}
          {(setup || state.totp_enabled) && (
            <>
              <Field
                label={setup ? "认证器验证码" : "动态验证码或恢复码"}
                hint="请使用当前未用过的验证码；刚登录后可等待下一轮验证码。"
              >
                <input
                  autoComplete="one-time-code"
                  maxLength={40}
                  value={code}
                  onChange={(e) => setCode(e.target.value)}
                />
              </Field>
              <div className="billing-actions">
                {setup ? (
                  <button
                    className="button primary"
                    disabled={busy || !password || !code}
                    onClick={() => action("enable")}
                  >
                    确认启用双重认证
                  </button>
                ) : (
                  <>
                    <button
                      className="button"
                      disabled={busy || !password || !code}
                      onClick={() => action("recovery")}
                    >
                      重新生成恢复码（原码作废）
                    </button>
                    <button
                      className="button danger"
                      disabled={busy || !password || !code}
                      onClick={() => action("disable")}
                    >
                      关闭双重认证
                    </button>
                  </>
                )}
              </div>
            </>
          )}
        </>
      )}
    </section>
  );
}
function SessionManager({ notify }: { notify: (s: string) => void }) {
  const [items, setItems] = useState<LoginSession[]>([]),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false),
    [rev, setRev] = useState(0),
    tick = useVisibleRefresh(30000);
  useEffect(() => {
    let active = true;
    userApi<{ items: LoginSession[] }>("/sessions")
      .then((d) => {
        if (active) {
          setItems(d.items);
          setError("");
        }
      })
      .catch((e) => {
        if (active) setError(errorText(e));
      });
    return () => {
      active = false;
    };
  }, [rev, tick]);
  async function revoke(id: string) {
    setBusy(true);
    setError("");
    try {
      await userApi("/sessions/revoke", "POST", { id });
      if (items.find((s) => s.id === id)?.current) {
        location.assign("/login");
        return;
      }
      setRev((v) => v + 1);
      notify(id === "others" ? "其他登录会话已退出" : "登录会话已退出");
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <section className="card billing-panel services-span billing-stack">
      <div className="billing-toolbar">
        <div>
          <h2>登录会话</h2>
          <p>查看最近访问的设备和 IP，可撤销单个会话或退出其他设备。</p>
        </div>
        <button
          className="button"
          disabled={busy || items.length < 2}
          onClick={() => revoke("others")}
        >
          退出其他会话
        </button>
      </div>
      {error && (
        <p className="error-box" role="alert">
          {error}
        </p>
      )}
      <div className="table-scroll">
        <table className="billing-table">
          <thead>
            <tr>
              <th>设备与 IP</th>
              <th>登录时间</th>
              <th>最近访问</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            {items.map((s) => (
              <tr key={s.id}>
                <td>
                  <strong>
                    {s.ip}{" "}
                    {s.current && <span className="badge green">当前会话</span>}
                  </strong>
                  <small>{s.user_agent || "未提供设备信息"}</small>
                  <small>
                    {s.auth_method === "telegram"
                      ? "Telegram 登录"
                      : "密码登录"}
                  </small>
                </td>
                <td>{when(s.created_at)}</td>
                <td>{when(s.last_seen_at)}</td>
                <td>
                  <button
                    className="button small"
                    disabled={busy}
                    onClick={() => revoke(s.id)}
                  >
                    {s.current ? "退出当前会话" : "退出会话"}
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        {!items.length && <p className="billing-empty">暂无有效登录会话</p>}
      </div>
    </section>
  );
}

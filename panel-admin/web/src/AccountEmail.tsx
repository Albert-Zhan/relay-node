import { Turnstile } from "./Turnstile";
import { useEffect, useState, type FormEvent } from "react";
import { Field } from "./FormField";
import { userApi, type UserSession } from "./portal-api";
import { errorText } from "./commerce-api";

export type Capabilities = {
  telegram_login_enabled?: boolean;
  captcha?: { enabled: boolean; available: boolean; site_key: string };
  mail_enabled: boolean;
  registration_verification: boolean;
  gateways: { id: string; name: string }[];
};
export type Proof = { challenge_id: string; code: string };
export function useCapabilities() {
  const [data, setData] = useState<Capabilities | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    let active = true;
    fetch("/api/public/capabilities")
      .then(async (r) => {
        if (!r.ok) throw new Error("站点功能配置暂时不可用，请刷新重试");
        return r.json() as Promise<Capabilities>;
      })
      .then((v) => {
        if (active) setData(v);
      })
      .catch((e) => {
        if (active) setError(errorText(e));
      });
    return () => {
      active = false;
    };
  }, []);
  return { data, error };
}
export function EmailCode({
  email,
  purpose,
  password,
  change,
}: {
  email: string;
  purpose: string;
  password?: string;
  change: (p: Proof) => void;
}) {
  const caps = useCapabilities();
  const [captchaToken, setCaptchaToken] = useState(""),
    [captchaRev, setCaptchaRev] = useState(0);
  const needsCaptcha = purpose === "register" && caps.data?.captcha?.enabled;
  const [id, setID] = useState(""),
    [code, setCode] = useState(""),
    [error, setError] = useState(""),
    [message, setMessage] = useState(""),
    [until, setUntil] = useState(0),
    [seconds, setSeconds] = useState(0),
    [busy, setBusy] = useState(false);
  useEffect(() => {
    setID("");
    setCode("");
    setMessage("");
    change({ challenge_id: "", code: "" });
  }, [email, purpose]);
  useEffect(() => {
    const update = () =>
      setSeconds(Math.max(0, Math.ceil((until - Date.now()) / 1000)));
    update();
    const timer = window.setInterval(update, 1000);
    return () => clearInterval(timer);
  }, [until]);
  async function send() {
    setBusy(true);
    setError("");
    try {
      const r = await userApi<{ challenge_id: string; message: string }>(
        purpose === "register" || purpose === "reset"
          ? "/email-code"
          : "/email/code",
        "POST",
        {
          email,
          purpose,
          captcha_token: captchaToken,
          ...(purpose === "change" ? { password } : {}),
        },
      );
      setID(r.challenge_id);
      setCode("");
      change({ challenge_id: r.challenge_id, code: "" });
      setMessage(r.message);
      setUntil(Date.now() + 60000);
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
      if (needsCaptcha) setCaptchaRev((x) => x + 1);
    }
  }
  return (
    <div className="billing-stack">
      {needsCaptcha &&
        (caps.data?.captcha?.available ? (
          <Turnstile
            siteKey={caps.data.captcha.site_key}
            change={setCaptchaToken}
            revision={captchaRev}
          />
        ) : (
          <p className="error-box">注册验证暂时不可用，请联系管理员。</p>
        ))}
      <button
        type="button"
        className="button"
        disabled={
          busy || seconds > 0 || !email || (!!needsCaptcha && !captchaToken)
        }
        onClick={send}
      >
        {busy
          ? "正在发送…"
          : seconds
            ? `${seconds} 秒后可重发`
            : "发送邮箱验证码"}
      </button>
      {message && (
        <p className="notice" role="status">
          {message}
        </p>
      )}
      {error && (
        <p className="error-box" role="alert">
          {error}
        </p>
      )}
      <Field label="邮箱验证码" hint="8 位数字，10 分钟内有效，最多尝试 5 次">
        <input
          required
          inputMode="numeric"
          autoComplete="one-time-code"
          pattern="[0-9]{8}"
          maxLength={8}
          value={code}
          onChange={(e) => {
            setCode(e.target.value);
            change({ challenge_id: id, code: e.target.value });
          }}
        />
      </Field>
    </div>
  );
}
export function ForgotPassword() {
  const caps = useCapabilities();
  const [email, setEmail] = useState(""),
    [password, setPassword] = useState(""),
    [confirmation, setConfirmation] = useState(""),
    [proof, setProof] = useState<Proof>({ challenge_id: "", code: "" }),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await userApi("/reset-password", "POST", {
        ...proof,
        password,
        password_confirmation: confirmation,
      });
      location.assign("/login?password=changed");
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <section className="card billing-panel account-recovery">
      <span className="eyebrow">ACCOUNT RECOVERY</span>
      <h1>找回登录密码</h1>
      {caps.error && (
        <p role="alert" className="error-box">
          {caps.error}
        </p>
      )}
      {caps.data?.mail_enabled ? (
        <form className="billing-stack" onSubmit={submit}>
          <p>验证登录邮箱后设置新密码。完成后，所有已登录会话都会失效。</p>
          {error && (
            <p className="error-box" role="alert">
              {error}
            </p>
          )}
          <Field label="登录邮箱">
            <input
              type="email"
              required
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              autoComplete="username"
            />
          </Field>
          <EmailCode email={email} purpose="reset" change={setProof} />
          <Field label="新登录密码" hint="12–72 字节">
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
          <Field label="确认新密码">
            <input
              type="password"
              required
              maxLength={72}
              autoComplete="new-password"
              value={confirmation}
              onChange={(e) => setConfirmation(e.target.value)}
            />
          </Field>
          <button
            className="button primary"
            disabled={busy || !proof.challenge_id}
          >
            {busy ? "正在更新…" : "验证并重置密码"}
          </button>
        </form>
      ) : (
        <p className="notice">
          {caps.data
            ? "站点尚未配置邮件服务，请联系管理员重置密码。"
            : "正在加载账户恢复配置…"}
        </p>
      )}
      <a href="/login">返回登录</a>
    </section>
  );
}
export function EmailSettings({
  email,
  notify,
}: {
  email: string;
  notify: (s: string) => void;
}) {
  const caps = useCapabilities(),
    [verified, setVerified] = useState<string | null>(null),
    [purpose, setPurpose] = useState("verify"),
    [target, setTarget] = useState(""),
    [password, setPassword] = useState(""),
    [proof, setProof] = useState<Proof>({ challenge_id: "", code: "" }),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  useEffect(() => {
    userApi<UserSession>("/session")
      .then((s) => setVerified(s.email_verified_at))
      .catch((e) => setError(errorText(e)));
  }, []);
  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await userApi("/email/confirm", "POST", { ...proof, password });
      if (purpose === "change") location.assign("/login?email=changed");
      else {
        setVerified(new Date().toISOString());
        notify("邮箱已验证");
      }
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <section className="card billing-panel billing-stack">
      <h2>登录邮箱</h2>
      <p>
        {email}{" "}
        <span className={`badge ${verified ? "green" : "blue"}`}>
          {verified ? "已验证" : "未验证"}
        </span>
      </p>
      {caps.data?.mail_enabled ? (
        <>
          <div className="billing-actions">
            <button
              type="button"
              className="button"
              onClick={() => {
                setPurpose("verify");
                setError("");
              }}
            >
              验证当前邮箱
            </button>
            <button
              type="button"
              className="button"
              onClick={() => {
                setPurpose("change");
                setError("");
              }}
            >
              更换登录邮箱
            </button>
          </div>
          <form className="billing-stack" onSubmit={submit}>
            {error && (
              <p className="error-box" role="alert">
                {error}
              </p>
            )}
            {purpose === "change" && (
              <>
                <p className="notice">
                  验证新邮箱并确认当前密码后更换，所有会话将失效。
                </p>
                <Field label="新登录邮箱">
                  <input
                    required
                    type="email"
                    value={target}
                    onChange={(e) => setTarget(e.target.value)}
                  />
                </Field>
                <Field label="当前登录密码">
                  <input
                    required
                    type="password"
                    autoComplete="current-password"
                    maxLength={72}
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                  />
                </Field>
              </>
            )}
            <EmailCode
              key={purpose}
              email={purpose === "change" ? target : email}
              purpose={purpose}
              password={password}
              change={setProof}
            />
            <button
              className="button primary"
              disabled={busy || !proof.challenge_id}
            >
              {busy
                ? "正在验证…"
                : purpose === "change"
                  ? "验证并更换邮箱"
                  : "完成邮箱验证"}
            </button>
          </form>
        </>
      ) : (
        <p className="notice">
          {caps.error ||
            (caps.data
              ? "站点尚未配置邮件服务，邮箱修改请联系管理员。"
              : "正在加载邮件配置…")}
        </p>
      )}
    </section>
  );
}

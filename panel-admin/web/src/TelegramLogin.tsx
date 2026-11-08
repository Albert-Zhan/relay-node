import { useEffect, useState, type FormEvent } from "react";
import { Field } from "./FormField";
import { errorText } from "./commerce-api";

type LoginFlow = {
  status: string;
  verification_code: string;
  expires_at: string;
  bot_url: string;
  mfa_required?: boolean;
  account_name?: string;
  account_hint?: string;
};
async function loginRequest<T>(
  path: string,
  method = "GET",
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  const response = await fetch(`/api/user/telegram-login/${path}`, {
    method,
    credentials: "same-origin",
    signal,
    headers: body === undefined ? {} : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const data = await response.json().catch(() => ({}));
  if (!response.ok) throw new Error(data.error || "Telegram 登录暂不可用");
  return data;
}
export function TelegramLogin() {
  const [flow, setFlow] = useState<LoginFlow | null>(null),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false),
    [confirm, setConfirm] = useState(false),
    [code, setCode] = useState(""),
    [now, setNow] = useState(Date.now());
  useEffect(() => {
    if (!flow) return;
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [flow?.bot_url]);
  const expired = !!flow && new Date(flow.expires_at).getTime() <= now;
  useEffect(() => {
    if (!flow || expired || !["pending", "confirming"].includes(flow.status))
      return;
    let live = true;
    const controller = new AbortController();
    let inFlight = false;
    async function poll() {
      if (inFlight) return;
      inFlight = true;
      try {
        const data = await loginRequest<Partial<LoginFlow>>(
          "status",
          "GET",
          undefined,
          controller.signal,
        );
        if (live) setFlow((old) => (old ? { ...old, ...data } : old));
      } catch (e) {
        if (live) setError(errorText(e));
      } finally {
        inFlight = false;
      }
    }
    void poll();
    const timer = window.setInterval(poll, 2000);
    return () => {
      live = false;
      controller.abort();
      clearInterval(timer);
    };
  }, [flow?.bot_url, flow?.status, expired]);
  async function start() {
    setBusy(true);
    setError("");
    setConfirm(false);
    setCode("");
    try {
      setFlow(await loginRequest<LoginFlow>("start", "POST"));
      setNow(Date.now());
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  async function cancel() {
    setBusy(true);
    setError("");
    try {
      await loginRequest("cancel", "POST");
      setFlow(null);
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  async function complete(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const data = await loginRequest<{
        role?: string;
        mfa_required?: boolean;
      }>("complete", "POST", { confirm, code });
      if (data.mfa_required) {
        setFlow((old) => (old ? { ...old, mfa_required: true } : old));
        return;
      }
      if (data.role !== "user") throw new Error("登录未完成，请重新发起");
      window.location.assign("/user");
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  const ended =
    expired ||
    (!!flow && ["cancelled", "expired", "used"].includes(flow.status));
  return (
    <section className="telegram-login">
      <h3>Telegram 登录</h3>
      <p className="subtle">
        已绑定并开启 Telegram 登录的账户可用；双重认证仍需验证。
      </p>
      {error && (
        <p className="error-box" role="alert">
          {error}
        </p>
      )}
      {!flow || ended ? (
        <>
          {ended && <p role="status">本次登录请求已结束或过期，请重新开始。</p>}
          <button
            type="button"
            className="button login-submit"
            disabled={busy}
            onClick={start}
          >
            {busy ? "正在发起…" : "使用 Telegram 登录"}
          </button>
        </>
      ) : flow.status === "approved" ? (
        <form onSubmit={complete}>
          <p role="status">Telegram 已确认，请核对要登录的账户。</p>
          <p>
            <strong>{flow.account_name}</strong> · {flow.account_hint}
          </p>
          {flow.mfa_required && (
            <Field label="Telegram 登录动态验证码或恢复码">
              <input
                required
                autoComplete="one-time-code"
                maxLength={40}
                value={code}
                onChange={(e) => setCode(e.target.value)}
              />
            </Field>
          )}
          <label className="messaging-check">
            <input
              type="checkbox"
              required
              checked={confirm}
              onChange={(e) => setConfirm(e.target.checked)}
            />
            这是我要登录的账户
          </label>
          <button className="button primary login-submit" disabled={busy}>
            {busy ? "正在登录…" : "确认并登录"}
          </button>
          <button
            type="button"
            className="button"
            disabled={busy}
            onClick={cancel}
          >
            取消 Telegram 登录
          </button>
        </form>
      ) : (
        <>
          <p>
            核对码：
            <strong className="telegram-login-code">
              {flow.verification_code}
            </strong>
          </p>
          <p className="subtle">
            请在机器人私聊中核对相同代码并确认，然后回到当前浏览器。请求 5
            分钟内有效，勿确认他人发起的请求。
          </p>
          <a
            className="button primary login-submit"
            href={flow.bot_url}
            target="_blank"
            rel="noopener noreferrer"
          >
            打开 Telegram 确认
          </a>
          <p role="status">
            {flow.status === "confirming"
              ? "等待你在 Telegram 中确认…"
              : "等待打开 Telegram…"}
          </p>
          <button
            type="button"
            className="button"
            disabled={busy}
            onClick={cancel}
          >
            取消 Telegram 登录
          </button>
        </>
      )}
    </section>
  );
}

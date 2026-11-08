import { useEffect, useState, type FormEvent } from "react";
import { api } from "./api";
import { Field } from "./FormField";
import { errorText, when } from "./commerce-api";
import "./messaging.css";
type Security = {
  totp_enabled: boolean;
  enabled_at: string | null;
  recovery_remaining: number;
};
export function AdminSecurity({ notify }: { notify: (s: string) => void }) {
  const [state, setState] = useState<Security | null>(null),
    [password, setPassword] = useState(""),
    [code, setCode] = useState(""),
    [setup, setSetup] = useState<{ secret: string; qr: string } | null>(null),
    [codes, setCodes] = useState<string[]>([]),
    [action, setAction] = useState("recovery"),
    [confirm, setConfirm] = useState(false),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [rev, setRev] = useState(0);
  useEffect(() => {
    let live = true;
    api<Security>("/security")
      .then((d) => {
        if (live) setState(d);
      })
      .catch((e) => {
        if (live) setError(errorText(e));
      });
    return () => {
      live = false;
    };
  }, [rev]);
  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      if (!state?.totp_enabled && !setup) {
        setSetup(await api("/security/setup", "POST", { password }));
        setCodes([]);
      } else {
        const selected = setup ? "enable" : action;
        const r = await api<{ recovery_codes: string[] }>(
          `/security/${selected}`,
          "POST",
          { password, code },
        );
        setCodes(r.recovery_codes || []);
        setSetup(null);
        setPassword("");
        setCode("");
        setConfirm(false);
        setRev((x) => x + 1);
        notify("管理员双重认证已更新，其他会话已退出");
      }
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  function download() {
    const blob = new Blob([codes.join("\n") + "\n"], {
      type: "text/plain;charset=utf-8",
    });
    const url = URL.createObjectURL(blob),
      a = document.createElement("a");
    a.href = url;
    a.download = "panel-admin-recovery-codes.txt";
    a.click();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  }
  return (
    <section className="card">
      <div className="card-heading">
        <div>
          <h2>管理员双重认证</h2>
          <p>
            {state?.totp_enabled
              ? `已启用 · 剩余 ${state.recovery_remaining} 个恢复码`
              : "使用认证器验证码保护管理后台登录。"}
          </p>
        </div>
      </div>
      {error && (
        <div className="error-box" role="alert">
          {error}
        </div>
      )}
      {state?.enabled_at && (
        <p className="muted">启用时间：{when(state.enabled_at)}</p>
      )}
      {codes.length > 0 && (
        <div className="messaging-confirm">
          <h3>保存管理员恢复码</h3>
          <p>每条只能使用一次，离开页面后不能再次查看。请与密码分开保管。</p>
          <pre className="messaging-preview">{codes.join("\n")}</pre>
          <button className="button" onClick={download}>
            下载恢复码
          </button>
          <button className="button" onClick={() => setCodes([])}>
            我已保存
          </button>
        </div>
      )}
      <form className="settings-form" onSubmit={submit}>
        <Field label="管理员当前密码">
          <input
            type="password"
            required
            autoComplete="current-password"
            maxLength={72}
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
        </Field>
        {setup && (
          <div className="messaging-confirm">
            <p>使用认证器扫描二维码，再输入动态验证码。</p>
            <img
              src={setup.qr}
              alt="管理员双重认证二维码"
              width={240}
              height={240}
            />
            <p className="messaging-info">手动密钥：{setup.secret}</p>
            <p className="muted">设置 10 分钟内有效。</p>
          </div>
        )}
        {state?.totp_enabled && (
          <Field label="认证操作">
            <select
              value={action}
              onChange={(e) => {
                setAction(e.target.value);
                setConfirm(false);
              }}
            >
              <option value="recovery">重新生成恢复码</option>
              <option value="disable">关闭双重认证</option>
            </select>
          </Field>
        )}
        {(setup || state?.totp_enabled) && (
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
        {state?.totp_enabled && action === "disable" && (
          <label className="messaging-check">
            <input
              type="checkbox"
              checked={confirm}
              onChange={(e) => setConfirm(e.target.checked)}
            />
            确认关闭管理员登录的双重认证
          </label>
        )}
        <button
          className="button primary"
          disabled={
            busy ||
            !state ||
            (state.totp_enabled && action === "disable" && !confirm)
          }
        >
          {busy
            ? "正在处理…"
            : setup
              ? "确认启用管理员双重认证"
              : state?.totp_enabled
                ? action === "disable"
                  ? "关闭管理员双重认证"
                  : "重新生成管理员恢复码"
                : "开始设置管理员双重认证"}
        </button>
      </form>
      <p className="muted">
        丢失全部认证方式时，服务器管理员可使用带审计原因的 reset-mfa 命令恢复。
      </p>
    </section>
  );
}

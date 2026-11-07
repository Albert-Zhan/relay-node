import { useEffect, useState } from "react";
import { api, type User } from "./api";
import { Field } from "./FormField";

export const accessLabels: Record<string, string> = {
  available: "可准入",
  disabled: "已停用",
  expired: "已到期",
  quota_exhausted: "配额已用尽",
  deleted: "已删除",
};
type Subscription = {
  initialized: boolean;
  enabled: boolean;
  access_state: string;
  eligible_nodes: number;
  urls: Record<string, string>;
  unsupported_links: { node_id: number; name: string; reason: string }[];
  recent_requests: { format: string; ip: string; status: number; at: string }[];
  logs_unavailable?: boolean;
};
const formats = [
  ["base64", "通用订阅（Base64）"],
  ["links", "分享链接列表"],
  ["xray", "Xray JSON 配置集"],
] as const;

export function SubscriptionPanel({
  user,
  notify,
}: {
  user: User;
  notify: (text: string) => void;
}) {
  const [data, setData] = useState<Subscription | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [pending, setPending] = useState<"rotate" | "disable" | null>(null);
  const [format, setFormat] = useState("base64");
  const path = `/users/${user.id}/subscription`;
  useEffect(() => {
    let active = true;
    api<Subscription>(path)
      .then((value) => {
        if (active) setData(value);
      })
      .catch((e) => {
        if (active) setError(e.message);
      });
    return () => {
      active = false;
    };
  }, [path]);
  async function change(action: "create" | "rotate" | "enable" | "disable") {
    setBusy(true);
    setError("");
    try {
      const suffix =
        action === "create" ? "" : action === "rotate" ? "/rotate" : "/status";
      const next = await api<Subscription>(
        path + suffix,
        "POST",
        action === "enable" || action === "disable"
          ? { enabled: action === "enable" }
          : undefined,
      );
      setData(next);
      setPending(null);
      notify(
        action === "rotate"
          ? "订阅链接已重置，旧链接已失效"
          : action === "disable"
            ? "已禁用订阅更新"
            : "订阅已启用",
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "订阅操作失败");
    } finally {
      setBusy(false);
    }
  }
  const unsupported = format !== "xray" && !!data?.unsupported_links.length;
  const url = data?.urls[format] || "";
  return (
    <>
      <div className="modal-body subscription-panel">
        {error && (
          <div className="error-box" role="alert">
            {error}
          </div>
        )}
        {!data && !error && <p>正在读取订阅…</p>}
        {data && (
          <>
            <p className="notice">
              用户准入：{accessLabels[data.access_state] || data.access_state}
              ；当前可分发 {data.eligible_nodes}{" "}
              个节点。订阅链接包含访问权限，请只提供给该用户。
            </p>
            {!data.initialized ? (
              <p>
                创建后可将订阅链接导入客户端，后续配置变更通过客户端更新订阅获取。
              </p>
            ) : (
              <>
                <p>
                  <strong>
                    订阅状态：{data.enabled ? "已启用" : "已禁用"}
                  </strong>
                </p>
                <Field label="订阅格式">
                  <select
                    value={format}
                    onChange={(e) => setFormat(e.target.value)}
                  >
                    {formats.map(([value, label]) => (
                      <option key={value} value={value}>
                        {label}
                      </option>
                    ))}
                  </select>
                </Field>
                {unsupported && (
                  <div className="error-box" role="alert">
                    {data.unsupported_links
                      .map((item) => `${item.name}：${item.reason}`)
                      .join("；")}
                    。请选择 Xray JSON 配置集。
                  </div>
                )}
                <Field label="订阅链接">
                  <textarea className="code" readOnly rows={3} value={url} />
                </Field>
                <p className="subtle">
                  Xray JSON
                  返回多个完整配置组成的数组，需要支持该格式的客户端管理器；单项配置使用本机
                  SOCKS 端口 10808。Mihomo、sing-box 专用格式尚未提供。
                </p>
                <button
                  className="button"
                  disabled={busy || !data.enabled || unsupported}
                  onClick={async () => {
                    try {
                      await navigator.clipboard.writeText(url);
                      notify("已复制订阅链接");
                    } catch {
                      notify("复制失败，请手动选择订阅链接复制");
                    }
                  }}
                >
                  复制订阅链接
                </button>
              </>
            )}
            <p className="notice">
              禁用或重置订阅只影响后续获取配置，不会撤销已经下载的连接凭据。需要撤销旧连接配置时，请另外重置用户凭据；节点按同步周期生效。
            </p>
            {pending && (
              <div className="notice" role="alert">
                <p>
                  {pending === "rotate"
                    ? "确认重置订阅链接？旧链接将失效，需要向用户重新分发。"
                    : "确认禁用订阅？该用户将无法更新订阅。"}
                </p>
                <div className="subscription-actions">
                  <button
                    className="button"
                    disabled={busy}
                    onClick={() => setPending(null)}
                  >
                    取消
                  </button>
                  <button
                    className="button danger"
                    disabled={busy}
                    onClick={() =>
                      void change(pending === "rotate" ? "rotate" : "disable")
                    }
                  >
                    {pending === "rotate" ? "确认重置链接" : "确认禁用订阅"}
                  </button>
                </div>
              </div>
            )}
            {data.logs_unavailable ? (
              <p>近期请求记录暂时不可用。</p>
            ) : (
              data.recent_requests.length > 0 && (
                <section>
                  <h3>近期订阅请求</h3>
                  <div className="table-scroll">
                    <table>
                      <thead>
                        <tr>
                          <th>时间</th>
                          <th>来源 IP</th>
                          <th>格式</th>
                          <th>响应</th>
                        </tr>
                      </thead>
                      <tbody>
                        {data.recent_requests.map((row, index) => (
                          <tr key={index}>
                            <td>
                              {new Date(row.at).toLocaleString("zh-CN", {
                                hour12: false,
                              })}
                            </td>
                            <td>{row.ip}</td>
                            <td>{row.format}</td>
                            <td>{row.status}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                  <p className="subtle">
                    展示最近 10 次请求；记录最多保留 100 条，连续 7
                    天没有访问后过期。
                  </p>
                </section>
              )
            )}
          </>
        )}
      </div>
      {data && (
        <div className="modal-actions">
          {!data.initialized ? (
            <button
              className="button primary"
              disabled={busy}
              onClick={() => void change("create")}
            >
              创建订阅
            </button>
          ) : (
            <>
              <button
                className="button"
                disabled={busy}
                onClick={() => setPending("rotate")}
              >
                重置订阅链接
              </button>
              <button
                className={`button ${data.enabled ? "danger" : "primary"}`}
                disabled={busy}
                onClick={() =>
                  data.enabled ? setPending("disable") : void change("enable")
                }
              >
                {data.enabled ? "禁用订阅" : "启用订阅"}
              </button>
            </>
          )}
        </div>
      )}
    </>
  );
}

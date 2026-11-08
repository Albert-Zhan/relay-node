import { ClientAccess } from "./HelpCenter";
import { SubscriptionHistory } from "./UserActivity";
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
  info_names: string[];
  formats: {
    id: string;
    name: string;
    description: string;
    compatible_nodes: number;
    excluded_nodes: { node_id: number; name: string; reason: string }[];
  }[];
  recent_requests: {
    format: string;
    ip: string;
    status: number;
    at: string;
    client?: string;
  }[];
  logs_unavailable?: boolean;
  history_source?: string;
};

export function SubscriptionPanel({
  user,
  notify,
  request = api,
  pathOverride,
  userMode = false,
}: {
  request?: typeof api;
  pathOverride?: string;
  userMode?: boolean;
  user: Pick<User, "id" | "name">;
  notify: (text: string) => void;
}) {
  const [data, setData] = useState<Subscription | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [pending, setPending] = useState<"rotate" | "disable" | null>(null);
  const [format, setFormat] = useState("auto");
  const [infoNodes, setInfoNodes] = useState(true);
  const path = pathOverride || `/users/${user.id}/subscription`;
  useEffect(() => {
    let active = true;
    request<Subscription>(path)
      .then((value) => {
        if (active) setData(value);
      })
      .catch((e) => {
        if (active) setError(e.message);
      });
    return () => {
      active = false;
    };
  }, [path, request]);
  async function change(action: "create" | "rotate" | "enable" | "disable") {
    setBusy(true);
    setError("");
    try {
      const suffix =
        action === "create" ? "" : action === "rotate" ? "/rotate" : "/status";
      const next = await request<Subscription>(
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
          ? "订阅链接与连接凭据已重置，等待节点同步"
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
  const selected = data?.formats.find((item) => item.id === format);
  const baseURL = data?.urls[format] || "";
  const url = baseURL && !infoNodes ? `${baseURL}?info=0` : baseURL;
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
              ；当前可分发 {data.eligible_nodes} 个节点。
              {userMode
                ? "订阅链接包含你的连接凭据，请妥善保管。"
                : "订阅链接包含访问权限，请只提供给该用户。"}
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
                    <option value="auto">自动识别客户端</option>
                    {data.formats.map((item) => (
                      <option key={item.id} value={item.id}>
                        {item.name}
                      </option>
                    ))}
                  </select>
                </Field>
                <p className="subtle">
                  {selected?.description ||
                    "识别 Clash、Mihomo / Clash.Meta 和 sing-box；其他客户端使用通用 Base64 分享链接。也可选择固定格式。"}
                </p>
                {selected && (
                  <p>
                    此格式兼容 {selected.compatible_nodes} 个节点，筛选{" "}
                    {selected.excluded_nodes.length} 个。
                  </p>
                )}
                {!!selected?.excluded_nodes.length && (
                  <details>
                    <summary>查看未包含的节点</summary>
                    <ul>
                      {selected.excluded_nodes.map((item) => (
                        <li key={item.node_id}>
                          {item.name}：{item.reason}
                        </li>
                      ))}
                    </ul>
                  </details>
                )}
                <label className="check-row">
                  <input
                    type="checkbox"
                    checked={infoNodes}
                    onChange={(event) => setInfoNodes(event.target.checked)}
                  />
                  在订阅列表显示流量与到期信息
                </label>
                <p className="notice">{data.info_names.join(" · ")}</p>
                <Field label="订阅链接">
                  <textarea className="code" readOnly rows={3} value={url} />
                </Field>
                <p className="subtle">
                  客户端摘要通过订阅响应显示上传、下载、总配额和到期时间。列表信息在支持的格式中显示；更新订阅后刷新。V2Ray
                  V5 JSON 与 Xray JSON 是不同格式，请按客户端选择。
                </p>
                <button
                  className="button"
                  disabled={busy || !data.enabled}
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
            {userMode && data.initialized && (
              <ClientAccess
                url={url}
                format={format}
                enabled={data.enabled}
                selectFormat={setFormat}
                formats={data.formats}
                name={user.name}
                info={infoNodes}
              />
            )}
            <p className="notice">
              重置订阅会同时更换链接、UUID
              和协议密码。所有客户端需要重新导入订阅；旧凭据在节点下一轮同步后不再接受新连接。禁用订阅只停止配置获取；
              {userMode
                ? "如需停用网络服务，请联系管理员。"
                : "停止用户连接请使用用户开关。"}
            </p>
            {pending && (
              <div className="notice" role="alert">
                <p>
                  {pending === "rotate"
                    ? "确认同时重置订阅链接和连接凭据？旧链接将失效，UUID 和协议密码也会变更，所有客户端需要重新导入；已建立连接不承诺立即断开。"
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
                    {pending === "rotate"
                      ? "确认重置订阅和凭据"
                      : "确认禁用订阅"}
                  </button>
                </div>
              </div>
            )}
            {data.logs_unavailable ? (
              <p>近期请求记录暂时不可用。</p>
            ) : (
              data.history_source === "redis_legacy" &&
              data.recent_requests.length > 0 && (
                <section>
                  <h3>近期订阅请求</h3>
                  <div className="table-scroll">
                    <table>
                      <thead>
                        <tr>
                          <th>时间</th>
                          <th>来源 IP</th>
                          <th>客户端 / 格式</th>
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
                            <td>
                              {row.client || "其他"} / {row.format}
                            </td>
                            <td>{row.status}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                  <p className="subtle">
                    这是升级前保留的近期缓存记录，最多 100 条，连续 7
                    天没有访问后过期；新的订阅访问保存在下方长期历史中。
                  </p>
                </section>
              )
            )}
          </>
        )}
        {data && (
          <SubscriptionHistory request={request} path={`${path}/history`} />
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
                重置订阅与连接凭据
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

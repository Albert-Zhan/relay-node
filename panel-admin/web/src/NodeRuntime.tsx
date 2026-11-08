import { useEffect, useState } from "react";
import { api, type Node } from "./api";
const states: Record<string, string> = {
  running: "监听已启动",
  degraded: "服务同步异常",
  suspended: "已暂停",
  waiting_certificate: "等待证书",
  stopped: "已停止",
};
function bytes(n: number) {
  return n >= 1024 ** 3
    ? `${(n / 1024 ** 3).toFixed(2)} GiB`
    : n >= 1024 ** 2
      ? `${(n / 1024 ** 2).toFixed(2)} MiB`
      : `${n} B`;
}
function RuntimeDetails({ node }: { node: Node }) {
  const r = node.runtime;
  if (!r)
    return (
      <small className="undertext">
        {node.last_seen_at ? "接口已访问 · 运行状态未上报" : "尚未接入"}
      </small>
    );
  const configOK =
    !!r.applied_config_revision &&
    r.applied_config_revision === node.desired_config_revision;
  const usersOK =
    !!r.applied_users_revision &&
    r.applied_users_revision === node.desired_users_revision;
  const rulesOK =
    !!r.applied_rules_revision &&
    r.applied_rules_revision === node.desired_rules_revision;
  return (
    <div>
      <p>
        {r.listener_ready ? "节点报告监听已绑定" : "节点未报告可用监听"} ·
        不替代外部连通性探测
      </p>
      <p>
        节点配置：
        {configOK
          ? "已应用"
          : r.last_error
            ? "应用失败 / 保留旧配置"
            : "等待应用"}
      </p>
      <p>
        用户权限：
        {r.users_status_version !== 1
          ? "当前后端未上报"
          : !node.runtime_fresh
            ? "状态已过期"
            : r.users_error
              ? r.users_error === "users_fetch_failed"
                ? "拉取失败 / 保留原状态"
                : "应用失败 / 等待重试"
              : usersOK
                ? "已应用"
                : "等待应用"}
      </p>
      <p>
        访问规则：
        {r.rules_disabled
          ? "同步已禁用"
          : rulesOK
            ? "已应用"
            : r.last_error
              ? "同步异常"
              : "等待应用"}
      </p>
      <p>
        XrayR {r.xrayr_version} · Xray {r.core_version}
      </p>
      <p>
        待报流量：{bytes(r.pending_bytes)} / {r.pending_batches} 批
      </p>
      {r.oldest_pending_at && (
        <p>
          最早积压：
          {new Date(r.oldest_pending_at).toLocaleString("zh-CN", {
            hour12: false,
          })}
        </p>
      )}
      <p>队列正文占用：{bytes(r.storage_bytes)}</p>
      {r.unsaved_bytes > 0 && (
        <p className="error-box">尚未落盘：{bytes(r.unsaved_bytes)}</p>
      )}
      {r.storage_error && (
        <p className="error-box">本地队列读写异常，请检查磁盘容量和权限。</p>
      )}
      {r.traffic_error && (
        <p className="error-box">最近上报失败，待报数据将继续重试。</p>
      )}
      {node.audit_runtime ? (
        <div>
          <p>
            审计事件：{node.audit_runtime.pending_events} 条待报 /{" "}
            {node.audit_runtime.buffered_events} 条未落盘
          </p>
          <p>
            累计省略命中：{node.audit_runtime.dropped_total} 次
            {!node.audit_runtime_fresh ? " · 状态已过期" : ""}
          </p>
          <p>审计正文占用：{bytes(node.audit_runtime.storage_bytes)}</p>
          {node.audit_runtime.last_error && (
            <p className="error-box">审计上报失败，已落盘事件将继续重试。</p>
          )}
          {node.audit_runtime.storage_error && (
            <p className="error-box">审计本地存储异常，请检查容量和权限。</p>
          )}
        </div>
      ) : (
        <p>审计运行状态未上报</p>
      )}
      <p>
        最近上报：
        {new Date(r.last_seen_at).toLocaleString("zh-CN", { hour12: false })}
      </p>
    </div>
  );
}

export function NodeRuntime({ node }: { node: Node }) {
  const [open, setOpen] = useState(false);
  const [detail, setDetail] = useState<Node | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    if (!open) return;
    const controller = new AbortController();
    setDetail(null);
    setError("");
    api<Node>(`/nodes/${node.id}/runtime`, "GET", undefined, controller.signal)
      .then((value) => {
        if (!controller.signal.aborted) setDetail(value);
      })
      .catch((e: unknown) => {
        if (!controller.signal.aborted)
          setError(e instanceof Error ? e.message : "运行详情读取失败");
      });
    return () => controller.abort();
  }, [node, open]);
  const r = node.runtime;
  if (!r)
    return (
      <small className="undertext">
        {node.last_seen_at ? "接口已访问 · 运行状态未上报" : "尚未接入"}
      </small>
    );
  return (
    <details
      className="node-runtime"
      onToggle={(e) => setOpen(e.currentTarget.open)}
    >
      <summary>
        {node.runtime_fresh ? states[r.state] || "状态未知" : "运行状态已过期"}
      </summary>
      {open &&
        (error ? (
          <p className="error-box">{error}</p>
        ) : detail ? (
          <RuntimeDetails node={detail} />
        ) : (
          <p>正在读取运行详情…</p>
        ))}
    </details>
  );
}

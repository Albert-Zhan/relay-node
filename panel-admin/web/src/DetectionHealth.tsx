import { useEffect, useRef, useState, type FormEvent } from "react";
import { api, type AuditRuntime } from "./api";

type Policy = {
  enabled: boolean;
  keep_days: number;
  batch_size: number;
  interval_minutes: number;
  next_run_at: string;
  last_run_at: string | null;
  last_deleted: number;
  total_deleted: number;
  last_error: string;
};
const showTime = (v: string | null) =>
  v ? new Date(v).toLocaleString("zh-CN", { hour12: false }) : "尚无记录";
const errorText = (e: unknown) => (e instanceof Error ? e.message : "操作失败");
export function DetectionHealth({
  node,
  revision,
}: {
  node: string;
  revision: number;
}) {
  const [rows, setRows] = useState<AuditRuntime[]>([]);
  const [error, setError] = useState("");
  useEffect(() => {
    let active = true;
    const load = () =>
      api<{ items: AuditRuntime[] }>(`/detection/status?node_id=${node}`)
        .then((v) => {
          if (active) {
            setRows(v.items);
            setError("");
          }
        })
        .catch((e) => {
          if (active) setError(errorText(e));
        });
    void load();
    const timer = setInterval(load, 30000);
    return () => {
      active = false;
      clearInterval(timer);
    };
  }, [node, revision]);
  const total = (
    field: "pending_events" | "buffered_events" | "dropped_total",
  ) => rows.reduce((n, r) => n + r[field], 0).toLocaleString("zh-CN");
  return (
    <section className="card audit-health" aria-label="审计上报状态">
      <div className="card-heading">
        <h2>审计上报状态</h2>
        <span className="subtle">省略次数按节点状态目录累计 · 含过期上报</span>
      </div>
      {error && (
        <p role="alert" className="error-box">
          {error}
        </p>
      )}
      <div className="audit-health-grid">
        <div>
          <span>已落盘待报事件</span>
          <strong>{total("pending_events")}</strong>
        </div>
        <div>
          <span>尚未落盘事件</span>
          <strong>{total("buffered_events")}</strong>
        </div>
        <div>
          <span>累计省略命中</span>
          <strong>{total("dropped_total")}</strong>
        </div>
      </div>
      {rows.length ? (
        <div className="table-scroll">
          <table>
            <thead>
              <tr>
                <th>节点</th>
                <th>积压 / 内存缓冲</th>
                <th>省略命中</th>
                <th>最近成功上报</th>
                <th>状态</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => (
                <tr key={r.node_id}>
                  <td>{r.node_name || `节点 #${r.node_id}`}</td>
                  <td>
                    {r.pending_events} / {r.buffered_events}
                    <small className="undertext">
                      最早积压：{showTime(r.oldest_pending_at)}
                    </small>
                  </td>
                  <td>{r.dropped_total}</td>
                  <td>{showTime(r.last_success_at)}</td>
                  <td>
                    {!r.fresh
                      ? "状态已过期"
                      : r.storage_error
                        ? "本地存储异常"
                        : r.last_error
                          ? "上报失败，将重试"
                          : "正常"}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        <p className="notice">
          尚无审计状态。更新两端后，节点会在下一轮运行状态上报中同步数据。
        </p>
      )}
    </section>
  );
}
export function DetectionRetention({ revision }: { revision: number }) {
  const [policy, setPolicy] = useState<Policy | null>(null);
  const [form, setForm] = useState({
    enabled: false,
    keep_days: 30,
    batch_size: 1000,
    interval_minutes: 60,
  });
  const dirty = useRef(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  useEffect(() => {
    let active = true;
    const load = () =>
      api<Policy>("/detection/retention")
        .then((v) => {
          if (!active) return;
          setPolicy(v);
          if (!dirty.current)
            setForm({
              enabled: v.enabled,
              keep_days: v.keep_days,
              batch_size: v.batch_size,
              interval_minutes: v.interval_minutes,
            });
        })
        .catch((e) => {
          if (active) setError(errorText(e));
        });
    void load();
    const timer = setInterval(load, 30000);
    return () => {
      active = false;
      clearInterval(timer);
    };
  }, [revision]);
  function change<K extends keyof typeof form>(
    key: K,
    value: (typeof form)[K],
  ) {
    dirty.current = true;
    setNotice("");
    setForm((v) => ({ ...v, [key]: value }));
  }
  async function save(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const p = await api<Policy>("/detection/retention", "PUT", form);
      dirty.current = false;
      setPolicy(p);
      setNotice("策略已保存，后台每分钟检查到期任务。");
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <section className="card audit-retention" aria-label="审计日志自动清理">
      <div className="card-heading">
        <h2>自动清理命中日志</h2>
      </div>
      <p className="notice">
        默认关闭，适用于全部节点。按面板接收时间删除过期命中日志，去重回执保留；策略变更在当前批次结束后生效。
      </p>
      {error && (
        <p role="alert" className="error-box">
          {error}
        </p>
      )}
      {notice && (
        <p role="status" className="notice">
          {notice}
        </p>
      )}
      <form onSubmit={save} className="audit-policy-form">
        <label className="field">
          <span>自动清理</span>
          <select
            aria-label="自动清理开关"
            value={form.enabled ? "on" : "off"}
            onChange={(e) => change("enabled", e.target.value === "on")}
          >
            <option value="off">关闭</option>
            <option value="on">启用</option>
          </select>
        </label>
        <label className="field">
          <span>保留天数</span>
          <input
            aria-label="自动清理保留天数"
            type="number"
            min="1"
            max="3650"
            required
            value={form.keep_days}
            onChange={(e) => change("keep_days", +e.target.value)}
          />
        </label>
        <label className="field">
          <span>每批最多条数</span>
          <input
            aria-label="自动清理批次大小"
            type="number"
            min="100"
            max="5000"
            required
            value={form.batch_size}
            onChange={(e) => change("batch_size", +e.target.value)}
          />
        </label>
        <label className="field">
          <span>检查间隔 / 分钟</span>
          <input
            aria-label="自动清理间隔分钟"
            type="number"
            min="1"
            max="1440"
            required
            value={form.interval_minutes}
            onChange={(e) => change("interval_minutes", +e.target.value)}
          />
        </label>
        <button className="button primary" disabled={busy || !policy}>
          {busy ? "保存中…" : "保存清理策略"}
        </button>
      </form>
      {policy && (
        <p className="notice">
          最近执行：{showTime(policy.last_run_at)} · 最近删除{" "}
          {policy.last_deleted} 条 · 自动累计删除 {policy.total_deleted} 条
          <br />
          {policy.enabled
            ? `下次到期：${showTime(policy.next_run_at)}`
            : "自动清理已关闭"}
          {policy.last_error ? " · 最近清理失败，后台将重试" : ""}
        </p>
      )}
    </section>
  );
}

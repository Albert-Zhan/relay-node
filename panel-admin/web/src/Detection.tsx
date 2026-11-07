import { useEffect, useRef, useState, type FormEvent } from "react";
import { api, type Node, type Page } from "./api";
import { DetectionHealth, DetectionRetention } from "./DetectionHealth";
import { Field } from "./FormField";

type RuleInput = {
  name: string;
  match_type: string;
  value: string;
  action: string;
  enabled: boolean;
  node_id: number;
};
type Rule = RuleInput & { id: number };
type Hit = {
  id: number;
  node_id: number;
  user_id: number;
  rule_id: number;
  rule_name: string;
  destination: string;
  action: string;
  count: number;
  first_seen: string;
  last_seen: string;
};
const kinds: Record<string, string> = {
  domain: "完整域名",
  domain_suffix: "域名及子域名",
  ip: "IP 地址",
  cidr: "CIDR 网段",
  regex: "目标地址正则",
};
const empty: RuleInput = {
  name: "",
  match_type: "domain_suffix",
  value: "",
  action: "block",
  enabled: true,
  node_id: 0,
};
function input(row: RuleInput): RuleInput {
  return {
    name: row.name,
    match_type: row.match_type,
    value: row.value,
    action: row.action,
    enabled: row.enabled,
    node_id: row.node_id,
  };
}
const errorText = (e: unknown) => (e instanceof Error ? e.message : "操作失败");
const date = (v: string) =>
  new Date(v).toLocaleString("zh-CN", { hour12: false });

export function Detection({
  revision,
  nodes,
}: {
  revision: number;
  nodes: Node[];
}) {
  const [tab, setTab] = useState("rules");
  const [page, setPage] = useState(1);
  const [q, setQ] = useState("");
  const [node, setNode] = useState("");
  const [user, setUser] = useState("");
  const [action, setAction] = useState("");
  const [data, setData] = useState<Page<Rule | Hit>>({
    items: [],
    total: 0,
    page: 1,
    page_size: 20,
  });
  const [error, setError] = useState("");
  const [tick, setTick] = useState(0);
  const [form, setForm] = useState<Rule | "new" | null>(null);
  const [remove, setRemove] = useState<Rule | null>(null);
  const [days, setDays] = useState(30);
  const [cleanup, setCleanup] = useState(false);
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const refresh = () => setTick((v) => v + 1);
  const params = new URLSearchParams({
    page: String(page),
    q,
    ...(tab === "logs" ? { node_id: node, user_id: user, action } : {}),
  });
  const path = `/detection/${tab}?${params}`;
  useEffect(() => {
    let active = true;
    const load = () =>
      api<Page<Rule | Hit>>(path)
        .then((v) => {
          if (active) {
            setData(v);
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
  }, [path, revision, tick]);
  async function mutate(run: () => Promise<unknown>) {
    setBusy(true);
    setError("");
    try {
      await run();
      setRemove(null);
      setCleanup(false);
      refresh();
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  function changeTab(value: string) {
    setTab(value);
    setPage(1);
    setQ("");
    setData({ items: [], total: 0, page: 1, page_size: 20 });
    setError("");
  }
  const nodeName = (id: number) =>
    nodes.find((n) => n.id === id)?.name || `节点 #${id}`;
  return (
    <>
      <DetectionHealth
        node={tab === "logs" ? node : ""}
        revision={revision + tick}
      />
      <section className="card">
        <div className="table-tools detection-tools">
          <div className="heading-actions">
            <button
              className={`button ${tab === "rules" ? "primary" : ""}`}
              onClick={() => changeTab("rules")}
            >
              规则管理
            </button>
            <button
              className={`button ${tab === "logs" ? "primary" : ""}`}
              onClick={() => changeTab("logs")}
            >
              命中日志
            </button>
          </div>
          {tab === "rules" && (
            <button className="button primary" onClick={() => setForm("new")}>
              新建规则
            </button>
          )}
        </div>
        <p className="notice">
          匹配连接目标的域名或 IP，不读取 HTTPS
          路径和正文。域名识别受节点嗅探结果影响；命中次数为已上报的匹配连接次数。
        </p>
        <div className="table-tools detection-tools">
          <input
            aria-label="搜索审计记录"
            placeholder={
              tab === "rules" ? "搜索规则名称" : "搜索规则名称或目标"
            }
            value={q}
            onChange={(e) => {
              setQ(e.target.value);
              setPage(1);
            }}
          />
          {tab === "logs" && (
            <>
              <select
                aria-label="筛选命中节点"
                value={node}
                onChange={(e) => {
                  setNode(e.target.value);
                  setPage(1);
                }}
              >
                <option value="">全部节点</option>
                {nodes.map((n) => (
                  <option key={n.id} value={n.id}>
                    {n.name}
                  </option>
                ))}
              </select>
              <input
                aria-label="筛选命中用户 ID"
                type="number"
                min="1"
                placeholder="用户 ID"
                value={user}
                onChange={(e) => {
                  setUser(e.target.value);
                  setPage(1);
                }}
              />
              <select
                aria-label="筛选命中动作"
                value={action}
                onChange={(e) => {
                  setAction(e.target.value);
                  setPage(1);
                }}
              >
                <option value="">全部动作</option>
                <option value="block">拦截并记录</option>
                <option value="log">仅记录</option>
              </select>
            </>
          )}
        </div>
        {error && (
          <div className="error-box" role="alert">
            {error}
          </div>
        )}
        {notice && (
          <p role="status" className="notice">
            {notice}
          </p>
        )}
        <div className="table-scroll">
          <table>
            <thead>
              <tr>
                {(tab === "rules"
                  ? ["规则", "匹配方式 / 内容", "动作", "范围", "状态", "操作"]
                  : [
                      "目标",
                      "规则",
                      "用户 / 节点",
                      "动作",
                      "次数",
                      "首次 / 最近命中",
                    ]
                ).map((h) => (
                  <th key={h}>{h}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {data.items.map((item) => {
                if (tab === "rules") {
                  const r = item as Rule;
                  return (
                    <tr key={r.id}>
                      <td>
                        <strong>{r.name}</strong>
                        <br />
                        <small>#{r.id}</small>
                      </td>
                      <td>
                        {kinds[r.match_type]}
                        <br />
                        <code>{r.value}</code>
                      </td>
                      <td>{r.action === "block" ? "拦截并记录" : "仅记录"}</td>
                      <td>{r.node_id ? nodeName(r.node_id) : "全部节点"}</td>
                      <td>
                        <button
                          className="button small"
                          disabled={busy}
                          onClick={() =>
                            void mutate(() =>
                              api(`/detection/rules/${r.id}`, "PUT", {
                                ...input(r),
                                enabled: !r.enabled,
                              }),
                            )
                          }
                        >
                          {r.enabled ? "已启用" : "已停用"}
                        </button>
                      </td>
                      <td>
                        <div className="heading-actions">
                          <button
                            className="button small"
                            onClick={() => setForm(r)}
                          >
                            编辑
                          </button>
                          <button
                            className="button small danger"
                            onClick={() => setRemove(r)}
                          >
                            删除
                          </button>
                        </div>
                      </td>
                    </tr>
                  );
                }
                const h = item as Hit;
                return (
                  <tr key={h.id}>
                    <td>
                      <code>{h.destination || "旧版节点未上报目标"}</code>
                    </td>
                    <td>
                      {h.rule_name}
                      <small>#{h.rule_id}</small>
                    </td>
                    <td>
                      用户 #{h.user_id}
                      <br />
                      {nodeName(h.node_id)}
                    </td>
                    <td>{h.action === "block" ? "拦截并记录" : "仅记录"}</td>
                    <td>{h.count}</td>
                    <td>
                      {date(h.first_seen)}
                      <br />
                      {date(h.last_seen)}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
        {!data.items.length && (
          <div className="empty">
            <h3>{tab === "rules" ? "暂无审计规则" : "暂无命中日志"}</h3>
            <p>
              {tab === "rules"
                ? "创建规则后，节点将在下一次同步时应用。"
                : "节点匹配规则并上报后，将在这里显示。"}
            </p>
          </div>
        )}
        <div className="pagination">
          <span>共 {data.total} 条</span>
          <div>
            <button
              className="button small"
              disabled={page === 1}
              onClick={() => setPage(page - 1)}
            >
              上一页
            </button>
            <span>第 {page} 页</span>
            <button
              className="button small"
              disabled={page * 20 >= data.total}
              onClick={() => setPage(page + 1)}
            >
              下一页
            </button>
          </div>
        </div>
        {tab === "logs" && (
          <div className="table-tools detection-tools">
            <label>
              保留天数{" "}
              <input
                aria-label="日志保留天数"
                type="number"
                min="1"
                max="3650"
                value={days}
                onChange={(e) => setDays(+e.target.value)}
              />
            </label>
            <button
              className="button danger"
              disabled={busy || days < 1 || days > 3650}
              onClick={() => setCleanup(true)}
            >
              全局清理旧日志
            </button>
            <span className="subtle">按接收时间清理，每次最多 5000 条。</span>
          </div>
        )}
        {remove && (
          <div className="notice">
            删除“{remove.name}”？历史命中记录会保留。
            <button
              className="button danger"
              disabled={busy}
              onClick={() =>
                void mutate(() =>
                  api(`/detection/rules/${remove.id}`, "DELETE"),
                )
              }
            >
              确认删除规则
            </button>
            <button className="button" onClick={() => setRemove(null)}>
              取消
            </button>
          </div>
        )}
        {cleanup && (
          <div className="notice">
            确认删除所有节点 {days} 天前接收的日志？
            <button
              className="button danger"
              disabled={busy}
              onClick={() =>
                void mutate(async () => {
                  const r = await api<{ deleted: number }>(
                    "/detection/logs/cleanup",
                    "POST",
                    { days },
                  );
                  setNotice(`已清理 ${r.deleted} 条日志。`);
                })
              }
            >
              确认清理
            </button>
            <button className="button" onClick={() => setCleanup(false)}>
              取消
            </button>
          </div>
        )}
      </section>
      <DetectionRetention revision={revision} />
      {form && (
        <RuleForm
          rule={form === "new" ? null : form}
          nodes={nodes}
          close={() => setForm(null)}
          saved={() => {
            setForm(null);
            refresh();
          }}
        />
      )}
    </>
  );
}
function RuleForm({
  rule,
  nodes,
  close,
  saved,
}: {
  rule: Rule | null;
  nodes: Node[];
  close: () => void;
  saved: () => void;
}) {
  const [form, setForm] = useState<RuleInput>(
    rule ? input(rule) : { ...empty },
  );
  const [destination, setDestination] = useState("tcp:example.com:443");
  const [test, setTest] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const dialog = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const el = dialog.current!;
    el.showModal();
    return () => el.close();
  }, []);
  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await api(
        `/detection/rules${rule ? `/${rule.id}` : ""}`,
        rule ? "PUT" : "POST",
        form,
      );
      saved();
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  async function tryRule() {
    setBusy(true);
    setTest("");
    setError("");
    try {
      const r = await api<{ matched: boolean }>("/detection/test", "POST", {
        match_type: form.match_type,
        value: form.value,
        action: form.action,
        destination,
      });
      setTest(r.matched ? "匹配成功" : "未匹配");
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <dialog
      ref={dialog}
      onCancel={close}
      aria-label={rule ? "编辑审计规则" : "新建审计规则"}
    >
      <div className="modal-head">
        <h2>{rule ? "编辑审计规则" : "新建审计规则"}</h2>
        <button className="button" onClick={close}>
          关闭
        </button>
      </div>
      <form onSubmit={submit}>
        <div className="modal-body">
          {error && (
            <div role="alert" className="error-box">
              {error}
            </div>
          )}
          <Field label="规则名称">
            <input
              required
              maxLength={100}
              value={form.name}
              onChange={(e) => setForm({ ...form, name: e.target.value })}
            />
          </Field>
          <Field label="匹配方式">
            <select
              value={form.match_type}
              onChange={(e) => {
                setForm({ ...form, match_type: e.target.value });
                setTest("");
              }}
            >
              {Object.entries(kinds).map(([v, l]) => (
                <option key={v} value={v}>
                  {l}
                </option>
              ))}
            </select>
          </Field>
          <Field
            label="匹配内容"
            hint={
              form.match_type === "regex"
                ? "Go 正则；匹配 tcp:域名:端口 / udp:[IPv6]:端口，最多 4096 字节"
                : "填写域名、IP 或网段，不填写 URL、端口或路径"
            }
          >
            <input
              required
              maxLength={4096}
              value={form.value}
              onChange={(e) => {
                setForm({ ...form, value: e.target.value });
                setTest("");
              }}
            />
          </Field>
          <Field label="命中动作">
            <select
              value={form.action}
              onChange={(e) => setForm({ ...form, action: e.target.value })}
            >
              <option value="block">拦截并记录</option>
              <option value="log">仅记录</option>
            </select>
          </Field>
          <Field label="生效节点">
            <select
              value={form.node_id}
              onChange={(e) => setForm({ ...form, node_id: +e.target.value })}
            >
              <option value={0}>全部节点</option>
              {nodes.map((n) => (
                <option key={n.id} value={n.id}>
                  {n.name}
                </option>
              ))}
            </select>
          </Field>
          <Field label="规则状态">
            <select
              value={form.enabled ? "on" : "off"}
              onChange={(e) =>
                setForm({ ...form, enabled: e.target.value === "on" })
              }
            >
              <option value="on">启用</option>
              <option value="off">停用</option>
            </select>
          </Field>
          <Field label="测试目标" hint="只检查匹配结果，不会发起网络连接">
            <input
              value={destination}
              onChange={(e) => {
                setDestination(e.target.value);
                setTest("");
              }}
            />
          </Field>
          <button
            type="button"
            className="button"
            disabled={busy}
            onClick={() => void tryRule()}
          >
            测试匹配
          </button>
          {test && <p role="status">{test}</p>}
        </div>
        <div className="modal-actions">
          <button type="button" className="button" onClick={close}>
            取消
          </button>
          <button className="button primary" disabled={busy}>
            {busy ? "处理中…" : "保存规则"}
          </button>
        </div>
      </form>
    </dialog>
  );
}

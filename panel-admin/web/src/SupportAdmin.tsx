import { useEffect, useState, type FormEvent } from "react";
import { api } from "./api";
import { Field } from "./FormField";
import { CommerceDialog, BillingPagination } from "./CommerceShared";
import { errorText, when } from "./commerce-api";
import { SupportTickets } from "./SupportTickets";
import {
  platforms,
  type Article,
  type ClientGuide,
  type Maintenance,
} from "./services-api";
import "./services.css";
type Kind = "help" | "clients" | "maintenance";
type Row = Article | ClientGuide | Maintenance;
type NodeOption = { id: number; name: string };
const paths = {
  help: "/help",
  clients: "/client-guides",
  maintenance: "/maintenance",
};
const titles = {
  help: "帮助文章",
  clients: "客户端与下载",
  maintenance: "维护公告",
};
export function SupportAdmin({
  notify,
  nodes,
}: {
  notify: (s: string) => void;
  nodes: NodeOption[];
}) {
  const [tab, setTab] = useState("tickets");
  return (
    <div className="billing-stack">
      <nav className="billing-tabs" aria-label="支持管理导航">
        {[
          ["tickets", "用户工单"],
          ["help", "帮助文章"],
          ["clients", "客户端与下载"],
          ["maintenance", "维护公告"],
        ].map(([id, name]) => (
          <button
            className={`button ${tab === id ? "active" : ""}`}
            key={id}
            aria-pressed={tab === id}
            onClick={() => setTab(id)}
          >
            {name}
          </button>
        ))}
      </nav>
      {tab === "tickets" ? (
        <SupportTickets admin notify={notify} />
      ) : (
        <ContentAdmin
          key={tab}
          kind={tab as Kind}
          notify={notify}
          nodes={nodes}
        />
      )}
    </div>
  );
}
function ContentAdmin({
  kind,
  notify,
  nodes,
}: {
  kind: Kind;
  notify: (s: string) => void;
  nodes: NodeOption[];
}) {
  const [rows, setRows] = useState<Row[]>([]),
    [total, setTotal] = useState(0),
    [page, setPage] = useState(1),
    [error, setError] = useState(""),
    [rev, setRev] = useState(0),
    [selected, setSelected] = useState<Row | "new" | null>(null);
  useEffect(() => {
    let active = true;
    api<{ items: Row[]; total?: number }>(`${paths[kind]}?page=${page}`)
      .then((d) => {
        if (active) {
          setRows(d.items);
          setTotal(d.total || d.items.length);
          setError("");
        }
      })
      .catch((e) => {
        if (active) setError(errorText(e));
      });
    return () => {
      active = false;
    };
  }, [kind, page, rev]);
  return (
    <div className="billing-stack">
      <div className="page-heading">
        <div>
          <span className="eyebrow">SUPPORT CONTENT</span>
          <h1>{titles[kind]}</h1>
          <p>
            {kind === "help"
              ? "按客户端和平台维护教程，草稿仅管理员可见。"
              : kind === "clients"
                ? "维护官方客户端下载地址、适用平台及导入方式。"
                : "发布全站或节点维护提示，用户只看到与自己相关的通知。"}
          </p>
        </div>
        <button className="button primary" onClick={() => setSelected("new")}>
          {kind === "help"
            ? "新建帮助文章"
            : kind === "clients"
              ? "添加客户端"
              : "新建维护公告"}
        </button>
      </div>
      {error && (
        <p className="error-box" role="alert">
          {error}
        </p>
      )}
      <section className="card billing-panel">
        <div className="table-scroll">
          <table className="billing-table">
            <thead>
              <tr>
                <th>{kind === "clients" ? "客户端" : "标题"}</th>
                <th>{kind === "maintenance" ? "时间与范围" : "分类与平台"}</th>
                <th>状态</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((row) => (
                <tr key={row.id}>
                  <td>
                    <strong>{"title" in row ? row.title : row.name}</strong>
                    {"client_key" in row && (
                      <small>{row.client_key || "通用"}</small>
                    )}
                  </td>
                  <td>
                    {"category" in row ? (
                      <>
                        {row.category} · {platforms[row.platform]}
                      </>
                    ) : "platforms" in row ? (
                      <>
                        {row.platforms
                          .split(",")
                          .map((p) => platforms[p] || p)
                          .join(" / ")}
                        <small>{row.format}</small>
                      </>
                    ) : (
                      <>
                        {row.node_id
                          ? nodes.find((n) => n.id === row.node_id)?.name ||
                            `节点 #${row.node_id}`
                          : "全站"}
                        <small>
                          {when(row.starts_at)} 至{" "}
                          {row.ends_at ? when(row.ends_at) : "另行通知"}
                        </small>
                      </>
                    )}
                  </td>
                  <td>
                    <span
                      className={`badge ${("published" in row ? row.published : row.enabled) ? "green" : "gray"}`}
                    >
                      {"published" in row
                        ? row.published
                          ? "已发布"
                          : "草稿"
                        : row.enabled
                          ? "已启用"
                          : "已停用"}
                    </span>
                  </td>
                  <td>
                    <button
                      className="button small"
                      onClick={() => setSelected(row)}
                    >
                      编辑
                      {kind === "help"
                        ? "文章"
                        : kind === "clients"
                          ? "客户端"
                          : "公告"}
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {!rows.length && <p className="billing-empty">暂无{titles[kind]}</p>}
        </div>
        {kind !== "clients" && (
          <BillingPagination total={total} page={page} change={setPage} />
        )}
      </section>
      {selected && (
        <ContentEditor
          key={selected === "new" ? "new" : selected.id}
          kind={kind}
          row={selected === "new" ? null : selected}
          nodes={nodes}
          close={() => setSelected(null)}
          saved={() => {
            setSelected(null);
            setRev((v) => v + 1);
            notify(`${titles[kind]}已保存`);
          }}
        />
      )}
    </div>
  );
}
function localDate(value: string) {
  const d = new Date(value);
  return new Date(d.getTime() - d.getTimezoneOffset() * 60000)
    .toISOString()
    .slice(0, 16);
}
function ContentEditor({
  kind,
  row,
  nodes,
  close,
  saved,
}: {
  kind: Kind;
  row: Row | null;
  nodes: NodeOption[];
  close: () => void;
  saved: () => void;
}) {
  const [form, setForm] = useState(() => ({
      id: 0,
      title: "",
      body: "",
      category: "客户端",
      platform: "all",
      client_key: "",
      name: "",
      platforms: "windows",
      format: "mihomo",
      import_scheme: "none",
      download_url: "",
      description: "",
      published: false,
      enabled: true,
      sort_order: 0,
      node_id: 0,
      starts_at: localDate(new Date().toISOString()),
      ends_at: "",
      ...row,
      ...(row && "starts_at" in row
        ? {
            starts_at: localDate(row.starts_at),
            ends_at: row.ends_at ? localDate(row.ends_at) : "",
          }
        : {}),
    })),
    [clients, setClients] = useState<ClientGuide[]>([]),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  useEffect(() => {
    if (kind !== "help") return;
    let active = true;
    api<{ items: ClientGuide[] }>("/client-guides")
      .then((d) => {
        if (active) setClients(d.items);
      })
      .catch((e) => {
        if (active) setError(errorText(e));
      });
    return () => {
      active = false;
    };
  }, [kind]);
  function set(key: string, value: string | boolean | number) {
    setForm((f) => ({ ...f, [key]: value }));
  }
  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      let payload: unknown;
      if (kind === "help") {
        const {
          title,
          category,
          client_key,
          platform,
          body,
          published,
          sort_order,
        } = form;
        payload = {
          title,
          category,
          client_key,
          platform,
          body,
          published,
          sort_order,
        };
      } else if (kind === "clients") {
        const {
          client_key,
          name,
          platforms,
          format,
          import_scheme,
          download_url,
          description,
          enabled,
          sort_order,
        } = form;
        payload = {
          client_key,
          name,
          platforms,
          format,
          import_scheme,
          download_url,
          description,
          enabled,
          sort_order,
        };
      } else {
        const { title, body, node_id, starts_at, ends_at, enabled } = form;
        payload = {
          title,
          body,
          node_id,
          starts_at: new Date(starts_at).toISOString(),
          ends_at: ends_at ? new Date(ends_at).toISOString() : null,
          enabled,
        };
      }
      await api(
        `${paths[kind]}${form.id ? `/${form.id}` : ""}`,
        form.id ? "PUT" : "POST",
        payload,
      );
      saved();
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <CommerceDialog
      title={`${row ? "编辑" : "新建"}${titles[kind]}`}
      close={close}
    >
      <form onSubmit={submit}>
        <div className="modal-body billing-stack">
          {error && (
            <p className="error-box" role="alert">
              {error}
            </p>
          )}
          {kind !== "clients" && (
            <Field label={kind === "help" ? "文章标题" : "维护标题"}>
              <input
                required
                maxLength={150}
                value={form.title}
                onChange={(e) => set("title", e.target.value)}
              />
            </Field>
          )}
          {kind === "help" && (
            <>
              <Field label="文章分类">
                <input
                  required
                  maxLength={50}
                  value={form.category}
                  onChange={(e) => set("category", e.target.value)}
                />
              </Field>
              <Field label="文章客户端">
                <select
                  value={form.client_key}
                  onChange={(e) => set("client_key", e.target.value)}
                >
                  <option value="">通用教程</option>
                  {clients.map((c) => (
                    <option key={c.id} value={c.client_key}>
                      {c.name}
                    </option>
                  ))}
                </select>
              </Field>
              <Field label="文章平台">
                <select
                  value={form.platform}
                  onChange={(e) => set("platform", e.target.value)}
                >
                  {Object.entries(platforms).map(([v, n]) => (
                    <option key={v} value={v}>
                      {n}
                    </option>
                  ))}
                </select>
              </Field>
              <Field label="教程正文" hint="纯文本，多步骤可换行书写。">
                <textarea
                  required
                  rows={10}
                  maxLength={30000}
                  value={form.body}
                  onChange={(e) => set("body", e.target.value)}
                />
              </Field>
              <label className="check-row">
                <input
                  type="checkbox"
                  checked={form.published}
                  onChange={(e) => set("published", e.target.checked)}
                />
                发布文章
              </label>
            </>
          )}
          {kind === "clients" && (
            <>
              <Field
                label="客户端标识"
                hint="小写英文、数字或连字符，保存后不可修改。"
              >
                <input
                  required
                  disabled={!!form.id}
                  maxLength={40}
                  value={form.client_key}
                  onChange={(e) => set("client_key", e.target.value)}
                />
              </Field>
              <Field label="客户端名称">
                <input
                  required
                  maxLength={100}
                  value={form.name}
                  onChange={(e) => set("name", e.target.value)}
                />
              </Field>
              <fieldset className="billing-node-field">
                <legend>适用平台</legend>
                <div className="billing-actions">
                  {Object.entries(platforms).map(([v, n]) => (
                    <label key={v} className="check-row">
                      <input
                        type="checkbox"
                        checked={form.platforms.split(",").includes(v)}
                        onChange={(e) => {
                          const values = new Set(
                            form.platforms.split(",").filter(Boolean),
                          );
                          if (e.target.checked) values.add(v);
                          else values.delete(v);
                          set("platforms", [...values].join(","));
                        }}
                      />
                      {n}
                    </label>
                  ))}
                </div>
              </fieldset>
              <Field label="客户端订阅格式">
                <select
                  value={form.format}
                  onChange={(e) => set("format", e.target.value)}
                >
                  {[
                    "mihomo",
                    "clash",
                    "singbox",
                    "base64",
                    "links",
                    "xray",
                    "v2rayjson",
                    "v2ray",
                    "trojan",
                    "ss",
                    "sip002",
                    "sip008",
                    "json",
                  ].map((v) => (
                    <option key={v}>{v}</option>
                  ))}
                </select>
              </Field>
              <Field label="一键导入方式">
                <select
                  value={form.import_scheme}
                  onChange={(e) => set("import_scheme", e.target.value)}
                >
                  <option value="none">手动复制链接</option>
                  <option value="clash">Clash / Clash Verge</option>
                  <option value="flclash">FlClash</option>
                  <option value="sing-box">sing-box</option>
                </select>
              </Field>
              <Field label="官方客户端下载地址">
                <input
                  required
                  type="url"
                  value={form.download_url}
                  onChange={(e) => set("download_url", e.target.value)}
                />
              </Field>
              <Field label="客户端安装指引">
                <textarea
                  maxLength={2000}
                  rows={4}
                  value={form.description}
                  onChange={(e) => set("description", e.target.value)}
                />
              </Field>
              <label className="check-row">
                <input
                  type="checkbox"
                  checked={form.enabled}
                  onChange={(e) => set("enabled", e.target.checked)}
                />
                启用客户端展示
              </label>
            </>
          )}
          {kind === "maintenance" && (
            <>
              <Field label="维护范围">
                <select
                  value={form.node_id}
                  onChange={(e) => set("node_id", Number(e.target.value))}
                >
                  <option value={0}>全站</option>
                  {nodes.map((n) => (
                    <option key={n.id} value={n.id}>
                      {n.name}
                    </option>
                  ))}
                </select>
              </Field>
              <Field label="维护开始时间">
                <input
                  type="datetime-local"
                  required
                  value={form.starts_at}
                  onChange={(e) => set("starts_at", e.target.value)}
                />
              </Field>
              <Field label="维护结束时间" hint="留空表示另行通知。">
                <input
                  type="datetime-local"
                  value={form.ends_at || ""}
                  onChange={(e) => set("ends_at", e.target.value)}
                />
              </Field>
              <Field label="维护说明">
                <textarea
                  rows={6}
                  maxLength={8000}
                  value={form.body}
                  onChange={(e) => set("body", e.target.value)}
                />
              </Field>
              <p className="notice">
                公告只作提示，不会自动停用节点。用户可看到当前维护和未来 7
                天内的计划。
              </p>
              <label className="check-row">
                <input
                  type="checkbox"
                  checked={form.enabled}
                  onChange={(e) => set("enabled", e.target.checked)}
                />
                启用维护公告
              </label>
            </>
          )}
          {kind !== "maintenance" && (
            <Field label="展示排序">
              <input
                type="number"
                min={-100000}
                max={100000}
                value={form.sort_order}
                onChange={(e) => set("sort_order", Number(e.target.value))}
              />
            </Field>
          )}
        </div>
        <div className="modal-actions">
          <button className="button primary" disabled={busy}>
            {busy
              ? "正在保存…"
              : kind === "help"
                ? "保存帮助文章"
                : kind === "clients"
                  ? "保存客户端"
                  : "保存维护公告"}
          </button>
        </div>
      </form>
    </CommerceDialog>
  );
}

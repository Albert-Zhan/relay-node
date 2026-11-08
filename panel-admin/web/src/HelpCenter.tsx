import { useEffect, useState } from "react";
import { Field } from "./FormField";
import { CommerceDialog, BillingPagination } from "./CommerceShared";
import { errorText, type Listing } from "./commerce-api";
import {
  platforms,
  currentPlatform,
  importLink,
  publicGet,
  type Article,
  type ClientGuide,
} from "./services-api";
import "./services.css";
export function HelpCenter() {
  const [clients, setClients] = useState<ClientGuide[]>([]),
    [platform, setPlatform] = useState(currentPlatform),
    [client, setClient] = useState(
      () => new URLSearchParams(location.search).get("client") || "",
    ),
    [query, setQuery] = useState(""),
    [search, setSearch] = useState(""),
    [page, setPage] = useState(1),
    [data, setData] = useState<Listing<Article>>({
      items: [],
      total: 0,
      page: 1,
      page_size: 20,
    }),
    [selected, setSelected] = useState<Article | null>(null),
    [error, setError] = useState("");
  useEffect(() => {
    let active = true;
    publicGet<{ items: ClientGuide[] }>("/clients")
      .then((d) => {
        if (active) setClients(d.items);
      })
      .catch((e) => {
        if (active) setError(errorText(e));
      });
    return () => {
      active = false;
    };
  }, []);
  useEffect(() => {
    let active = true;
    publicGet<Listing<Article>>(
      `/help?platform=${platform}&client_key=${encodeURIComponent(client)}&q=${encodeURIComponent(search)}&page=${page}`,
    )
      .then((d) => {
        if (active) {
          setData(d);
          setError("");
        }
      })
      .catch((e) => {
        if (active) setError(errorText(e));
      });
    return () => {
      active = false;
    };
  }, [platform, client, search, page]);
  async function open(id: number) {
    setError("");
    try {
      setSelected(await publicGet<Article>(`/help/${id}`));
    } catch (e) {
      setError(errorText(e));
    }
  }
  return (
    <div className="billing-stack">
      <div className="page-heading">
        <div>
          <span className="eyebrow">HELP & CLIENTS</span>
          <h1>帮助中心</h1>
          <p>按系统和客户端查看安装、导入与使用教程。</p>
        </div>
        <a className="button" href="/user#/tickets">
          联系工单支持
        </a>
      </div>
      {error && (
        <p className="error-box" role="alert">
          {error}
        </p>
      )}
      <section className="card billing-panel">
        <form
          className="services-filter"
          onSubmit={(e) => {
            e.preventDefault();
            setSearch(query);
            setPage(1);
          }}
        >
          <Field label="使用平台">
            <select
              value={platform}
              onChange={(e) => {
                setPlatform(e.target.value);
                setPage(1);
              }}
            >
              {Object.entries(platforms).map(([id, n]) => (
                <option key={id} value={id}>
                  {n}
                </option>
              ))}
            </select>
          </Field>
          <Field label="教程客户端">
            <select
              value={client}
              onChange={(e) => {
                setClient(e.target.value);
                setPage(1);
              }}
            >
              <option value="">全部客户端</option>
              {clients.map((c) => (
                <option value={c.client_key} key={c.id}>
                  {c.name}
                </option>
              ))}
            </select>
          </Field>
          <Field label="搜索帮助">
            <input value={query} onChange={(e) => setQuery(e.target.value)} />
          </Field>
          <button className="button primary">搜索教程</button>
        </form>
      </section>
      <div className="services-client-grid">
        {clients
          .filter(
            (c) =>
              (!client || c.client_key === client) &&
              (platform === "all" ||
                c.platforms
                  .split(",")
                  .some((p) => p === platform || p === "all")),
          )
          .map((c) => (
            <article className="card services-client-card" key={c.id}>
              <span className="eyebrow">
                {c.platforms
                  .split(",")
                  .map((p) => platforms[p])
                  .join(" · ")}
              </span>
              <h2>{c.name}</h2>
              <p>{c.description}</p>
              <a
                className="button"
                href={c.download_url}
                target="_blank"
                rel="noopener noreferrer"
              >
                官方客户端下载
              </a>
              <button
                className="button"
                onClick={() => {
                  setClient(c.client_key);
                  setPage(1);
                }}
              >
                查看对应教程
              </button>
            </article>
          ))}
      </div>
      <section className="card billing-panel billing-stack">
        <h2>教程与常见问题</h2>
        <div className="services-list">
          {data.items.map((a) => (
            <button
              className="services-list-button"
              key={a.id}
              onClick={() => open(a.id)}
            >
              <small>
                {a.category} · {platforms[a.platform] || a.platform}
              </small>
              <strong>{a.title}</strong>
            </button>
          ))}
          {!data.items.length && (
            <p className="billing-empty">
              没有匹配教程，可调整筛选或提交工单。
            </p>
          )}
        </div>
        <BillingPagination total={data.total} page={page} change={setPage} />
      </section>
      {selected && (
        <CommerceDialog title={selected.title} close={() => setSelected(null)}>
          <div className="modal-body">
            <p className="services-article">{selected.body}</p>
          </div>
        </CommerceDialog>
      )}
    </div>
  );
}
export function ClientAccess({
  url,
  format,
  enabled,
  selectFormat,
  formats,
  name,
  info,
}: {
  url: string;
  format: string;
  enabled: boolean;
  selectFormat: (f: string) => void;
  formats: { id: string; compatible_nodes: number }[];
  name: string;
  info: boolean;
}) {
  const [clients, setClients] = useState<ClientGuide[]>([]),
    [platform, setPlatform] = useState(currentPlatform),
    [clientKey, setClientKey] = useState(""),
    [error, setError] = useState(""),
    [showQR, setShowQR] = useState(false);
  useEffect(() => {
    let active = true;
    publicGet<{ items: ClientGuide[] }>("/clients")
      .then((d) => {
        if (active) setClients(d.items);
      })
      .catch((e) => {
        if (active) setError(errorText(e));
      });
    return () => {
      active = false;
    };
  }, []);
  const visible = clients.filter(
      (c) =>
        platform === "all" ||
        c.platforms.split(",").some((p) => p === platform || p === "all"),
    ),
    client = visible.find((c) => c.client_key === clientKey),
    compatible = client
      ? formats.find((f) => f.id === client.format)?.compatible_nodes || 0
      : 0,
    link = client ? importLink(client.import_scheme, url, name) : "";
  return (
    <section className="services-client-access">
      <h3>客户端接入</h3>
      {error && (
        <p className="error-box" role="alert">
          {error}
        </p>
      )}
      <div className="services-filter">
        <Field label="客户端平台">
          <select
            value={platform}
            onChange={(e) => {
              setPlatform(e.target.value);
              setClientKey("");
            }}
          >
            {Object.entries(platforms).map(([v, n]) => (
              <option key={v} value={v}>
                {n}
              </option>
            ))}
          </select>
        </Field>
        <Field label="目标客户端">
          <select
            value={clientKey}
            onChange={(e) => {
              setClientKey(e.target.value);
              const c = clients.find((c) => c.client_key === e.target.value);
              if (c) selectFormat(c.format);
            }}
          >
            <option value="">请选择客户端</option>
            {visible.map((c) => (
              <option key={c.id} value={c.client_key}>
                {c.name}
              </option>
            ))}
          </select>
        </Field>
      </div>
      {client && (
        <>
          <p>{client.description}</p>
          <div className="billing-actions">
            <a
              className="button"
              href={client.download_url}
              target="_blank"
              rel="noopener noreferrer"
            >
              下载 {client.name}
            </a>
            <a
              className="button"
              href={`/guide?client=${encodeURIComponent(client.client_key)}`}
              target="_blank"
              rel="noopener noreferrer"
            >
              查看安装与导入教程
            </a>
            {format !== client.format ? (
              <button
                className="button"
                onClick={() => selectFormat(client.format)}
              >
                使用客户端对应格式
              </button>
            ) : link && enabled && compatible > 0 ? (
              <a className="button primary" href={link}>
                一键导入 {client.name}
              </a>
            ) : (
              <span className="notice">
                {compatible === 0
                  ? "当前格式暂无兼容节点，请先确认服务和节点权限。"
                  : client.import_scheme === "none"
                    ? "此客户端请手动复制订阅链接导入。"
                    : "请先启用订阅。"}
              </span>
            )}
          </div>
          <p className="subtle">
            需要先安装客户端。一键导入未能唤起应用时，可手动复制上方订阅链接。客户端能力以订阅兼容提示为准。
          </p>
        </>
      )}
      <div className="billing-actions">
        <button
          className="button"
          disabled={!enabled}
          onClick={() => setShowQR((v) => !v)}
        >
          {showQR ? "收起订阅二维码" : "显示订阅二维码"}
        </button>
        {enabled && url && (
          <a
            className="button"
            href={url}
            target="_blank"
            rel="noopener noreferrer"
          >
            下载当前格式配置
          </a>
        )}
      </div>
      {showQR && enabled && (
        <>
          <img
            className="services-qr"
            width="240"
            height="240"
            key={url}
            src={`/api/user/subscription/qr?format=${encodeURIComponent(format)}&info=${info ? "1" : "0"}`}
            alt="当前订阅格式二维码"
          />
          <p className="subtle">
            二维码与当前格式链接一致，包含你的订阅凭据，请勿公开分享。
          </p>
        </>
      )}
    </section>
  );
}

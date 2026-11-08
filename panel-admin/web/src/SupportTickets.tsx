import { useEffect, useState, type FormEvent } from "react";
import { api } from "./api";
import { userApi } from "./portal-api";
import { Field } from "./FormField";
import { CommerceDialog, BillingPagination } from "./CommerceShared";
import { errorText, when, type Listing } from "./commerce-api";
import { useVisibleRefresh } from "./PaymentCheckout";
import {
  ticketStates,
  ticketCategories,
  type Ticket,
  type Thread,
} from "./services-api";
import "./services.css";
export function SupportTickets({
  admin = false,
  notify,
}: {
  admin?: boolean;
  notify: (s: string) => void;
}) {
  const [data, setData] = useState<Listing<Ticket>>({
      items: [],
      total: 0,
      page: 1,
      page_size: 20,
    }),
    [page, setPage] = useState(1),
    [filter, setFilter] = useState(""),
    [error, setError] = useState(""),
    [selected, setSelected] = useState(0),
    [creating, setCreating] = useState(false),
    [rev, setRev] = useState(0),
    [userFilter, setUserFilter] = useState(""),
    tick = useVisibleRefresh(30000);
  const request = admin ? api : userApi,
    path = admin ? "/support/tickets" : "/tickets";
  useEffect(() => {
    let active = true;
    request<Listing<Ticket>>(
      `${path}?page=${page}&status=${filter}${admin && userFilter ? `&user_id=${encodeURIComponent(userFilter)}` : ""}`,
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
  }, [path, admin, page, filter, rev, tick, userFilter]);
  return (
    <div className="billing-stack">
      <div className="page-heading">
        <div>
          <span className="eyebrow">SUPPORT DESK</span>
          <h1>{admin ? "用户工单" : "我的工单"}</h1>
          <p>
            {admin
              ? "查看用户问题、回复并跟进处理状态。"
              : "描述遇到的问题，客服回复后可在这里继续沟通。"}
          </p>
        </div>
        {!admin && (
          <button className="button primary" onClick={() => setCreating(true)}>
            提交工单
          </button>
        )}
      </div>
      <section className="card billing-panel billing-stack">
        <div className="services-filter">
          <Field label="工单状态">
            <select
              value={filter}
              onChange={(e) => {
                setFilter(e.target.value);
                setPage(1);
              }}
            >
              <option value="">全部工单</option>
              {Object.entries(ticketStates).map(([v, n]) => (
                <option key={v} value={v}>
                  {n}
                </option>
              ))}
            </select>
          </Field>
          {admin && (
            <Field label="工单用户编号">
              <input
                type="number"
                min="1"
                value={userFilter}
                onChange={(e) => {
                  setUserFilter(e.target.value);
                  setPage(1);
                }}
              />
            </Field>
          )}
          <button className="button" onClick={() => setRev((v) => v + 1)}>
            刷新工单
          </button>
        </div>
        {error && (
          <p role="alert" className="error-box">
            {error}
          </p>
        )}
        <div className="services-list">
          {data.items.map((t) => (
            <button
              className="services-list-button"
              key={t.id}
              onClick={() => setSelected(t.id)}
            >
              <div className="services-list-meta">
                <span
                  className={`badge ${t.status === "closed" ? "gray" : t.status === "waiting_user" ? "green" : "blue"}`}
                >
                  {ticketStates[t.status]}
                </span>
                <small>
                  #{t.id} · {ticketCategories[t.category]}{" "}
                  {admin && ` · 用户 #${t.user_id}`}
                </small>
              </div>
              <strong>{t.subject}</strong>
              <small>最近更新 {when(t.updated_at)}</small>
            </button>
          ))}
          {!data.items.length && <p className="billing-empty">暂无工单</p>}
        </div>
        <BillingPagination total={data.total} page={page} change={setPage} />
      </section>
      {creating && (
        <NewTicket
          close={() => setCreating(false)}
          created={(id) => {
            setCreating(false);
            setSelected(id);
            setRev((v) => v + 1);
            notify("工单已提交");
          }}
        />
      )}
      {selected > 0 && (
        <TicketThread
          key={selected}
          id={selected}
          admin={admin}
          close={() => setSelected(0)}
          changed={() => setRev((v) => v + 1)}
          notify={notify}
        />
      )}
    </div>
  );
}
function NewTicket({
  close,
  created,
}: {
  close: () => void;
  created: (id: number) => void;
}) {
  const [subject, setSubject] = useState(""),
    [category, setCategory] = useState("technical"),
    [body, setBody] = useState(""),
    [key, setKey] = useState(() => crypto.randomUUID()),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const row = await userApi<Ticket>("/tickets", "POST", {
        subject,
        category,
        body,
        request_id: key,
      });
      created(row.id);
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <CommerceDialog title="提交工单" close={close}>
      <form onSubmit={submit}>
        <div className="modal-body billing-stack">
          {error && (
            <p className="error-box" role="alert">
              {error}
            </p>
          )}
          <Field label="问题标题">
            <input
              required
              maxLength={150}
              value={subject}
              onChange={(e) => {
                setSubject(e.target.value);
                setKey(crypto.randomUUID());
              }}
            />
          </Field>
          <Field label="问题分类">
            <select
              value={category}
              onChange={(e) => {
                setCategory(e.target.value);
                setKey(crypto.randomUUID());
              }}
            >
              {Object.entries(ticketCategories).map(([v, n]) => (
                <option key={v} value={v}>
                  {n}
                </option>
              ))}
            </select>
          </Field>
          <Field
            label="问题描述"
            hint="请说明客户端、系统、发生时间和错误提示；不要填写密码、恢复码或完整订阅链接。"
          >
            <textarea
              required
              rows={7}
              maxLength={8000}
              value={body}
              onChange={(e) => {
                setBody(e.target.value);
                setKey(crypto.randomUUID());
              }}
            />
          </Field>
          <p className="subtle">
            每小时最多提交 5 张工单，最多保留 10 张未关闭工单。
          </p>
        </div>
        <div className="modal-actions">
          <button className="button primary" disabled={busy}>
            {busy ? "正在提交…" : "确认提交工单"}
          </button>
        </div>
      </form>
    </CommerceDialog>
  );
}
function TicketThread({
  id,
  admin,
  close,
  changed,
  notify,
}: {
  id: number;
  admin: boolean;
  close: () => void;
  changed: () => void;
  notify: (s: string) => void;
}) {
  const [data, setData] = useState<Thread | null>(null),
    [body, setBody] = useState(""),
    [key, setKey] = useState(() => crypto.randomUUID()),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false),
    tick = useVisibleRefresh(30000);
  const request = admin ? api : userApi,
    path = `${admin ? "/support/tickets" : "/tickets"}/${id}`;
  useEffect(() => {
    let active = true;
    request<Thread>(path)
      .then((d) => {
        if (active)
          setData((old) =>
            old
              ? {
                  ...d,
                  messages: [
                    ...new Map(
                      [...old.messages, ...d.messages].map((m) => [m.id, m]),
                    ).values(),
                  ].sort((a, b) => a.id - b.id),
                  has_more:
                    old.messages.length > 50 ? old.has_more : d.has_more,
                }
              : d,
          );
      })
      .catch((e) => {
        if (active) setError(errorText(e));
      });
    return () => {
      active = false;
    };
  }, [path, tick]);
  async function action(kind: string) {
    setBusy(true);
    setError("");
    try {
      setData(
        await request<Thread>(
          `${path}/${kind}`,
          "POST",
          kind === "reply" ? { body, request_id: key } : {},
        ),
      );
      if (kind === "reply") {
        setBody("");
        setKey(crypto.randomUUID());
      }
      changed();
      notify(
        kind === "reply"
          ? "回复已发送"
          : kind === "close"
            ? "工单已关闭"
            : "工单已重新打开",
      );
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  async function older() {
    if (!data?.messages.length) return;
    setBusy(true);
    setError("");
    try {
      const older = await request<Thread>(
        `${path}?before_id=${data.messages[0].id}`,
      );
      setData({
        ...data,
        messages: [...older.messages, ...data.messages],
        has_more: older.has_more,
      });
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <CommerceDialog
      title={data ? `工单 #${id} · ${data.ticket.subject}` : "正在读取工单"}
      close={close}
    >
      <div className="modal-body billing-stack">
        {error && (
          <p className="error-box" role="alert">
            {error}
          </p>
        )}
        {data && (
          <>
            <div className="services-list-meta">
              <span className="badge blue">
                {ticketStates[data.ticket.status]}
              </span>
              <span>{ticketCategories[data.ticket.category]}</span>
              <small>创建于 {when(data.ticket.created_at)}</small>
            </div>
            {data.has_more && (
              <button className="button" disabled={busy} onClick={older}>
                加载更早回复
              </button>
            )}
            <div className="services-list" aria-label="工单对话">
              {data.messages.map((m) => (
                <article
                  className={`services-message ${m.sender_kind === "admin" ? "staff" : ""}`}
                  key={m.id}
                >
                  <header>
                    <strong>
                      {m.sender_kind === "admin"
                        ? "客服"
                        : admin
                          ? `用户 #${data.ticket.user_id}`
                          : "我"}
                    </strong>
                    <small>{when(m.created_at)}</small>
                  </header>
                  <p>{m.body}</p>
                </article>
              ))}
            </div>
            {data.ticket.status !== "closed" ? (
              <form
                className="billing-stack"
                onSubmit={(e) => {
                  e.preventDefault();
                  void action("reply");
                }}
              >
                <Field label="回复内容">
                  <textarea
                    required
                    maxLength={8000}
                    rows={5}
                    value={body}
                    onChange={(e) => {
                      setBody(e.target.value);
                      setKey(crypto.randomUUID());
                    }}
                  />
                </Field>
                <button className="button primary" disabled={busy}>
                  {busy ? "正在发送…" : "发送回复"}
                </button>
              </form>
            ) : (
              <p className="notice">工单已关闭。需要继续沟通时可以重新打开。</p>
            )}
          </>
        )}
      </div>
      {data && (
        <div className="modal-actions">
          <button
            className="button"
            disabled={busy}
            onClick={() =>
              action(data.ticket.status === "closed" ? "reopen" : "close")
            }
          >
            {data.ticket.status === "closed" ? "重新打开工单" : "关闭工单"}
          </button>
        </div>
      )}
    </CommerceDialog>
  );
}

import { useEffect, useState, type FormEvent } from "react";
import { api } from "./api";
import { Field } from "./FormField";
import { CommerceDialog } from "./CommerceShared";
import { errorText, when } from "./commerce-api";
import "./messaging.css";
type Group = {
  id: number;
  chat_id: number;
  title: string;
  enabled: boolean;
  quiet: boolean;
  welcome_enabled: boolean;
  welcome_text: string;
  approve_join_requests: boolean;
  require_binding: boolean;
  require_active: boolean;
  kick_on_unbind: boolean;
  kick_on_expired: boolean;
  reject_bots: boolean;
  delete_links: boolean;
  blocked_terms: string;
  admin_commands: boolean;
  announcements: boolean;
  version: number;
  last_checked_at?: string | null;
  last_error?: string;
};
type Status = {
  telegram_enabled: boolean;
  mail_enabled: boolean;
  bot_username: string;
  webhook_url: string;
  pending: number;
  failed: number;
};
const blank: Group = {
  id: 0,
  chat_id: 0,
  title: "",
  enabled: true,
  quiet: true,
  welcome_enabled: false,
  welcome_text: "",
  approve_join_requests: false,
  require_binding: false,
  require_active: false,
  kick_on_unbind: false,
  kick_on_expired: false,
  reject_bots: false,
  delete_links: false,
  blocked_terms: "",
  admin_commands: false,
  announcements: false,
  version: 1,
};
const states: Record<string, string> = {
  pending: "等待发送",
  sending: "发送中",
  sent: "已发送",
  failed: "失败",
  cancelled: "已取消",
  expanded: "已生成任务",
  success: "成功",
  skipped: "已跳过",
};
export function MessagingAdmin({
  notify,
  nodes,
}: {
  notify: (s: string) => void;
  nodes: { id: number; name: string }[];
}) {
  const [tab, setTab] = useState("overview"),
    [rev, setRev] = useState(0),
    [error, setError] = useState(""),
    [status, setStatus] = useState<Status | null>(null),
    [groups, setGroups] = useState<Group[]>([]),
    [edit, setEdit] = useState<Group | null>(null),
    [busy, setBusy] = useState(false),
    [result, setResult] = useState<Record<string, unknown> | null>(null);
  useEffect(() => {
    let live = true;
    Promise.all([
      api<Status>("/messaging"),
      api<{ items: Group[] }>("/messaging/groups"),
    ])
      .then(([s, g]) => {
        if (live) {
          setStatus(s);
          setGroups(g.items);
        }
      })
      .catch((e) => {
        if (live) setError(errorText(e));
      });
    return () => {
      live = false;
    };
  }, [rev]);
  async function action(path: string) {
    setBusy(true);
    setError("");
    try {
      const d = await api<Record<string, unknown>>(
        `/messaging${path}`,
        "POST",
        {},
      );
      if (path.endsWith("/check")) setResult(d);
      notify("操作已完成");
      setRev((x) => x + 1);
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="billing-stack">
      <nav className="billing-tabs" aria-label="消息管理导航">
        {[
          ["overview", "机器人接入"],
          ["groups", "群组管理"],
          ["broadcasts", "公告推送"],
          ["deliveries", "发送记录"],
          ["moderation", "群管理记录"],
        ].map(([id, label]) => (
          <button
            className={`button ${tab === id ? "active" : ""}`}
            key={id}
            aria-pressed={tab === id}
            onClick={() => {
              setTab(id);
              setError("");
              setResult(null);
            }}
          >
            {label}
          </button>
        ))}
      </nav>
      {error && (
        <div className="error-box" role="alert">
          {error}
        </div>
      )}
      {tab === "overview" && (
        <section className="panel messaging-card">
          <div className="messaging-heading">
            <h2>Telegram 与通知</h2>
            <button className="button" onClick={() => setRev((x) => x + 1)}>
              刷新状态
            </button>
          </div>
          {status && (
            <>
              <dl className="billing-details">
                <div>
                  <dt>Telegram</dt>
                  <dd>
                    {status.telegram_enabled
                      ? `已配置 @${status.bot_username}`
                      : "尚未配置"}
                  </dd>
                </div>
                <div>
                  <dt>邮件服务</dt>
                  <dd>{status.mail_enabled ? "已配置" : "尚未配置"}</dd>
                </div>
                <div>
                  <dt>待发送 / 失败任务</dt>
                  <dd>
                    {status.pending} / {status.failed}
                  </dd>
                </div>
                <div>
                  <dt>Webhook 地址</dt>
                  <dd className="messaging-info">{status.webhook_url}</dd>
                </div>
              </dl>
              <p className="messaging-info">
                配置 PANEL_TELEGRAM_TOKEN、PANEL_TELEGRAM_USERNAME 和
                PANEL_TELEGRAM_WEBHOOK_SECRET 后重启服务，再注册
                Webhook。接收地址需要公网 HTTPS，密钥仅从服务环境读取。
              </p>
              <div className="row-actions">
                <button
                  className="button"
                  disabled={busy || !status.telegram_enabled}
                  onClick={() => action("/telegram/check")}
                >
                  检查机器人与 Webhook
                </button>
                <button
                  className="button primary"
                  disabled={busy || !status.telegram_enabled}
                  onClick={() => action("/telegram/register")}
                >
                  注册 Webhook 与私聊菜单
                </button>
                <button
                  className="button"
                  disabled={busy || !status.telegram_enabled}
                  onClick={() => action("/telegram/delete")}
                >
                  停用 Webhook
                </button>
              </div>
              <p className="muted">
                停用后不清空 Telegram
                待处理更新。站内通知继续生成，私聊通知仅对主动开启的用户发送。
              </p>
            </>
          )}
          {result && <CheckResult value={result} />}
        </section>
      )}
      {tab === "groups" && (
        <section className="panel messaging-card">
          <div className="messaging-heading">
            <h2>群组管理</h2>
            <button
              className="button primary"
              onClick={() => setEdit({ ...blank })}
            >
              添加群组
            </button>
          </div>
          <p className="muted">
            先添加群
            ID，再邀请机器人加入并授予所需管理员权限。机器人会退出未启用的群。现有成员只能从收到的成员事件开始记录，无法枚举群内全部成员。
          </p>
          <div className="messaging-group-list">
            {groups.map((g) => (
              <article className="messaging-group" key={g.id}>
                <h3>
                  {g.title}{" "}
                  <span className="tag">{g.enabled ? "启用" : "停用"}</span>
                </h3>
                <p>
                  群 ID：{g.chat_id} · 配置版本 {g.version}
                  <br />
                  {g.require_active
                    ? "入群须绑定且服务有效"
                    : g.require_binding
                      ? "入群须绑定账户"
                      : "不校验账户"}{" "}
                  ·{" "}
                  {g.approve_join_requests
                    ? "自动审批入群申请"
                    : "不处理入群申请"}{" "}
                  · {g.quiet ? "群内命令静默" : "提供私聊入口"}
                </p>
                <p>
                  上次权限检查：
                  {g.last_checked_at ? when(g.last_checked_at) : "未检查"}
                  {g.last_error && ` · ${g.last_error}`}
                </p>
                <button className="button" onClick={() => setEdit({ ...g })}>
                  编辑群规则
                </button>
                <button
                  className="button"
                  disabled={busy || !status?.telegram_enabled}
                  onClick={() => action(`/groups/${g.id}/check`)}
                >
                  检查群权限
                </button>
              </article>
            ))}
          </div>
          {groups.length === 0 && (
            <p className="muted">暂无群组，请使用负数群 ID 添加。</p>
          )}
          {result && <CheckResult value={result} />}
          <details className="messaging-info">
            <summary>群管理命令</summary>
            <p>
              启用群管理命令后，群管理员可回复目标消息发送
              /kick、/ban、/unban、/mute
              60、/unmute、/pin、/unpin。除置顶操作外，也可使用“/命令
              数字用户ID”（禁言默认 60 分钟）。禁言最长 7
              天。每次执行都会重新校验管理员和机器人权限，跳过群主、管理员及机器人自身。
            </p>
          </details>
        </section>
      )}
      {tab === "broadcasts" && (
        <Broadcasts groups={groups} nodes={nodes} notify={notify} />
      )}
      {(tab === "deliveries" || tab === "moderation") && (
        <MessageLogs key={tab} kind={tab} notify={notify} />
      )}
      {edit && (
        <GroupEditor
          group={edit}
          close={() => setEdit(null)}
          saved={() => {
            setEdit(null);
            setRev((x) => x + 1);
            notify("群规则已保存");
          }}
        />
      )}
    </div>
  );
}
function GroupEditor({
  group,
  close,
  saved,
}: {
  group: Group;
  close: () => void;
  saved: () => void;
}) {
  const [g, setG] = useState(group),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  const flags: [keyof Group, string][] = [
    ["enabled", "启用此群"],
    ["quiet", "群内查询命令静默"],
    ["welcome_enabled", "发送入群欢迎消息"],
    ["approve_join_requests", "自动审批入群申请（按下方规则）"],
    ["require_binding", "入群必须绑定面板账户"],
    ["require_active", "入群必须拥有有效服务（含剩余流量）"],
    ["kick_on_unbind", "解绑后自动移出已观察到的成员"],
    ["kick_on_expired", "服务失效后自动移出已观察到的成员"],
    ["reject_bots", "拒绝其他机器人入群"],
    ["delete_links", "删除普通成员发送的链接"],
    ["admin_commands", "启用群管理员命令"],
    ["announcements", "允许管理员向此群推送公告"],
  ];
  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const { id, last_checked_at, last_error, ...input } = g;
      void last_checked_at;
      void last_error;
      await api(
        `/messaging/groups${id ? `/${id}` : ""}`,
        id ? "PUT" : "POST",
        input,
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
      title={g.id ? "编辑群规则" : "添加 Telegram 群组"}
      close={close}
    >
      <form className="messaging-form" onSubmit={submit}>
        {error && (
          <div className="error-box" role="alert">
            {error}
          </div>
        )}
        <div className="form-grid">
          <Field label="群名称">
            <input
              required
              maxLength={150}
              value={g.title}
              onChange={(e) => setG({ ...g, title: e.target.value })}
            />
          </Field>
          <Field label="Telegram 群 ID（负数）">
            <input
              type="number"
              required
              max="-1"
              min="-4503599627370495"
              disabled={!!g.id}
              value={g.chat_id || ""}
              onChange={(e) => setG({ ...g, chat_id: Number(e.target.value) })}
            />
          </Field>
        </div>
        <fieldset className="messaging-checks">
          <legend>群规则</legend>
          {flags.map(([key, label]) => (
            <label key={key}>
              <input
                type="checkbox"
                checked={g[key] as boolean}
                onChange={(e) => {
                  const next = { ...g, [key]: e.target.checked };
                  if (key === "require_active" && e.target.checked)
                    next.require_binding = true;
                  setG(next);
                }}
              />
              {label}
            </label>
          ))}
        </fieldset>
        <Field label="欢迎消息（纯文本）">
          <textarea
            maxLength={1500}
            value={g.welcome_text}
            onChange={(e) => setG({ ...g, welcome_text: e.target.value })}
            placeholder="欢迎加入。账户、流量和订阅查询请私聊机器人。"
          />
        </Field>
        <Field label="屏蔽关键词（每行一个，最多 50 行）">
          <textarea
            maxLength={3000}
            value={g.blocked_terms}
            onChange={(e) => setG({ ...g, blocked_terms: e.target.value })}
          />
        </Field>
        <p className="muted">
          审批需邀请成员权限；移出、禁言需限制成员权限；删除链接与关键词消息需删除消息权限；置顶需置顶消息权限。升级超级群后
          ID 会随 Telegram 事件自动更新。
        </p>
        <div className="modal-foot">
          <button type="button" className="button" onClick={close}>
            取消
          </button>
          <button className="button primary" disabled={busy}>
            保存群规则
          </button>
        </div>
      </form>
    </CommerceDialog>
  );
}
function Broadcasts({
  groups,
  nodes,
  notify,
}: {
  groups: Group[];
  nodes: { id: number; name: string }[];
  notify: (s: string) => void;
}) {
  const [title, setTitle] = useState(""),
    [body, setBody] = useState(""),
    [audience, setAudience] = useState("users"),
    [node, setNode] = useState(0),
    [selected, setSelected] = useState<number[]>([]),
    [preview, setPreview] = useState(false),
    [key, setKey] = useState(() => crypto.randomUUID()),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [rows, setRows] = useState<
      {
        id: number;
        title: string;
        audience: string;
        status: string;
        delivered_count: number;
        created_at: string;
      }[]
    >([]),
    [rev, setRev] = useState(0);
  useEffect(() => {
    let live = true;
    api<{ items: typeof rows }>("/messaging/broadcasts")
      .then((d) => {
        if (live) setRows(d.items);
      })
      .catch((e) => {
        if (live) setError(errorText(e));
      });
    return () => {
      live = false;
    };
  }, [rev]);
  async function send() {
    setBusy(true);
    setError("");
    try {
      await api("/messaging/broadcasts", "POST", {
        title,
        body,
        audience,
        node_id: node,
        group_ids: audience === "users" ? [] : selected,
        request_id: key,
      });
      setPreview(false);
      setTitle("");
      setBody("");
      setSelected([]);
      setKey(crypto.randomUUID());
      setRev((x) => x + 1);
      notify("公告已加入发送队列");
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="messaging-columns">
      <section className="panel messaging-card">
        <h2>公告推送</h2>
        {error && (
          <div className="error-box" role="alert">
            {error}
          </div>
        )}
        <form
          onSubmit={(e) => {
            e.preventDefault();
            setPreview(true);
          }}
        >
          <Field label="标题">
            <input
              required
              maxLength={150}
              value={title}
              onChange={(e) => {
                setTitle(e.target.value);
                setKey(crypto.randomUUID());
              }}
            />
          </Field>
          <Field label="正文">
            <textarea
              required
              rows={7}
              maxLength={3000}
              value={body}
              onChange={(e) => {
                setBody(e.target.value);
                setKey(crypto.randomUUID());
              }}
            />
          </Field>
          <Field label="接收对象">
            <select
              value={audience}
              onChange={(e) => {
                setAudience(e.target.value);
                setKey(crypto.randomUUID());
              }}
            >
              <option value="users">用户</option>
              <option value="groups">选定群组</option>
              <option value="all">用户和选定群组</option>
            </select>
          </Field>
          {audience !== "groups" && (
            <Field label="用户范围">
              <select
                value={node}
                onChange={(e) => {
                  setNode(Number(e.target.value));
                  setKey(crypto.randomUUID());
                }}
              >
                <option value={0}>全部账户</option>
                {nodes.map((n) => (
                  <option key={n.id} value={n.id}>
                    分配到节点：{n.name}
                  </option>
                ))}
              </select>
            </Field>
          )}
          {audience !== "users" && (
            <fieldset className="messaging-checks">
              <legend>接收群组</legend>
              {groups
                .filter((g) => g.enabled && g.announcements)
                .map((g) => (
                  <label key={g.id}>
                    <input
                      type="checkbox"
                      checked={selected.includes(g.id)}
                      onChange={(e) => {
                        setSelected(
                          e.target.checked
                            ? [...selected, g.id]
                            : selected.filter((x) => x !== g.id),
                        );
                        setKey(crypto.randomUUID());
                      }}
                    />
                    {g.title}
                  </label>
                ))}
              {!groups.some((g) => g.enabled && g.announcements) && (
                <p>请先为群组开启公告权限。</p>
              )}
            </fieldset>
          )}
          <p className="muted">
            用户按公告和渠道偏好接收，未验证邮箱不发送邮件。群公告使用相同正文，请勿包含个人账户或订阅信息。
          </p>
          <button
            className="button primary"
            disabled={audience !== "users" && selected.length === 0}
          >
            预览发送内容
          </button>
        </form>
      </section>
      <section className="panel messaging-card">
        <div className="messaging-heading">
          <h3>最近公告</h3>
          <button className="button" onClick={() => setRev((x) => x + 1)}>
            刷新公告
          </button>
        </div>
        {rows.map((r) => (
          <article className="notice-item" key={r.id}>
            <h4>{r.title}</h4>
            <p>
              {when(r.created_at)} · {states[r.status] || r.status} · 已处理{" "}
              {r.delivered_count} 个接收对象
            </p>
          </article>
        ))}
        {!rows.length && <p className="muted">暂无公告推送记录。</p>}
      </section>
      {preview && (
        <CommerceDialog
          title="确认公告内容与受众"
          close={() => setPreview(false)}
        >
          <p>
            发送到：
            {audience === "users"
              ? "用户"
              : audience === "groups"
                ? "选定群组"
                : "用户和选定群组"}
            {audience !== "groups" &&
              ` · ${node ? nodes.find((n) => n.id === node)?.name : "全部账户"}`}
            {audience !== "users" && ` · ${selected.length} 个群`}
          </p>
          <h3>{title}</h3>
          <p className="messaging-preview">{body}</p>
          {error && (
            <div className="error-box" role="alert">
              {error}
            </div>
          )}
          <div className="modal-foot">
            <button className="button" onClick={() => setPreview(false)}>
              返回修改
            </button>
            <button className="button primary" disabled={busy} onClick={send}>
              确认加入发送队列
            </button>
          </div>
        </CommerceDialog>
      )}
    </div>
  );
}
function MessageLogs({
  kind,
  notify,
}: {
  kind: "deliveries" | "moderation";
  notify: (s: string) => void;
}) {
  type Row = {
    id: number;
    user_id?: number;
    group_id: number;
    telegram_id?: number;
    actor_id?: number;
    target_id?: number;
    channel?: string;
    action: string;
    status?: string;
    outcome?: string;
    attempts?: number;
    last_error?: string;
    reason?: string;
    created_at: string;
    expires_at?: string;
  };
  const [rows, setRows] = useState<Row[]>([]),
    [page, setPage] = useState(1),
    [rev, setRev] = useState(0),
    [filter, setFilter] = useState(""),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  useEffect(() => {
    let live = true;
    api<{ items: Row[] }>(`/messaging/${kind}?page=${page}&status=${filter}`)
      .then((d) => {
        if (live) {
          setRows(d.items);
          setError("");
        }
      })
      .catch((e) => {
        if (live) setError(errorText(e));
      });
    return () => {
      live = false;
    };
  }, [kind, page, rev, filter]);
  async function retry(id: number) {
    setBusy(true);
    try {
      await api(`/messaging/deliveries/${id}/retry`, "POST", {});
      setRev((x) => x + 1);
      notify("任务已重新排队");
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <section className="panel messaging-card">
      <div className="messaging-heading">
        <h2>{kind === "deliveries" ? "通知发送记录" : "群管理记录"}</h2>
        <button className="button" onClick={() => setRev((x) => x + 1)}>
          刷新记录
        </button>
      </div>
      {kind === "deliveries" && (
        <Field label="发送状态">
          <select
            value={filter}
            onChange={(e) => {
              setFilter(e.target.value);
              setPage(1);
            }}
          >
            <option value="">全部状态</option>
            {["pending", "sending", "sent", "failed", "cancelled"].map((s) => (
              <option key={s} value={s}>
                {states[s]}
              </option>
            ))}
          </select>
        </Field>
      )}
      {error && (
        <div className="error-box" role="alert">
          {error}
        </div>
      )}
      <div className="messaging-log">
        <table>
          <thead>
            <tr>
              <th>时间</th>
              <th>对象</th>
              <th>操作 / 渠道</th>
              <th>结果</th>
              <th>原因 / 重试</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => (
              <tr key={r.id}>
                <td>{when(r.created_at)}</td>
                <td>
                  {r.group_id
                    ? `群 #${r.group_id}`
                    : `用户 #${r.user_id || r.telegram_id || "—"}`}
                  {r.target_id ? ` · TG ${r.target_id}` : ""}
                </td>
                <td>
                  {r.action}
                  {r.channel && ` / ${r.channel}`}
                </td>
                <td>
                  {states[r.status || r.outcome || ""] || r.status || r.outcome}
                  {r.attempts !== undefined && ` · ${r.attempts} 次`}
                </td>
                <td>
                  {r.last_error || r.reason || "—"}
                  {r.status === "failed" &&
                    r.expires_at &&
                    new Date(r.expires_at).getTime() > Date.now() && (
                      <button
                        className="button"
                        disabled={busy}
                        onClick={() => retry(r.id)}
                      >
                        重试
                      </button>
                    )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        {!rows.length && <p className="muted">暂无记录。</p>}
      </div>
      <div className="messaging-pages">
        <button
          className="button"
          disabled={page === 1}
          onClick={() => setPage((x) => x - 1)}
        >
          上一页
        </button>
        <span>第 {page} 页</span>
        <button
          className="button"
          disabled={rows.length < 20}
          onClick={() => setPage((x) => x + 1)}
        >
          下一页
        </button>
      </div>
    </section>
  );
}

function CheckResult({ value }: { value: Record<string, unknown> }) {
  const labels: Record<string, string> = {
    username: "机器人用户名",
    username_match: "用户名与 Token 匹配",
    webhook_match: "回调地址匹配",
    pending_updates: "待处理更新",
    last_error_at: "最近回调错误",
    administrator: "机器人为群管理员",
    restrict_members: "限制成员权限",
    invite_users: "审批入群权限",
    delete_messages: "删除消息权限",
    pin_messages: "置顶消息权限",
    title: "群名称",
  };
  return (
    <dl className="billing-details">
      {Object.entries(value)
        .filter(([key]) => key !== "ok")
        .map(([key, v]) => (
          <div key={key}>
            <dt>{labels[key] || key}</dt>
            <dd>
              {typeof v === "boolean"
                ? v
                  ? "是"
                  : "否"
                : key === "last_error_at"
                  ? Number(v)
                    ? when(new Date(Number(v) * 1000).toISOString())
                    : "无"
                  : String(v)}
            </dd>
          </div>
        ))}
    </dl>
  );
}

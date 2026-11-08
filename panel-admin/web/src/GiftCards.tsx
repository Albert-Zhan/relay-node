import { useEffect, useState, type FormEvent } from "react";
import { api } from "./api";
import { userApi } from "./portal-api";
import { Field } from "./FormField";
import {
  BillingPagination,
  CommerceDialog,
  CommerceError,
} from "./CommerceShared";
import { amount, errorText, money, when, type Listing } from "./commerce-api";

type Batch = {
  id: number;
  amount: number;
  count: number;
  expires_at: string | null;
  note: string;
  created_at: string;
  disabled_at: string | null;
  disabled_note: string;
};
type Card = {
  id: number;
  batch_id: number;
  code_hint: string;
  amount: number;
  status: string;
  expires_at: string | null;
  redeemed_by: number;
  redeemed_at: string | null;
  disabled_note: string;
};
type Generation = { batch: Batch; codes: string[]; replay: boolean };
type Redemption = {
  id: number;
  code_hint: string;
  amount: number;
  redeemed_at: string | null;
  already_redeemed?: boolean;
};
type Notify = (text: string) => void;
const emptyPage = <T,>(): Listing<T> => ({
  items: [],
  page: 1,
  page_size: 20,
  total: 0,
});
const statuses: Record<string, string> = {
  active: "未兑换",
  redeemed: "已兑换",
  expired: "已过期",
  disabled: "已停用",
};

export function AdminGiftCards({
  notify,
  revision,
}: {
  notify: Notify;
  revision: number;
}) {
  const [view, setView] = useState("batches"),
    [batches, setBatches] = useState(emptyPage<Batch>),
    [cards, setCards] = useState(emptyPage<Card>),
    [page, setPage] = useState(1),
    [rev, setRev] = useState(0),
    [error, setError] = useState(""),
    [create, setCreate] = useState(false),
    [batchFilter, setBatchFilter] = useState(""),
    [status, setStatus] = useState(""),
    [query, setQuery] = useState({ batch: "", status: "" }),
    [disable, setDisable] = useState<{ id: number; batch: boolean } | null>(
      null,
    );
  useEffect(() => {
    let live = true;
    const params = new URLSearchParams({ page: String(page) });
    if (query.batch) params.set("batch_id", query.batch);
    if (query.status) params.set("status", query.status);
    const request =
      view === "batches"
        ? api<Listing<Batch>>(`/gift-card-batches?page=${page}`)
        : api<Listing<Card>>(`/gift-cards?${params}`);
    request
      .then((data) => {
        if (live) {
          if (view === "batches") setBatches(data as Listing<Batch>);
          else setCards(data as Listing<Card>);
          setError("");
        }
      })
      .catch((e) => {
        if (live) setError(errorText(e));
      });
    return () => {
      live = false;
    };
  }, [view, page, query, rev, revision]);
  function showCards(id: number) {
    setBatchFilter(String(id));
    setQuery({ batch: String(id), status: "" });
    setStatus("");
    setPage(1);
    setView("cards");
  }
  return (
    <div className="billing-stack">
      <CommerceError error={error} />
      <section className="card billing-panel">
        <div className="billing-toolbar">
          <div>
            <h2>充值码管理</h2>
            <p className="billing-note">
              生成固定面额的一次性充值码，用户兑换后进入账户余额。
            </p>
          </div>
          <button className="button primary" onClick={() => setCreate(true)}>
            批量生成充值码
          </button>
        </div>
        <nav className="billing-tabs" aria-label="充值码管理视图">
          {[
            ["batches", "生成批次"],
            ["cards", "卡密记录"],
          ].map(([id, label]) => (
            <button
              key={id}
              className={`button ${view === id ? "active" : ""}`}
              aria-pressed={view === id}
              onClick={() => {
                setView(id);
                setPage(1);
              }}
            >
              {label}
            </button>
          ))}
        </nav>
        {view === "cards" && (
          <form
            className="form-grid"
            onSubmit={(e) => {
              e.preventDefault();
              setQuery({ batch: batchFilter, status });
              setPage(1);
              setRev((v) => v + 1);
            }}
          >
            <Field label="充值码批次 ID">
              <input
                type="number"
                min="1"
                step="1"
                value={batchFilter}
                onChange={(e) => setBatchFilter(e.target.value)}
                placeholder="全部批次"
              />
            </Field>
            <Field label="充值码状态">
              <select
                value={status}
                onChange={(e) => setStatus(e.target.value)}
              >
                <option value="">全部状态</option>
                {Object.entries(statuses).map(([id, label]) => (
                  <option key={id} value={id}>
                    {label}
                  </option>
                ))}
              </select>
            </Field>
            <button className="button primary">查询充值码</button>
          </form>
        )}
        <div className="table-scroll">
          <table className="billing-table">
            <thead>
              {view === "batches" ? (
                <tr>
                  <th>批次</th>
                  <th>面额 / 数量</th>
                  <th>有效期</th>
                  <th>状态</th>
                  <th>操作</th>
                </tr>
              ) : (
                <tr>
                  <th>卡密 / 批次</th>
                  <th>面额</th>
                  <th>状态</th>
                  <th>兑换用户 / 时间</th>
                  <th>操作</th>
                </tr>
              )}
            </thead>
            <tbody>
              {view === "batches"
                ? batches.items.map((b) => (
                    <tr key={b.id}>
                      <td>
                        <strong>
                          #{b.id} · {b.note || "充值码批次"}
                        </strong>
                        <small>{when(b.created_at)}</small>
                      </td>
                      <td>
                        {money(b.amount)} × {b.count}
                        <small>总面额 {money(b.amount * b.count)}</small>
                      </td>
                      <td>{b.expires_at ? when(b.expires_at) : "长期有效"}</td>
                      <td>
                        {b.disabled_at ? "已停用剩余卡密" : "已生成"}
                        {b.disabled_note && <small>{b.disabled_note}</small>}
                      </td>
                      <td>
                        <div className="billing-actions">
                          <button
                            className="button small"
                            onClick={() => showCards(b.id)}
                          >
                            查看本批卡密
                          </button>
                          {!b.disabled_at && (
                            <button
                              className="button small danger"
                              onClick={() =>
                                setDisable({ id: b.id, batch: true })
                              }
                            >
                              停用本批
                            </button>
                          )}
                        </div>
                      </td>
                    </tr>
                  ))
                : cards.items.map((c) => (
                    <tr key={c.id}>
                      <td>
                        <strong>{c.code_hint}</strong>
                        <small>
                          #{c.id} · 批次 #{c.batch_id}
                        </small>
                        <small>
                          {c.expires_at
                            ? `有效至 ${when(c.expires_at)}`
                            : "长期有效"}
                        </small>
                      </td>
                      <td>{money(c.amount)}</td>
                      <td>
                        <span
                          className={`badge ${c.status === "redeemed" ? "green" : "muted"}`}
                        >
                          {statuses[c.status]}
                        </span>
                        {c.disabled_note && <small>{c.disabled_note}</small>}
                      </td>
                      <td>
                        {c.redeemed_by ? `用户 #${c.redeemed_by}` : "—"}
                        <small>{when(c.redeemed_at)}</small>
                      </td>
                      <td>
                        {c.status === "active" && (
                          <button
                            className="button small danger"
                            onClick={() =>
                              setDisable({ id: c.id, batch: false })
                            }
                          >
                            停用此码
                          </button>
                        )}
                      </td>
                    </tr>
                  ))}
            </tbody>
          </table>
          {!(view === "batches"
            ? batches.items.length
            : cards.items.length) && (
            <div className="billing-empty">暂无充值码记录</div>
          )}
        </div>
        <BillingPagination
          total={view === "batches" ? batches.total : cards.total}
          page={page}
          change={setPage}
        />
        <p className="notice">
          完整码只在生成后显示一次，请立即下载保存。停用仅影响尚未兑换的码，已兑换余额会保留。
        </p>
      </section>
      {create && (
        <GenerateCards
          close={() => setCreate(false)}
          saved={() => {
            setRev((v) => v + 1);
            notify("充值码批次已生成");
          }}
        />
      )}
      {disable && (
        <DisableCards
          target={disable}
          close={() => setDisable(null)}
          saved={() => {
            setDisable(null);
            setRev((v) => v + 1);
            notify("充值码已停用");
          }}
        />
      )}
    </div>
  );
}

function GenerateCards({
  close,
  saved,
}: {
  close: () => void;
  saved: () => void;
}) {
  const [value, setValue] = useState("10.00"),
    [count, setCount] = useState("10"),
    [expiry, setExpiry] = useState(""),
    [note, setNote] = useState(""),
    [key, setKey] = useState(() => crypto.randomUUID()),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [result, setResult] = useState<Generation | null>(null),
    [ack, setAck] = useState(false);
  function edit() {
    setKey(crypto.randomUUID());
  }
  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const cost = amount(value),
        n = Number(count);
      if (
        cost < 1 ||
        !Number.isInteger(n) ||
        n < 1 ||
        n > 1000 ||
        cost * n > 1_000_000_000_000
      )
        throw new Error(
          "请输入有效面额和 1–1000 张数量，批次总面额不能超过金额上限",
        );
      const data = await api<Generation>("/gift-card-batches", "POST", {
        request_id: key,
        amount: cost,
        count: n,
        expires_at: expiry ? new Date(expiry).toISOString() : null,
        note,
      });
      setResult(data);
      saved();
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  function download() {
    if (!result) return;
    const lines = [
      ["批次ID", "充值码", "面额(元)", "有效期(UTC)"],
      ...result.codes.map((c) => [
        String(result.batch.id),
        c,
        (result.batch.amount / 100).toFixed(2),
        result.batch.expires_at || "",
      ]),
    ];
    const csv =
      "\uFEFF" +
      lines
        .map((r) => r.map((v) => `"${v.replaceAll('"', '""')}"`).join(","))
        .join("\r\n");
    const url = URL.createObjectURL(
        new Blob([csv], { type: "text/csv;charset=utf-8" }),
      ),
      link = document.createElement("a");
    link.href = url;
    link.download = `gift-cards-${result.batch.id}.csv`;
    link.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }
  function finish() {
    if (busy) return;
    if (result?.codes.length && !ack) {
      setError("请保存完整码，并勾选已保存确认后关闭");
      return;
    }
    close();
  }
  return (
    <CommerceDialog title="批量生成充值码" close={finish}>
      <div className="modal-body billing-stack">
        <CommerceError error={error} />
        {!result ? (
          <form
            id="generate-gift-cards"
            className="form-grid"
            onSubmit={submit}
          >
            <Field label="充值码面额 / 元">
              <input
                required
                inputMode="decimal"
                value={value}
                onChange={(e) => {
                  setValue(e.target.value);
                  edit();
                }}
              />
            </Field>
            <Field label="生成数量">
              <input
                type="number"
                required
                min="1"
                max="1000"
                step="1"
                value={count}
                onChange={(e) => {
                  setCount(e.target.value);
                  edit();
                }}
              />
            </Field>
            <Field label="充值码有效期（本地时间，可选）">
              <input
                type="datetime-local"
                value={expiry}
                onChange={(e) => {
                  setExpiry(e.target.value);
                  edit();
                }}
              />
            </Field>
            <Field label="批次说明（可选）">
              <input
                maxLength={500}
                value={note}
                onChange={(e) => {
                  setNote(e.target.value);
                  edit();
                }}
              />
            </Field>
            <p className="notice">
              每张仅可兑换一次。有效期留空表示长期有效；完整码不会保存在服务器，请生成后立即下载。
            </p>
          </form>
        ) : (
          <>
            <h3>
              批次 #{result.batch.id} · {money(result.batch.amount)} ×{" "}
              {result.batch.count}
            </h3>
            {result.codes.length ? (
              <>
                <Field label="本批完整充值码">
                  <textarea
                    readOnly
                    rows={8}
                    value={result.codes.join("\n")}
                    spellCheck={false}
                  />
                </Field>
                <button className="button primary" onClick={download}>
                  下载充值码 CSV
                </button>
                <label className="billing-check">
                  <input
                    type="checkbox"
                    checked={ack}
                    onChange={(e) => setAck(e.target.checked)}
                  />
                  我已保存本批完整码，关闭后无法再次查看
                </label>
              </>
            ) : (
              <p className="notice">
                该请求已生成过一个批次，本次没有重复生成。完整码无法再次读取；若此前未收到或未保存，请停用该批次后重新生成。
              </p>
            )}
          </>
        )}
      </div>
      <div className="modal-actions">
        {!result ? (
          <button
            form="generate-gift-cards"
            className="button primary"
            disabled={busy}
          >
            {busy ? "正在生成…" : "确认生成充值码"}
          </button>
        ) : (
          <button className="button" onClick={finish}>
            完成并关闭
          </button>
        )}
      </div>
    </CommerceDialog>
  );
}

function DisableCards({
  target,
  close,
  saved,
}: {
  target: { id: number; batch: boolean };
  close: () => void;
  saved: () => void;
}) {
  const [note, setNote] = useState(""),
    [confirm, setConfirm] = useState(false),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  return (
    <CommerceDialog
      title={target.batch ? "停用本批未兑换充值码" : "停用充值码"}
      close={() => {
        if (!busy) close();
      }}
    >
      <form
        onSubmit={async (e) => {
          e.preventDefault();
          setBusy(true);
          setError("");
          try {
            await api(
              `/${target.batch ? "gift-card-batches" : "gift-cards"}/${target.id}/disable`,
              "POST",
              { note, confirm },
            );
            saved();
          } catch (e) {
            setError(errorText(e));
          } finally {
            setBusy(false);
          }
        }}
      >
        <div className="modal-body billing-stack">
          <CommerceError error={error} />
          <p>
            将停用
            {target.batch
              ? `批次 #${target.id} 中尚未兑换的码`
              : `充值码 #${target.id}`}
            ，停用后不能重新启用。
          </p>
          <Field label="停用说明">
            <textarea
              required
              maxLength={500}
              value={note}
              onChange={(e) => setNote(e.target.value)}
            />
          </Field>
          <label className="billing-check">
            <input
              type="checkbox"
              required
              checked={confirm}
              onChange={(e) => setConfirm(e.target.checked)}
            />
            确认停用，保留已经兑换的余额
          </label>
        </div>
        <div className="modal-actions">
          <button className="button danger" disabled={busy}>
            确认停用
          </button>
        </div>
      </form>
    </CommerceDialog>
  );
}

export function RedeemGiftCard({ changed }: { changed: () => void }) {
  const [code, setCode] = useState(""),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [message, setMessage] = useState(""),
    [rev, setRev] = useState(0),
    [page, setPage] = useState(1),
    [history, setHistory] = useState(emptyPage<Redemption>);
  useEffect(() => {
    let live = true;
    userApi<Listing<Redemption>>(`/gift-cards?page=${page}`)
      .then((d) => {
        if (live) setHistory(d);
      })
      .catch((e) => {
        if (live) setError(errorText(e));
      });
    return () => {
      live = false;
    };
  }, [page, rev]);
  async function redeem(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    setMessage("");
    try {
      const data = await userApi<Redemption>("/gift-cards/redeem", "POST", {
        code,
      });
      setMessage(
        data.already_redeemed
          ? "此码已由你兑换，未重复入账"
          : `兑换成功，${money(data.amount)} 已计入余额`,
      );
      setCode("");
      setPage(1);
      setRev((v) => v + 1);
      changed();
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <section className="card billing-panel billing-stack">
      <h2>充值码兑换</h2>
      <form className="billing-wallet-form billing-stack" onSubmit={redeem}>
        <Field label="完整充值码">
          <input
            required
            maxLength={128}
            autoComplete="off"
            spellCheck={false}
            autoCapitalize="characters"
            value={code}
            onChange={(e) => setCode(e.target.value)}
            placeholder="RC-XXXX-XXXX-…"
          />
        </Field>
        <p className="billing-note">
          兑换成功后余额可用于购买套餐，每张充值码仅能入账一次。
        </p>
        <button className="button primary" disabled={busy}>
          {busy ? "正在兑换…" : "兑换至余额"}
        </button>
      </form>
      <CommerceError error={error} />
      {message && (
        <p role="status" className="notice">
          {message}
        </p>
      )}
      <h3>我的充值码兑换记录</h3>
      <div className="table-scroll">
        <table className="billing-table">
          <thead>
            <tr>
              <th>兑换时间</th>
              <th>充值码</th>
              <th>入账金额</th>
            </tr>
          </thead>
          <tbody>
            {history.items.map((c) => (
              <tr key={c.id}>
                <td>{when(c.redeemed_at)}</td>
                <td>{c.code_hint}</td>
                <td className="billing-positive">{money(c.amount)}</td>
              </tr>
            ))}
          </tbody>
        </table>
        {!history.items.length && (
          <div className="billing-empty">暂无充值码兑换记录</div>
        )}
      </div>
      <BillingPagination total={history.total} page={page} change={setPage} />
    </section>
  );
}

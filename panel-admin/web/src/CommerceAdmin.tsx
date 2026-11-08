import { Finance } from "./Finance";
import { AdminGiftCards } from "./GiftCards";
import { AdminPayments } from "./PaymentCheckout";
import { useEffect, useState, type FormEvent } from "react";
import { api, type Node, type Page, type User } from "./api";
import { Field } from "./FormField";
import {
  CommerceDialog,
  CommerceError,
  OrderDetails,
  BillingPagination,
} from "./CommerceShared";
import {
  amount,
  money,
  volume,
  resetLabel,
  term,
  when,
  errorText,
  kinds,
  states,
  type Product,
  type Coupon,
  type Order,
  type Billing,
  type Listing,
} from "./commerce-api";

type Notify = (text: string) => void;
const emptyProduct: Product = {
  id: 0,
  name: "",
  description: "",
  kind: "plan",
  enabled: false,
  sort_order: 0,
  quota: 100 * 1024 ** 3,
  speed_limit: 0,
  ip_limit: 0,
  node_ids: [],
  target_product_id: 0,
  reset_unit: "month",
  reset_every: 1,
  stock: -1,
  sale_count: 0,
  per_user_limit: 0,
  new_user_only: false,
  prices: [{ label: "月付", amount: 2000, months: 1, days: 0 }],
};
export function CommerceAdmin({
  revision,
  notify,
}: {
  revision: number;
  notify: Notify;
}) {
  const [tab, setTab] = useState("products");
  return (
    <>
      <nav className="billing-tabs" aria-label="业务管理导航">
        {[
          ["products", "商品管理"],
          ["orders", "订单账单"],
          ["coupons", "优惠码"],
          ["gift-cards", "充值码"],
          ["payments", "支付网关"],
          ["finance", "财务统计"],
          ["wallets", "余额账户"],
        ].map(([id, label]) => (
          <button
            key={id}
            className={`button ${tab === id ? "active" : ""}`}
            aria-pressed={tab === id}
            onClick={() => setTab(id)}
          >
            {label}
          </button>
        ))}
      </nav>
      {tab === "gift-cards" ? (
        <AdminGiftCards revision={revision} notify={notify} />
      ) : tab === "finance" ? (
        <Finance />
      ) : tab === "payments" ? (
        <AdminPayments />
      ) : tab === "products" ? (
        <AdminProducts revision={revision} notify={notify} />
      ) : tab === "orders" ? (
        <AdminOrders revision={revision} notify={notify} />
      ) : tab === "coupons" ? (
        <AdminCoupons revision={revision} notify={notify} />
      ) : (
        <AdminWallet notify={notify} />
      )}
    </>
  );
}
function AdminProducts({
  revision,
  notify,
}: {
  revision: number;
  notify: Notify;
}) {
  const [items, setItems] = useState<Product[]>([]),
    [error, setError] = useState(""),
    [edit, setEdit] = useState<Product | null>(null),
    [rev, setRev] = useState(0);
  useEffect(() => {
    let active = true;
    api<{ items: Product[] }>("/products")
      .then((v) => {
        if (active) {
          setItems(v.items);
          setError("");
        }
      })
      .catch((e) => {
        if (active) setError(errorText(e));
      });
    return () => {
      active = false;
    };
  }, [revision, rev]);
  return (
    <>
      <CommerceError error={error} />
      <section className="card billing-panel">
        <div className="billing-toolbar">
          <div>
            <h2>套餐与附加包</h2>
            <p className="billing-note">
              设置商品权益、价格周期与销售限制；已支付订单保留购买时的商品快照。
            </p>
          </div>
          <button
            className="button primary"
            onClick={() => setEdit({ ...emptyProduct })}
          >
            新建商品
          </button>
        </div>
        <div className="table-scroll">
          <table className="billing-table">
            <thead>
              <tr>
                <th>商品</th>
                <th>价格周期</th>
                <th>权益</th>
                <th>库存 / 销量</th>
                <th>状态</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              {items.map((p) => (
                <tr key={p.id}>
                  <td>
                    <strong>{p.name}</strong>
                    <small>
                      #{p.id} · {kinds[p.kind]}
                    </small>
                  </td>
                  <td>
                    {p.prices.map((v) => (
                      <div key={v.id}>
                        {v.label} · {money(v.amount)} / {term(v)}
                      </div>
                    ))}
                  </td>
                  <td>
                    {p.kind !== "time" && volume(p.quota)}
                    {p.kind === "plan" && (
                      <small>
                        {resetLabel(p.reset_unit, p.reset_every)} ·{" "}
                        {p.node_ids?.length} 个节点
                      </small>
                    )}
                  </td>
                  <td>
                    {p.stock < 0 ? "不限库存" : p.stock} / {p.sale_count}
                  </td>
                  <td>
                    <span className={`badge ${p.enabled ? "green" : "muted"}`}>
                      {p.enabled ? "已上架" : "已下架"}
                    </span>
                  </td>
                  <td>
                    <button className="button small" onClick={() => setEdit(p)}>
                      编辑商品
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {!items.length && (
            <div className="billing-empty">
              还没有商品。创建套餐后，用户即可在购买页面查看。
            </div>
          )}
        </div>
      </section>
      {edit && (
        <ProductEditor
          product={edit}
          products={items}
          close={() => setEdit(null)}
          saved={() => {
            setEdit(null);
            setRev((v) => v + 1);
            notify("商品已保存");
          }}
        />
      )}
    </>
  );
}
function ProductEditor({
  product,
  products,
  close,
  saved,
}: {
  product: Product;
  products: Product[];
  close: () => void;
  saved: () => void;
}) {
  const [p, setP] = useState({
      ...product,
      node_ids: [...(product.node_ids || [])],
    }),
    [nodes, setNodes] = useState<Node[]>([]),
    [prices, setPrices] = useState(
      product.prices.map((v) => ({
        ...v,
        cost: (v.amount / 100).toFixed(2),
        unit: v.months ? "month" : v.days ? "day" : "once",
        duration: v.months || v.days || 0,
      })),
    ),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  useEffect(() => {
    let active = true;
    async function load() {
      let page = 1,
        all: Node[] = [];
      for (;;) {
        const data = await api<Page<Node>>(`/nodes?page=${page}&page_size=100`);
        all = all.concat(data.items);
        if (all.length >= data.total) break;
        page++;
      }
      if (active) setNodes(all);
    }
    load().catch((e) => {
      if (active) setError(errorText(e));
    });
    return () => {
      active = false;
    };
  }, []);
  function field<K extends keyof Product>(k: K, v: Product[K]) {
    setP((old) => ({ ...old, [k]: v }));
  }
  async function save(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await api(`/products${p.id ? `/${p.id}` : ""}`, p.id ? "PUT" : "POST", {
        name: p.name,
        description: p.description,
        kind: p.kind,
        enabled: p.enabled,
        sort_order: p.sort_order,
        quota: p.kind === "time" ? 0 : p.quota,
        speed_limit: p.kind === "plan" ? p.speed_limit : 0,
        ip_limit: p.kind === "plan" ? p.ip_limit : 0,
        node_ids: p.kind === "plan" ? p.node_ids : [],
        target_product_id: p.kind === "plan" ? 0 : p.target_product_id,
        reset_unit: p.kind === "plan" ? p.reset_unit : "none",
        reset_every:
          p.kind === "plan" && p.reset_unit !== "none" ? p.reset_every : 0,
        stock: p.stock,
        per_user_limit: p.per_user_limit,
        new_user_only: p.new_user_only,
        prices: prices.map((v) => ({
          id: v.id || 0,
          label: v.label,
          amount: amount(v.cost),
          months: p.kind !== "traffic" && v.unit === "month" ? v.duration : 0,
          days: p.kind !== "traffic" && v.unit === "day" ? v.duration : 0,
        })),
      });
      saved();
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <CommerceDialog title={p.id ? "编辑商品" : "新建商品"} close={close}>
      <form onSubmit={save}>
        <div className="modal-body billing-stack">
          <CommerceError error={error} />
          <div className="billing-form-grid">
            <Field label="商品名称">
              <input
                required
                maxLength={100}
                value={p.name}
                onChange={(e) => field("name", e.target.value)}
              />
            </Field>
            <Field label="商品类型">
              <select
                value={p.kind}
                disabled={!!p.id}
                onChange={(e) => {
                  field("kind", e.target.value);
                  setPrices((v) =>
                    v.map((x) => ({
                      ...x,
                      unit: e.target.value === "traffic" ? "once" : "month",
                      duration: e.target.value === "traffic" ? 0 : 1,
                    })),
                  );
                }}
              >
                {["plan", "time", "traffic"].map((k) => (
                  <option key={k} value={k}>
                    {kinds[k]}
                  </option>
                ))}
              </select>
            </Field>
            <div className="billing-span">
              <Field label="商品介绍">
                <textarea
                  rows={3}
                  maxLength={8000}
                  value={p.description}
                  onChange={(e) => field("description", e.target.value)}
                />
              </Field>
            </div>
            {p.kind !== "time" && (
              <Field
                label="流量额度 / GiB"
                hint={
                  p.kind === "traffic"
                    ? "增加到当前周期，下次重置时恢复套餐基础额度。"
                    : "0 表示不限量。"
                }
              >
                <input
                  required
                  type="number"
                  min={p.kind === "traffic" ? 1 : 0}
                  step="1"
                  value={p.quota / 1024 ** 3}
                  onChange={(e) =>
                    field("quota", Number(e.target.value) * 1024 ** 3)
                  }
                />
              </Field>
            )}
            {p.kind === "plan" ? (
              <>
                <Field label="套餐限速 / Mbps">
                  <input
                    type="number"
                    min={0}
                    value={p.speed_limit}
                    onChange={(e) =>
                      field("speed_limit", Number(e.target.value))
                    }
                  />
                </Field>
                <Field label="套餐来源 IP 上限">
                  <input
                    type="number"
                    min={0}
                    value={p.ip_limit}
                    onChange={(e) => field("ip_limit", Number(e.target.value))}
                  />
                </Field>
                <Field label="流量重置方式">
                  <select
                    value={p.reset_unit}
                    onChange={(e) => field("reset_unit", e.target.value)}
                  >
                    <option value="none">有效期内不重置</option>
                    <option value="month">按购买日，每 N 个月</option>
                    <option value="day">按购买日，每 N 天</option>
                  </select>
                </Field>
                {p.reset_unit !== "none" && (
                  <Field label="重置间隔">
                    <input
                      required
                      type="number"
                      min={1}
                      max={p.reset_unit === "month" ? 120 : 3660}
                      value={p.reset_every || 1}
                      onChange={(e) =>
                        field("reset_every", Number(e.target.value))
                      }
                    />
                  </Field>
                )}
                <div className="billing-span">
                  <fieldset className="billing-node-field">
                    <legend>套餐可用节点</legend>
                    <div className="billing-node-options">
                      {nodes.map((n) => (
                        <label key={n.id}>
                          <input
                            type="checkbox"
                            checked={p.node_ids.includes(n.id)}
                            onChange={(e) =>
                              field(
                                "node_ids",
                                e.target.checked
                                  ? [...p.node_ids, n.id]
                                  : p.node_ids.filter((id) => id !== n.id),
                              )
                            }
                          />
                          {n.name}
                        </label>
                      ))}
                    </div>
                  </fieldset>
                </div>
              </>
            ) : (
              <Field label="限定目标套餐">
                <select
                  value={p.target_product_id}
                  onChange={(e) =>
                    field("target_product_id", Number(e.target.value))
                  }
                >
                  <option value={0}>任意有效套餐</option>
                  {products
                    .filter((x) => x.kind === "plan")
                    .map((x) => (
                      <option key={x.id} value={x.id}>
                        {x.name}
                      </option>
                    ))}
                </select>
              </Field>
            )}
            <Field label="库存" hint="-1 表示不限库存，0 表示售罄。">
              <input
                type="number"
                min={-1}
                required
                value={p.stock}
                onChange={(e) => field("stock", Number(e.target.value))}
              />
            </Field>
            <Field label="排序权重">
              <input
                type="number"
                value={p.sort_order}
                onChange={(e) => field("sort_order", Number(e.target.value))}
              />
            </Field>
            <Field label="每人限购次数" hint="0 表示不限。已支付订单计入次数。">
              <input
                type="number"
                min={0}
                value={p.per_user_limit}
                onChange={(e) =>
                  field("per_user_limit", Number(e.target.value))
                }
              />
            </Field>
            <label className="check-row">
              <input
                type="checkbox"
                checked={p.new_user_only}
                onChange={(e) => field("new_user_only", e.target.checked)}
              />
              仅限首次购买
            </label>
            <label className="check-row">
              <input
                type="checkbox"
                checked={p.enabled}
                onChange={(e) => field("enabled", e.target.checked)}
              />
              上架商品
            </label>
          </div>
          <section>
            <h3>价格与有效期</h3>
            <p className="billing-note">
              套餐购买时长和流量重置周期分别设置，例如年付有效期 12
              个月、每月重置。金额单位为人民币元。
            </p>
            {prices.map((v, i) => (
              <div className="billing-price-row" key={i}>
                <Field label={`周期名称 ${i + 1}`}>
                  <input
                    required
                    value={v.label}
                    onChange={(e) =>
                      setPrices((a) =>
                        a.map((x, j) =>
                          j === i ? { ...x, label: e.target.value } : x,
                        ),
                      )
                    }
                  />
                </Field>
                <Field label={`售价 / 元 ${i + 1}`}>
                  <input
                    required
                    inputMode="decimal"
                    value={v.cost}
                    onChange={(e) =>
                      setPrices((a) =>
                        a.map((x, j) =>
                          j === i ? { ...x, cost: e.target.value } : x,
                        ),
                      )
                    }
                  />
                </Field>
                <Field label={`有效期单位 ${i + 1}`}>
                  <select
                    disabled={p.kind === "traffic"}
                    value={v.unit}
                    onChange={(e) =>
                      setPrices((a) =>
                        a.map((x, j) =>
                          j === i ? { ...x, unit: e.target.value } : x,
                        ),
                      )
                    }
                  >
                    <option value="month">个月</option>
                    <option value="day">天</option>
                    <option value="once" disabled={p.kind !== "traffic"}>
                      按次
                    </option>
                  </select>
                </Field>
                <Field label={`有效期数量 ${i + 1}`}>
                  <input
                    required
                    type="number"
                    min={p.kind === "traffic" ? 0 : 1}
                    max={v.unit === "month" ? 120 : 3660}
                    disabled={p.kind === "traffic"}
                    value={v.duration}
                    onChange={(e) =>
                      setPrices((a) =>
                        a.map((x, j) =>
                          j === i
                            ? { ...x, duration: Number(e.target.value) }
                            : x,
                        ),
                      )
                    }
                  />
                </Field>
                <button
                  className="button small"
                  type="button"
                  disabled={prices.length === 1}
                  onClick={() => setPrices((a) => a.filter((_, j) => j !== i))}
                >
                  移除
                </button>
              </div>
            ))}
            <button
              className="button"
              type="button"
              disabled={prices.length >= 20}
              onClick={() =>
                setPrices((a) => [
                  ...a,
                  {
                    label: "",
                    amount: 0,
                    cost: "0.00",
                    months: 0,
                    days: 0,
                    unit: p.kind === "traffic" ? "once" : "month",
                    duration: p.kind === "traffic" ? 0 : 3,
                  },
                ])
              }
            >
              添加价格周期
            </button>
          </section>
        </div>
        <div className="modal-actions">
          <button className="button primary" disabled={busy}>
            {busy ? "正在保存…" : "保存商品"}
          </button>
        </div>
      </form>
    </CommerceDialog>
  );
}
function AdminOrders({
  revision,
  notify,
}: {
  revision: number;
  notify: Notify;
}) {
  const [data, setData] = useState<Listing<Order>>({
      items: [],
      total: 0,
      page: 1,
      page_size: 20,
    }),
    [page, setPage] = useState(1),
    [status, setStatus] = useState(""),
    [error, setError] = useState(""),
    [rev, setRev] = useState(0),
    [selected, setSelected] = useState<Order | null>(null),
    [note, setNote] = useState(""),
    [busy, setBusy] = useState(false);
  useEffect(() => {
    let active = true;
    api<Listing<Order>>(
      `/orders?page=${page}&status=${encodeURIComponent(status)}`,
    )
      .then((v) => {
        if (active) {
          setData(v);
          setError("");
        }
      })
      .catch((e) => {
        if (active) setError(errorText(e));
      });
    return () => {
      active = false;
    };
  }, [revision, rev, page, status]);
  async function action(order: Order, kind: string) {
    setBusy(true);
    setError("");
    try {
      await api(
        `/orders/${order.id}/${kind}`,
        "POST",
        kind === "pay" ? { note } : undefined,
      );
      setSelected(null);
      setNote("");
      setRev((v) => v + 1);
      notify(kind === "pay" ? "订单已确认收款并处理权益" : "订单操作已完成");
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <>
      <CommerceError error={error} />
      <section className="card billing-panel">
        <div className="billing-toolbar">
          <h2>订单与收款</h2>
          <Field label="订单状态筛选">
            <select
              value={status}
              onChange={(e) => {
                setStatus(e.target.value);
                setPage(1);
              }}
            >
              <option value="">全部状态</option>
              {Object.entries(states).map(([k, v]) => (
                <option key={k} value={k}>
                  {v}
                </option>
              ))}
            </select>
          </Field>
        </div>
        <p className="billing-note">
          人工确认收款会直接开通权益或入账余额，请核对实际收款凭据。待生效套餐可退款到余额。
        </p>
        <div className="table-scroll">
          <table className="billing-table">
            <thead>
              <tr>
                <th>订单</th>
                <th>用户</th>
                <th>金额</th>
                <th>状态</th>
                <th>支付方式</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              {data.items.map((o) => (
                <tr key={o.id}>
                  <td>
                    {o.product_name}
                    <small>{o.number}</small>
                    <small>{when(o.created_at)}</small>
                  </td>
                  <td>#{o.user_id}</td>
                  <td>{money(o.amount)}</td>
                  <td>{states[o.status]}</td>
                  <td>
                    {{ wallet: "余额", manual: "人工收款", free: "免费" }[
                      o.payment_method
                    ] || "—"}
                  </td>
                  <td>
                    <button
                      className="button small"
                      onClick={() => {
                        setSelected(o);
                        setNote("");
                      }}
                    >
                      查看订单
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {!data.items.length && <div className="billing-empty">暂无订单</div>}
        </div>
        <BillingPagination total={data.total} page={page} change={setPage} />
      </section>
      {selected && (
        <CommerceDialog title="订单详情" close={() => setSelected(null)}>
          <div className="modal-body billing-stack">
            <OrderDetails order={selected} />
            <CommerceError error={error} />
            {selected.status === "pending" && (
              <Field label="实际收款凭据或说明">
                <textarea
                  required
                  rows={3}
                  maxLength={500}
                  value={note}
                  onChange={(e) => setNote(e.target.value)}
                />
              </Field>
            )}
            {selected.status === "queued" && (
              <p className="notice">
                退款会将此订单金额退到账户余额并取消后续生效，优惠码使用次数保留。
              </p>
            )}
          </div>
          <div className="modal-actions">
            {selected.status === "pending" && (
              <>
                <button
                  className="button"
                  disabled={busy}
                  onClick={() => action(selected, "cancel")}
                >
                  取消未付订单
                </button>
                <button
                  className="button primary"
                  disabled={busy || !note.trim()}
                  onClick={() => action(selected, "pay")}
                >
                  核实并确认收款
                </button>
              </>
            )}
            {selected.status === "queued" && (
              <button
                className="button danger"
                disabled={busy}
                onClick={() => action(selected, "refund")}
              >
                确认退款至余额
              </button>
            )}
          </div>
        </CommerceDialog>
      )}
    </>
  );
}
function AdminCoupons({
  revision,
  notify,
}: {
  revision: number;
  notify: Notify;
}) {
  const [data, setData] = useState<Listing<Coupon>>({
      items: [],
      total: 0,
      page: 1,
      page_size: 20,
    }),
    [page, setPage] = useState(1),
    [error, setError] = useState(""),
    [rev, setRev] = useState(0),
    [edit, setEdit] = useState<Coupon | null>(null);
  useEffect(() => {
    let active = true;
    api<Listing<Coupon>>(`/coupons?page=${page}`)
      .then((v) => {
        if (active) {
          setData(v);
          setError("");
        }
      })
      .catch((e) => {
        if (active) setError(errorText(e));
      });
    return () => {
      active = false;
    };
  }, [revision, rev, page]);
  return (
    <>
      <CommerceError error={error} />
      <section className="card billing-panel">
        <div className="billing-toolbar">
          <h2>优惠码管理</h2>
          <button
            className="button primary"
            onClick={() =>
              setEdit({
                id: 0,
                code: "",
                kind: "percent",
                value: 10,
                enabled: true,
                product_id: 0,
                min_amount: 0,
                max_uses: 0,
                per_user_limit: 1,
                used_count: 0,
                expires_at: null,
              })
            }
          >
            新建优惠码
          </button>
        </div>
        <div className="table-scroll">
          <table className="billing-table">
            <thead>
              <tr>
                <th>优惠码</th>
                <th>折扣</th>
                <th>已使用 / 总上限</th>
                <th>到期</th>
                <th>状态</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              {data.items.map((c) => (
                <tr key={c.id}>
                  <td>{c.code}</td>
                  <td>
                    {c.kind === "percent" ? `减免 ${c.value}%` : money(c.value)}
                  </td>
                  <td>
                    {c.used_count} / {c.max_uses || "不限"}
                  </td>
                  <td>{when(c.expires_at)}</td>
                  <td>{c.enabled ? "已启用" : "已停用"}</td>
                  <td>
                    <button className="button small" onClick={() => setEdit(c)}>
                      编辑优惠码
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {!data.items.length && (
            <div className="billing-empty">暂无优惠码</div>
          )}
        </div>
        <BillingPagination total={data.total} page={page} change={setPage} />
      </section>
      {edit && (
        <CouponEditor
          coupon={edit}
          close={() => setEdit(null)}
          saved={() => {
            setEdit(null);
            setRev((v) => v + 1);
            notify("优惠码已保存");
          }}
        />
      )}
    </>
  );
}
function CouponEditor({
  coupon,
  close,
  saved,
}: {
  coupon: Coupon;
  close: () => void;
  saved: () => void;
}) {
  const [c, setC] = useState(coupon),
    [value, setValue] = useState(
      coupon.kind === "fixed"
        ? (coupon.value / 100).toFixed(2)
        : String(coupon.value),
    ),
    [minimum, setMinimum] = useState((coupon.min_amount / 100).toFixed(2)),
    [products, setProducts] = useState<Product[]>([]),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  useEffect(() => {
    api<{ items: Product[] }>("/products")
      .then((v) => setProducts(v.items))
      .catch((e) => setError(errorText(e)));
  }, []);
  function field<K extends keyof Coupon>(k: K, v: Coupon[K]) {
    setC((o) => ({ ...o, [k]: v }));
  }
  async function save(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await api(`/coupons${c.id ? `/${c.id}` : ""}`, c.id ? "PUT" : "POST", {
        code: c.code,
        kind: c.kind,
        value: c.kind === "fixed" ? amount(value) : Number(value),
        enabled: c.enabled,
        product_id: c.product_id,
        min_amount: amount(minimum),
        max_uses: c.max_uses,
        per_user_limit: c.per_user_limit,
        expires_at: c.expires_at,
      });
      saved();
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <CommerceDialog title={c.id ? "编辑优惠码" : "新建优惠码"} close={close}>
      <form onSubmit={save}>
        <div className="modal-body billing-form-grid">
          <div className="billing-span">
            <CommerceError error={error} />
          </div>
          <Field label="优惠码">
            <input
              required
              disabled={!!c.id}
              value={c.code}
              pattern="[A-Za-z0-9_-]+"
              maxLength={64}
              onChange={(e) => field("code", e.target.value.toUpperCase())}
            />
          </Field>
          <Field label="优惠类型">
            <select
              value={c.kind}
              onChange={(e) => {
                field("kind", e.target.value);
                setValue(e.target.value === "fixed" ? "10.00" : "10");
              }}
            >
              <option value="percent">百分比减免</option>
              <option value="fixed">固定金额减免</option>
            </select>
          </Field>
          <Field
            label={c.kind === "fixed" ? "减免金额 / 元" : "减免百分比 / %"}
          >
            <input
              required
              inputMode="decimal"
              value={value}
              onChange={(e) => setValue(e.target.value)}
            />
          </Field>
          <Field label="最低消费 / 元">
            <input
              required
              inputMode="decimal"
              value={minimum}
              onChange={(e) => setMinimum(e.target.value)}
            />
          </Field>
          <Field label="限定商品">
            <select
              value={c.product_id}
              onChange={(e) => field("product_id", Number(e.target.value))}
            >
              <option value={0}>全部商品</option>
              {products.map((p) => (
                <option value={p.id} key={p.id}>
                  {p.name}
                </option>
              ))}
            </select>
          </Field>
          <Field label="总使用上限" hint="0 表示不限。">
            <input
              type="number"
              min={0}
              value={c.max_uses}
              onChange={(e) => field("max_uses", Number(e.target.value))}
            />
          </Field>
          <Field label="每人使用上限" hint="0 表示不限。">
            <input
              type="number"
              min={0}
              value={c.per_user_limit}
              onChange={(e) => field("per_user_limit", Number(e.target.value))}
            />
          </Field>
          <Field label="优惠码到期时间">
            <input
              type="datetime-local"
              defaultValue={
                c.expires_at
                  ? new Date(
                      new Date(c.expires_at).getTime() -
                        new Date().getTimezoneOffset() * 60000,
                    )
                      .toISOString()
                      .slice(0, 16)
                  : ""
              }
              onChange={(e) =>
                field(
                  "expires_at",
                  e.target.value
                    ? new Date(e.target.value).toISOString()
                    : null,
                )
              }
            />
          </Field>
          <label className="check-row">
            <input
              type="checkbox"
              checked={c.enabled}
              onChange={(e) => field("enabled", e.target.checked)}
            />
            启用优惠码
          </label>
        </div>
        <div className="modal-actions">
          <button className="button primary" disabled={busy}>
            保存优惠码
          </button>
        </div>
      </form>
    </CommerceDialog>
  );
}
function AdminWallet({ notify }: { notify: Notify }) {
  const [q, setQ] = useState(""),
    [users, setUsers] = useState<User[]>([]),
    [selected, setSelected] = useState<User | null>(null),
    [data, setData] = useState<Billing | null>(null),
    [error, setError] = useState(""),
    [cost, setCost] = useState(""),
    [note, setNote] = useState(""),
    [busy, setBusy] = useState(false),
    [requestId, setRequestId] = useState(() => crypto.randomUUID());
  async function search(e: FormEvent) {
    e.preventDefault();
    setError("");
    try {
      const result = await api<Page<User>>(`/users?q=${encodeURIComponent(q)}`);
      setUsers(result.items);
    } catch (e) {
      setError(errorText(e));
    }
  }
  async function choose(u: User) {
    setSelected(u);
    setData(null);
    setError("");
    setRequestId(crypto.randomUUID());
    try {
      setData(await api<Billing>(`/users/${u.id}/billing`));
    } catch (e) {
      setError(errorText(e));
    }
  }
  async function adjust(e: FormEvent) {
    e.preventDefault();
    if (!selected) return;
    setBusy(true);
    setError("");
    try {
      setData(
        await api<Billing>(`/users/${selected.id}/wallet`, "POST", {
          amount: amount(cost),
          note,
          request_id: requestId,
        }),
      );
      setCost("");
      setNote("");
      setRequestId(crypto.randomUUID());
      notify("余额调整已入账");
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="billing-stack">
      <CommerceError error={error} />
      <section className="card billing-panel">
        <h2>查找业务账户</h2>
        <form className="billing-search" onSubmit={search}>
          <input
            aria-label="搜索业务用户"
            placeholder="名称或登录邮箱"
            value={q}
            onChange={(e) => setQ(e.target.value)}
          />
          <button className="button primary">搜索账户</button>
        </form>
        {users.length > 0 && (
          <div className="billing-price-choices">
            {users.map((u) => (
              <button className="button" key={u.id} onClick={() => choose(u)}>
                #{u.id} {u.name} · {u.portal_email || "未绑定邮箱"}
              </button>
            ))}
          </div>
        )}
      </section>
      {selected && data && (
        <>
          <section className="card billing-panel">
            <h2>{selected.name} · 业务账户</h2>
            <div className="billing-amount">{money(data.wallet.balance)}</div>
            <p>
              {data.service
                ? `${data.service.product_name} · ${resetLabel(data.service.reset_unit, data.service.reset_every)}`
                : "尚未购买套餐"}
            </p>
            <p className="billing-note">
              下次流量重置：{when(data.service?.next_reset_at || null)} ·
              待生效套餐 {data.queued} 个
            </p>
            <form
              className="billing-wallet-form billing-stack"
              onSubmit={adjust}
            >
              <Field
                label="余额调整 / 元"
                hint="正数充值，负数扣减；余额不能小于 0。"
              >
                <input
                  required
                  inputMode="decimal"
                  value={cost}
                  onChange={(e) => {
                    setCost(e.target.value);
                    setRequestId(crypto.randomUUID());
                  }}
                />
              </Field>
              <Field label="余额调整说明">
                <textarea
                  required
                  maxLength={500}
                  rows={2}
                  value={note}
                  onChange={(e) => {
                    setNote(e.target.value);
                    setRequestId(crypto.randomUUID());
                  }}
                />
              </Field>
              <button className="button primary" disabled={busy}>
                确认调整余额
              </button>
            </form>
          </section>
          <section className="card billing-panel">
            <h2>最近余额流水</h2>
            <div className="table-scroll">
              <table>
                <thead>
                  <tr>
                    <th>时间</th>
                    <th>变动</th>
                    <th>余额</th>
                    <th>说明</th>
                  </tr>
                </thead>
                <tbody>
                  {data.entries.map((x) => (
                    <tr key={x.id}>
                      <td>{when(x.created_at)}</td>
                      <td>{money(x.amount)}</td>
                      <td>{money(x.balance_after)}</td>
                      <td>{x.note}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </section>
        </>
      )}
    </div>
  );
}

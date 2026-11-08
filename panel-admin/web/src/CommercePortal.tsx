import { PaymentCheckout, useVisibleRefresh } from "./PaymentCheckout";
import { RedeemGiftCard } from "./GiftCards";
import { useEffect, useState, type FormEvent } from "react";
import { userApi } from "./portal-api";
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
  type Order,
  type Billing,
  type Listing,
  type Price,
} from "./commerce-api";

type Notify = (s: string) => void;
function ProductCard({
  product,
  buy,
  publicMode = false,
}: {
  product: Product;
  buy?: (product: Product, price: Price) => void;
  publicMode?: boolean;
}) {
  const [selected, setSelected] = useState(product.prices[0]?.id || 0);
  const price =
    product.prices.find((v) => v.id === selected) || product.prices[0];
  return (
    <article className="card billing-product">
      <div className="billing-product-title">
        <h2>{product.name}</h2>
        <span className="badge blue">{kinds[product.kind]}</span>
      </div>
      <p className="billing-note">{product.description}</p>
      {price && (
        <div className="billing-product-price">
          {money(price.amount)}{" "}
          <small className="billing-note">/ {price.label}</small>
        </div>
      )}
      <ul>
        {product.kind !== "time" && (
          <li>
            {volume(product.quota)}{" "}
            {product.kind === "traffic" ? "当前周期附加流量" : "基础流量"}
          </li>
        )}
        {product.kind === "plan" && (
          <>
            <li>{resetLabel(product.reset_unit, product.reset_every)}</li>
            <li>
              {product.speed_limit ? `${product.speed_limit} Mbps` : "不限速"} ·{" "}
              {product.ip_limit
                ? `${product.ip_limit} 个来源 IP`
                : "不限来源 IP"}
            </li>
          </>
        )}
        {product.kind !== "traffic" && price && (
          <li>服务有效期 {term(price)}</li>
        )}
        {product.new_user_only && <li>仅限首次购买</li>}
        {product.per_user_limit > 0 && (
          <li>每人限购 {product.per_user_limit} 次</li>
        )}
        <li>
          {product.stock < 0
            ? "持续供应"
            : product.stock === 0
              ? "暂时售罄"
              : `剩余 ${product.stock} 份`}
        </li>
      </ul>
      {price && (
        <>
          <Field label={`${product.name} · 购买周期`}>
            <select
              value={price.id}
              onChange={(e) => setSelected(Number(e.target.value))}
            >
              {product.prices.map((v) => (
                <option key={v.id} value={v.id}>
                  {v.label} · {term(v)} · {money(v.amount)}
                </option>
              ))}
            </select>
          </Field>
          {publicMode ? (
            <a className="button primary" href="/user#/shop">
              登录后购买
            </a>
          ) : (
            <button
              className="button primary"
              disabled={product.stock === 0}
              onClick={() => buy?.(product, price)}
            >
              购买 {product.name}
            </button>
          )}
        </>
      )}
    </article>
  );
}
export function PublicPlans({ compact = false }: { compact?: boolean }) {
  const [items, setItems] = useState<Product[]>([]),
    [error, setError] = useState(""),
    [loaded, setLoaded] = useState(false);
  useEffect(() => {
    let active = true;
    fetch("/api/public/products")
      .then(async (r) => {
        if (!r.ok) throw new Error("套餐暂时无法加载");
        return r.json() as Promise<{ items: Product[] }>;
      })
      .then((v) => {
        if (active) setItems(v.items.filter((p) => p.kind === "plan"));
      })
      .catch((e) => {
        if (active) setError(errorText(e));
      })
      .finally(() => {
        if (active) setLoaded(true);
      });
    return () => {
      active = false;
    };
  }, []);
  if (compact && !items.length) return null;
  return (
    <section className="public-plans" id="plans">
      <span className="eyebrow">PLANS FOR YOUR CONNECTION</span>
      <h1>{compact ? "选择适合你的套餐。" : "套餐与价格"}</h1>
      <p className="billing-note">
        按需选择购买时长，查看每个套餐的流量、重置周期与使用限制。
      </p>
      <CommerceError error={error} />
      <div className="billing-grid">
        {items.map((p) => (
          <ProductCard key={p.id} product={p} publicMode />
        ))}
      </div>
      {loaded && !items.length && !error && (
        <div className="card billing-empty">套餐准备中，请联系站点管理员。</div>
      )}
    </section>
  );
}
export function ServiceSummary({ revision }: { revision: number }) {
  const [data, setData] = useState<Billing | null>(null),
    [error, setError] = useState("");
  useEffect(() => {
    let active = true;
    userApi<Billing>("/billing")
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
  }, [revision]);
  if (!data) return error ? <CommerceError error={error} /> : null;
  return (
    <section className="card billing-service">
      <div className="billing-toolbar">
        <h2>我的套餐与余额</h2>
        <a className="button primary" href="#/shop">
          购买或续购套餐
        </a>
      </div>
      <dl className="billing-details">
        <div>
          <dt>当前套餐</dt>
          <dd>{data.service?.product_name || "尚未购买"}</dd>
        </div>
        <div>
          <dt>账户余额</dt>
          <dd>{money(data.wallet.balance)}</dd>
        </div>
        <div>
          <dt>下次流量重置</dt>
          <dd>{when(data.service?.next_reset_at || null)}</dd>
        </div>
        <div>
          <dt>待生效套餐</dt>
          <dd>
            <a href="#/orders">{data.queued} 个 · 查看订单</a>
          </dd>
        </div>
      </dl>
      {data.service && (
        <p className="billing-note">
          {resetLabel(data.service.reset_unit, data.service.reset_every)}
          。附加流量在当前周期内有效。
        </p>
      )}
    </section>
  );
}
export function Shop({
  notify,
  changed,
}: {
  notify: Notify;
  changed: () => void;
}) {
  const [items, setItems] = useState<Product[]>([]),
    [error, setError] = useState(""),
    [rev, setRev] = useState(0),
    [selected, setSelected] = useState<{
      product: Product;
      price: Price;
    } | null>(null),
    [coupon, setCoupon] = useState(""),
    [order, setOrder] = useState<Order | null>(null),
    [busy, setBusy] = useState(false),
    [requestId, setRequestId] = useState(() => crypto.randomUUID()),
    [tab, setTab] = useState("plan");
  useEffect(() => {
    let active = true;
    userApi<{ items: Product[] }>("/products")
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
  }, [rev]);
  function select(product: Product, price: Price) {
    setSelected({ product, price });
    setCoupon("");
    setOrder(null);
    setError("");
    setRequestId(crypto.randomUUID());
  }
  async function quote(e: FormEvent) {
    e.preventDefault();
    if (!selected) return;
    setBusy(true);
    setError("");
    try {
      setOrder(
        await userApi<Order>("/orders", "POST", {
          kind: "product",
          price_id: selected.price.id,
          amount: 0,
          coupon,
          request_id: requestId,
        }),
      );
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  async function pay() {
    if (!order) return;
    setBusy(true);
    setError("");
    try {
      const paid = await userApi<Order>(`/orders/${order.id}/pay`, "POST");
      setOrder(paid);
      setRev((v) => v + 1);
      changed();
      notify(
        paid.status === "queued"
          ? "套餐已支付，将在当前服务到期后生效"
          : "支付成功，权益已开通",
      );
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="billing-stack">
      <div className="page-heading">
        <div>
          <span className="eyebrow">YOUR NEXT PLAN</span>
          <h1>购买套餐</h1>
          <p>选择套餐或附加包，确认价格后使用余额或在线网关支付。</p>
        </div>
        <a className="button" href="#/wallet">
          查看账户余额
        </a>
      </div>
      <CommerceError error={selected ? "" : error} />
      <nav className="billing-tabs" aria-label="商品类型">
        {["plan", "time", "traffic"].map((k) => (
          <button
            key={k}
            className={`button ${tab === k ? "active" : ""}`}
            aria-pressed={tab === k}
            onClick={() => setTab(k)}
          >
            {kinds[k]}
          </button>
        ))}
      </nav>
      <div className="billing-grid">
        {items
          .filter((p) => p.kind === tab)
          .map((p) => (
            <ProductCard key={p.id} product={p} buy={select} />
          ))}
      </div>
      {!items.some((p) => p.kind === tab) && (
        <div className="card billing-empty">暂无可购买的{kinds[tab]}</div>
      )}
      <p className="notice">
        续购套餐默认排队，当前套餐到期后按购买顺序生效。需要立即更换时，可在订单页主动确认切换。时间包不重置已用流量，流量包不会延长有效期。
      </p>
      {selected && (
        <CommerceDialog
          title="确认购买"
          close={() => {
            setSelected(null);
            setOrder(null);
          }}
        >
          <div className="modal-body billing-stack">
            <h3>
              {selected.product.name} · {selected.price.label}
            </h3>
            <p className="billing-note">
              {selected.product.kind !== "traffic"
                ? `有效期 ${term(selected.price)}`
                : `增加 ${volume(selected.product.quota)} 当前周期流量`}
              {selected.product.kind === "plan"
                ? `，${resetLabel(selected.product.reset_unit, selected.product.reset_every)}`
                : ""}
              。
            </p>
            <CommerceError error={error} />
            {!order ? (
              <form id="quote-order" onSubmit={quote} className="billing-stack">
                <Field label="优惠码（可选）">
                  <input
                    maxLength={64}
                    value={coupon}
                    onChange={(e) => {
                      setCoupon(e.target.value.toUpperCase());
                      setRequestId(crypto.randomUUID());
                    }}
                  />
                </Field>
                <p>
                  商品价格：<strong>{money(selected.price.amount)}</strong>
                </p>
              </form>
            ) : (
              <>
                <OrderDetails order={order} />
                {order.status === "pending" && order.amount > 0 && (
                  <PaymentCheckout
                    order={order}
                    changed={(o) => {
                      setOrder((old) => (old ? { ...old, ...o } : o));
                      changed();
                    }}
                  />
                )}
                {order.status === "pending" && (
                  <p className="notice">
                    确认支付将扣除账户余额，并按商品规则开通或排队。也可选择在线网关直接付款，或先充值余额。
                  </p>
                )}
                {order.status !== "pending" && (
                  <a
                    className="button primary"
                    href="#/orders"
                    onClick={() => setSelected(null)}
                  >
                    查看我的订单
                  </a>
                )}
              </>
            )}
          </div>
          <div className="modal-actions">
            {!order ? (
              <button
                form="quote-order"
                className="button primary"
                disabled={busy}
              >
                生成订单并核对金额
              </button>
            ) : order.status === "pending" ? (
              <button className="button primary" disabled={busy} onClick={pay}>
                确认余额支付 {money(order.amount)}
              </button>
            ) : (
              <button className="button" onClick={() => setSelected(null)}>
                完成
              </button>
            )}
          </div>
        </CommerceDialog>
      )}
    </div>
  );
}
export function MyOrders({
  notify,
  changed,
}: {
  notify: Notify;
  changed: () => void;
}) {
  const [data, setData] = useState<Listing<Order>>({
      items: [],
      total: 0,
      page: 1,
      page_size: 20,
    }),
    [page, setPage] = useState(1),
    [error, setError] = useState(""),
    [rev, setRev] = useState(0),
    [selected, setSelected] = useState<Order | null>(null),
    [action, setAction] = useState(""),
    [busy, setBusy] = useState(false);
  const refresh = useVisibleRefresh();
  useEffect(() => {
    let active = true;
    userApi<Listing<Order>>(`/orders?page=${page}`)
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
  }, [rev, page, refresh]);
  async function process() {
    if (!selected) return;
    setBusy(true);
    setError("");
    try {
      await userApi(
        `/orders/${selected.id}/${action}`,
        "POST",
        action === "activate" ? { confirm: true } : undefined,
      );
      setSelected(null);
      setAction("");
      setRev((v) => v + 1);
      changed();
      notify("订单已更新");
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="billing-stack">
      <div className="page-heading">
        <div>
          <span className="eyebrow">YOUR ORDERS</span>
          <h1>订单账单</h1>
          <p>查看购买记录、支付状态与待生效套餐。</p>
        </div>
        <button className="button" onClick={() => setRev((v) => v + 1)}>
          刷新订单
        </button>
      </div>
      <CommerceError error={selected ? "" : error} />
      <section className="card billing-panel">
        <div className="table-scroll">
          <table className="billing-table">
            <thead>
              <tr>
                <th>订单</th>
                <th>金额</th>
                <th>状态</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              {data.items.map((o) => (
                <tr key={o.id}>
                  <td>
                    <strong>{o.product_name}</strong>
                    <small>
                      {o.detail?.price.label} · {when(o.created_at)}
                    </small>
                    <small>{o.number}</small>
                  </td>
                  <td>{money(o.amount)}</td>
                  <td>
                    <span
                      className={`badge ${["paid", "active"].includes(o.status) ? "green" : "blue"}`}
                    >
                      {states[o.status]}
                    </span>
                  </td>
                  <td>
                    <div className="billing-actions">
                      <button
                        className="button small"
                        onClick={() => {
                          setSelected(o);
                          setAction("");
                        }}
                      >
                        查看账单
                      </button>
                      {o.status === "pending" && (
                        <>
                          {o.kind !== "topup" && (
                            <button
                              className="button small primary"
                              onClick={() => {
                                setSelected(o);
                                setAction("pay");
                              }}
                            >
                              余额支付
                            </button>
                          )}
                          <button
                            className="button small"
                            onClick={() => {
                              setSelected(o);
                              setAction("cancel");
                            }}
                          >
                            取消订单
                          </button>
                        </>
                      )}
                      {o.status === "queued" && (
                        <button
                          className="button small"
                          onClick={() => {
                            setSelected(o);
                            setAction("activate");
                          }}
                        >
                          立即切换套餐
                        </button>
                      )}
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {!data.items.length && (
            <div className="billing-empty">
              暂无订单，前往“购买套餐”选择服务。
            </div>
          )}
        </div>
        <BillingPagination total={data.total} page={page} change={setPage} />
      </section>
      {selected && (
        <CommerceDialog
          title={action === "activate" ? "确认立即切换套餐" : "我的账单"}
          close={() => {
            setSelected(null);
            setAction("");
            setError("");
          }}
        >
          <div className="modal-body billing-stack">
            <CommerceError error={error} />
            <OrderDetails order={selected} />
            {selected.amount > 0 && action !== "cancel" && (
              <PaymentCheckout
                order={selected}
                changed={(o) => {
                  setSelected((old) => (old ? { ...old, ...o } : o));
                  setAction("");
                  setRev((v) => v + 1);
                  changed();
                }}
              />
            )}
            {action === "activate" && (
              <p className="notice">
                立即切换会终止当前套餐剩余有效期及额度，按新套餐重新计算有效期和流量；原套餐剩余权益不折算退款。保留排队可在到期后自动接续。
              </p>
            )}
            {selected.kind === "topup" && selected.status === "pending" && (
              <p className="notice">
                可选择在线网关付款。人工收款请联系站点支持并提供订单号；确认到账后余额自动更新。
              </p>
            )}
            {action === "cancel" && (
              <p className="notice">确认取消此未支付订单？</p>
            )}
          </div>
          <div className="modal-actions">
            {action && (
              <button
                className={`button ${action === "activate" ? "danger" : "primary"}`}
                disabled={busy}
                onClick={process}
              >
                {action === "activate"
                  ? "确认放弃剩余权益并切换"
                  : action === "pay"
                    ? `确认支付 ${money(selected.amount)}`
                    : "确认取消订单"}
              </button>
            )}
          </div>
        </CommerceDialog>
      )}
    </div>
  );
}
export function MyWallet({
  notify,
  revision,
}: {
  notify: Notify;
  revision: number;
}) {
  const refresh = useVisibleRefresh();
  const [walletRevision, setWalletRevision] = useState(0);
  const [data, setData] = useState<Billing | null>(null),
    [page, setPage] = useState(1),
    [error, setError] = useState(""),
    [value, setValue] = useState("100.00"),
    [busy, setBusy] = useState(false),
    [order, setOrder] = useState<Order | null>(null),
    [key, setKey] = useState(() => crypto.randomUUID());
  useEffect(() => {
    let active = true;
    userApi<Billing>(`/billing?page=${page}`)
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
  }, [page, revision, refresh, walletRevision]);
  async function topup(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      setOrder(
        await userApi<Order>("/orders", "POST", {
          kind: "topup",
          amount: amount(value),
          price_id: 0,
          coupon: "",
          request_id: key,
        }),
      );
      setKey(crypto.randomUUID());
      notify("充值订单已创建，请选择付款方式");
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="billing-stack">
      <div className="page-heading">
        <div>
          <span className="eyebrow">YOUR WALLET</span>
          <h1>我的钱包</h1>
          <p>使用余额购买套餐，所有变动保留流水。</p>
        </div>
        <a className="button" href="#/orders">
          查看充值订单
        </a>
      </div>
      <CommerceError error={error} />
      <section className="card billing-panel">
        <h2>可用余额</h2>
        <div className="billing-amount">{money(data?.wallet.balance || 0)}</div>
        <form className="billing-wallet-form billing-stack" onSubmit={topup}>
          <Field label="充值金额 / 元">
            <input
              required
              inputMode="decimal"
              value={value}
              onChange={(e) => {
                setValue(e.target.value);
                setKey(crypto.randomUUID());
              }}
            />
          </Field>
          <p className="notice">
            创建订单后可选择在线支付。人工付款请联系站点支持，确认收款后到账；页面会自动刷新余额。
          </p>
          <button className="button primary" disabled={busy}>
            创建充值订单
          </button>
        </form>
      </section>
      <RedeemGiftCard changed={() => setWalletRevision((v) => v + 1)} />
      <section className="card billing-panel">
        <h2>余额流水</h2>
        <div className="table-scroll">
          <table className="billing-table">
            <thead>
              <tr>
                <th>时间</th>
                <th>变动金额</th>
                <th>剩余余额</th>
                <th>说明</th>
              </tr>
            </thead>
            <tbody>
              {data?.entries.map((x) => (
                <tr key={x.id}>
                  <td>{when(x.created_at)}</td>
                  <td
                    className={
                      x.amount > 0 ? "billing-positive" : "billing-negative"
                    }
                  >
                    {money(x.amount)}
                  </td>
                  <td>{money(x.balance_after)}</td>
                  <td>{x.note}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {!data?.entries.length && (
            <div className="billing-empty">暂无余额变动</div>
          )}
        </div>
        <BillingPagination
          total={data?.total || 0}
          page={page}
          change={setPage}
        />
      </section>
      {!!data?.cycles.length && (
        <section className="card billing-panel">
          <h2>最近流量周期记录</h2>
          <div className="table-scroll">
            <table>
              <thead>
                <tr>
                  <th>周期结束</th>
                  <th>已用上传</th>
                  <th>已用下载</th>
                </tr>
              </thead>
              <tbody>
                {data.cycles.map((x) => (
                  <tr key={x.id}>
                    <td>{when(x.reset_at)}</td>
                    <td>{(x.upload / 1024 ** 3).toFixed(2)} GiB</td>
                    <td>{(x.download / 1024 ** 3).toFixed(2)} GiB</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </section>
      )}
      {order && (
        <CommerceDialog title="充值订单已创建" close={() => setOrder(null)}>
          <div className="modal-body billing-stack">
            <OrderDetails order={order} />
            <PaymentCheckout
              order={order}
              changed={(o) => setOrder((old) => (old ? { ...old, ...o } : o))}
            />
            <p className="notice">
              请选择付款方式，并保留订单号。未支付订单 24 小时后自动取消。
            </p>
            <a
              className="button primary"
              href="#/orders"
              onClick={() => setOrder(null)}
            >
              前往订单账单
            </a>
          </div>
        </CommerceDialog>
      )}
    </div>
  );
}

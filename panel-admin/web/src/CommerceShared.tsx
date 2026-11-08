import { useEffect, useId, useRef, type ReactNode } from "react";
import {
  money,
  states,
  when,
  term,
  volume,
  resetLabel,
  type Order,
} from "./commerce-api";
import "./commerce.css";
export function CommerceError({ error }: { error: string }) {
  return error ? (
    <div className="error-box" role="alert">
      {error}
    </div>
  ) : null;
}
export function CommerceDialog({
  title,
  close,
  children,
}: {
  title: string;
  close: () => void;
  children: ReactNode;
}) {
  const ref = useRef<HTMLDialogElement>(null),
    id = useId();
  useEffect(() => {
    const dialog = ref.current!;
    dialog.showModal();
    return () => dialog.close();
  }, []);
  return (
    <dialog
      ref={ref}
      className="wide billing-dialog"
      aria-labelledby={id}
      onCancel={close}
    >
      <div className="modal-head">
        <h2 id={id}>{title}</h2>
        <button type="button" className="button" onClick={close}>
          关闭
        </button>
      </div>
      {children}
    </dialog>
  );
}
export function OrderDetails({ order }: { order: Order }) {
  return (
    <dl className="billing-details">
      <div>
        <dt>订单号</dt>
        <dd>{order.number}</dd>
      </div>
      <div>
        <dt>商品</dt>
        <dd>{order.product_name}</dd>
      </div>
      {order.detail && (
        <div>
          <dt>购买周期</dt>
          <dd>
            {order.detail.price.label} · {term(order.detail.price)}
          </dd>
        </div>
      )}
      {order.detail && order.kind !== "time" && (
        <div>
          <dt>购买权益</dt>
          <dd>
            {volume(order.detail.product.quota)}
            {order.kind === "plan"
              ? ` · ${resetLabel(order.detail.product.reset_unit, order.detail.product.reset_every)}`
              : ""}
          </dd>
        </div>
      )}
      <div>
        <dt>订单金额</dt>
        <dd>{money(order.original_amount)}</dd>
      </div>
      <div>
        <dt>优惠</dt>
        <dd>
          {money(order.discount)} {order.coupon_code}
        </dd>
      </div>
      <div>
        <dt>应付</dt>
        <dd>{money(order.amount)}</dd>
      </div>
      {order.wallet_paid > 0 && (
        <div>
          <dt>余额已支付</dt>
          <dd>{money(order.wallet_paid)}</dd>
        </div>
      )}
      {order.wallet_reserved > 0 && (
        <div>
          <dt>组合支付预付余额</dt>
          <dd>{money(order.wallet_reserved)}</dd>
        </div>
      )}
      <div>
        <dt>状态</dt>
        <dd>{states[order.status]}</dd>
      </div>
      <div>
        <dt>创建时间</dt>
        <dd>{when(order.created_at)}</dd>
      </div>
      {order.payment_method && (
        <div>
          <dt>支付方式</dt>
          <dd>
            {{
              wallet: "账户余额",
              manual: "人工收款",
              free: "零元订单",
              alipay: "支付宝当面付",
              cryptomus: "Cryptomus",
              "cryptomus+wallet": "Cryptomus + 余额",
              "alipay+wallet": "支付宝当面付 + 余额",
            }[order.payment_method] || order.payment_method}
          </dd>
        </div>
      )}
      <div>
        <dt>支付时间</dt>
        <dd>{when(order.paid_at)}</dd>
      </div>
      {order.payment_note && (
        <div>
          <dt>收款说明</dt>
          <dd>{order.payment_note}</dd>
        </div>
      )}
    </dl>
  );
}
export function BillingPagination({
  total,
  page,
  change,
}: {
  total: number;
  page: number;
  change: (page: number) => void;
}) {
  return (
    <div className="pagination">
      <span>共 {total} 条</span>
      <div>
        <button
          className="button small"
          disabled={page <= 1}
          onClick={() => change(page - 1)}
        >
          上一页
        </button>
        <span>第 {page} 页</span>
        <button
          className="button small"
          disabled={page * 20 >= total}
          onClick={() => change(page + 1)}
        >
          下一页
        </button>
      </div>
    </div>
  );
}

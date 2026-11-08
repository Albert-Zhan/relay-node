ALTER TABLE commerce_orders
 ADD COLUMN checkout_mode VARCHAR(16) NOT NULL DEFAULT '',
 ADD COLUMN wallet_reserved BIGINT NOT NULL DEFAULT 0,
 ADD COLUMN wallet_paid BIGINT NOT NULL DEFAULT 0;
ALTER TABLE payment_attempts ADD COLUMN wallet_amount BIGINT NOT NULL DEFAULT 0;
UPDATE commerce_orders SET checkout_mode='gateway' WHERE EXISTS(SELECT 1 FROM payment_attempts p WHERE p.order_id=commerce_orders.id);
UPDATE commerce_orders SET wallet_paid=amount WHERE paid_at IS NOT NULL AND payment_method='wallet';

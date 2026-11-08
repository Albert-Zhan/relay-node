ALTER TABLE payment_receipts ADD INDEX finance_receipt_created(created_at);
ALTER TABLE commerce_orders ADD INDEX finance_order_paid(paid_at);
ALTER TABLE wallet_entries ADD INDEX finance_entry_created(created_at);

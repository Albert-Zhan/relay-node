import { test, expect } from "@playwright/test";
import { createHmac } from "node:crypto";
import { adminLogin } from "./admin-session";
function totp(key: string, offset = 0) {
  const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";
  let bits = "";
  for (const c of key) bits += alphabet.indexOf(c).toString(2).padStart(5, "0");
  const bytes = Buffer.from(
      Array.from({ length: Math.floor(bits.length / 8) }, (_, i) =>
        parseInt(bits.slice(i * 8, i * 8 + 8), 2),
      ),
    ),
    msg = Buffer.alloc(8);
  msg.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30000) + offset));
  const sum = createHmac("sha1", bytes).update(msg).digest(),
    at = sum[sum.length - 1] & 15;
  return ((sum.readUInt32BE(at) & 0x7fffffff) % 1000000)
    .toString()
    .padStart(6, "0");
}
test("administrator protects login, configures node cycles and operations, and reads finance", async ({
  page,
  browser,
}) => {
  test.setTimeout(120000);
  page.setDefaultTimeout(15000);
  await adminLogin(page);
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  const session = await (await page.request.get("/api/admin/session")).json(),
    headers = { "X-CSRF-Token": session.csrf_token },
    password = process.env.PANEL_TEST_ADMIN_PASSWORD || "browser-test-password";
  await page.getByRole("link", { name: "设置", exact: true }).click();
  await page.getByLabel("管理员当前密码", { exact: true }).fill(password);
  const setupResponse = page.waitForResponse(
    (r) =>
      r.url().endsWith("/api/admin/security/setup") &&
      r.request().method() === "POST",
  );
  await page
    .getByRole("button", { name: "开始设置管理员双重认证", exact: true })
    .click();
  const setup = await (await setupResponse).json();
  await expect(
    page.getByAltText("管理员双重认证二维码", { exact: true }),
  ).toBeVisible();
  await page
    .getByLabel("管理员动态验证码 / 恢复码", { exact: true })
    .fill(totp(setup.secret, -1));
  const enabledResponse = page.waitForResponse((r) =>
    r.url().endsWith("/api/admin/security/enable"),
  );
  await page
    .getByRole("button", { name: "确认启用管理员双重认证", exact: true })
    .click();
  const enabled = await (await enabledResponse).json();
  expect(enabled.recovery_codes).toHaveLength(10);
  await expect(
    page.getByRole("heading", { name: "保存管理员恢复码", exact: true }),
  ).toBeVisible();
  const otherContext = await browser.newContext(),
    other = await otherContext.newPage();
  try {
    await other.goto("/admin");
    await other.getByLabel("用户名", { exact: true }).fill("admin");
    await other.getByLabel("密码", { exact: true }).fill(password);
    await other
      .getByRole("button", { name: "登录管理后台", exact: true })
      .click();
    await expect(
      other.getByLabel("管理员动态验证码 / 恢复码", { exact: true }),
    ).toBeVisible();
    await other
      .getByLabel("管理员动态验证码 / 恢复码", { exact: true })
      .fill(totp(setup.secret));
    await other
      .getByRole("button", { name: "登录管理后台", exact: true })
      .click();
    await expect(
      other.getByRole("heading", { name: "概览", exact: true }),
    ).toBeVisible();
  } finally {
    await otherContext.close();
  }
  await page.getByLabel("管理员当前密码", { exact: true }).fill(password);
  await page.getByLabel("认证操作", { exact: true }).selectOption("disable");
  await page
    .getByLabel("管理员动态验证码 / 恢复码", { exact: true })
    .fill(enabled.recovery_codes[0]);
  await page
    .getByLabel("确认关闭管理员登录的双重认证", { exact: true })
    .check();
  await page
    .getByRole("button", { name: "关闭管理员双重认证", exact: true })
    .click();
  await expect(
    page.getByRole("button", { name: "开始设置管理员双重认证", exact: true }),
  ).toBeVisible();
  const node = await (
    await page.request.post("/api/admin/nodes", {
      headers,
      data: {
        name: "Priority Cycle Node",
        address: "cycle.example.com",
        protocol: "ss2022",
        enabled: true,
        traffic_rate: 1,
        traffic_reset_day: 31,
        settings: { port: 22448, method: "2022-blake3-aes-128-gcm" },
      },
    })
  ).json();
  expect(node.id).toBeGreaterThan(0);
  await page.getByRole("link", { name: "节点管理", exact: true }).click();
  let row = page.getByRole("row").filter({ hasText: "Priority Cycle Node" });
  await expect(row).toContainText("每月 31 日重置");
  await row.getByRole("button", { name: "编辑", exact: true }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("节点每月流量重置日", { exact: false }).fill("15");
  await dialog.getByRole("button", { name: "保存节点", exact: true }).click();
  await expect(dialog).not.toBeVisible();
  await expect(row).toContainText("每月 15 日重置");
  await page.getByRole("link", { name: "运营管理", exact: true }).click();
  await page.getByLabel("状态稳定时间（秒）", { exact: true }).fill("90");
  await page.getByRole("button", { name: "保存运营设置", exact: true }).click();
  await expect(
    page.getByText("运营告警与报告设置已保存", { exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "注册防刷", exact: true }).click();
  await page
    .getByLabel("注册邮箱域名过滤", { exact: true })
    .selectOption("allow");
  await page
    .getByLabel("邮箱域名（每行一个）", { exact: true })
    .fill("example.com");
  await page
    .getByRole("button", { name: "保存注册防刷设置", exact: true })
    .click();
  await expect(
    page.getByText("注册防刷设置已保存", { exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "财务统计", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "财务统计", exact: true }),
  ).toBeVisible();
  await expect(page.getByText("网关已确认收款", { exact: true })).toBeVisible();
  const downloaded = page.waitForEvent("download");
  await page
    .getByRole("link", { name: "导出每日统计 CSV", exact: true })
    .click();
  expect((await downloaded).suggestedFilename()).toMatch(/^finance-.*\.csv$/);
  await page.setViewportSize({ width: 390, height: 844 });
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth + 1,
    ),
  ).toBeTruthy();
  await page.screenshot({
    path: "test-results/priority-finance-mobile.png",
    fullPage: true,
  });
  expect(errors).toEqual([]);
});
test("mixed checkout shows a reserved wallet share and registration renders the challenge", async ({
  page,
  browser,
}) => {
  test.setTimeout(90000);
  page.setDefaultTimeout(15000);
  await adminLogin(page);
  const session = await (await page.request.get("/api/admin/session")).json(),
    headers = { "X-CSRF-Token": session.csrf_token };
  const account = await (
    await page.request.post("/api/admin/users", {
      headers,
      data: {
        name: "Priority Browser",
        enabled: false,
        quota: 0,
        node_ids: [],
      },
    })
  ).json();
  expect(account.id).toBeGreaterThan(0);
  const email = `priority-${Date.now()}@example.com`,
    password = "priority-browser-password";
  expect(
    (
      await page.request.put(`/api/admin/users/${account.id}/account`, {
        headers,
        data: { email, password, disabled: false },
      })
    ).ok(),
  ).toBeTruthy();
  expect(
    (
      await page.request.post(`/api/admin/users/${account.id}/wallet`, {
        headers,
        data: {
          amount: 400,
          note: "Priority browser credit",
          request_id: `priority-${Date.now()}`,
        },
      })
    ).ok(),
  ).toBeTruthy();
  const context = await browser.newContext(),
    user = await context.newPage();
  try {
    await user.goto("/login");
    await user.getByLabel("登录邮箱", { exact: true }).fill(email);
    await user.getByLabel("登录密码", { exact: false }).fill(password);
    await user
      .getByRole("button", { name: "登录用户中心", exact: false })
      .click();
    await expect(
      user.getByRole("heading", {
        name: "你好，Priority Browser",
        exact: true,
      }),
    ).toBeVisible();
    // Exercise the checkout view without contacting a real merchant.
    const now = new Date().toISOString(),
      order = {
        id: 999999,
        number: "UI-MIXED-TEST",
        kind: "plan",
        product_name: "Mixed UI plan",
        amount: 1000,
        original_amount: 1000,
        discount: 0,
        status: "pending",
        payment_method: "",
        created_at: now,
        paid_at: null,
        checkout_mode: "",
        wallet_reserved: 0,
        wallet_paid: 0,
      };
    await user.route("**/api/user/orders?**", (r) =>
      r.fulfill({ json: { items: [order], total: 1, page: 1, page_size: 20 } }),
    );
    await user.route("**/api/public/capabilities", (r) =>
      r.fulfill({
        json: {
          mail_enabled: false,
          registration_verification: false,
          gateways: [{ id: "cryptomus", name: "Cryptomus" }],
          captcha: { enabled: false },
        },
      }),
    );
    let latestPayment = { order, items: [] as Record<string, unknown>[] };
    let holdRead = false;
    let releaseRead!: () => void,
      readStarted!: () => void,
      readFinished!: () => void;
    const started = new Promise<void>((resolve) => {
      readStarted = resolve;
    });
    const finished = new Promise<void>((resolve) => {
      readFinished = resolve;
    });
    await user.route("**/api/user/orders/999999/payments", async (r) => {
      const snapshot = latestPayment;
      if (holdRead) {
        holdRead = false;
        readStarted();
        await new Promise<void>((resolve) => {
          releaseRead = resolve;
        });
        await r.fulfill({ json: snapshot });
        readFinished();
      } else await r.fulfill({ json: snapshot });
    });
    let useWallet = false;
    await user.route("**/api/user/orders/999999/checkout", async (r) => {
      useWallet = r.request().postDataJSON().use_wallet;
      latestPayment = {
        order: { ...order, checkout_mode: "mixed", wallet_reserved: 400 },
        items: [
          {
            id: 999999,
            number: "ui-mixed",
            order_id: order.id,
            provider: "cryptomus",
            amount: 600,
            wallet_amount: 400,
            currency: "CNY",
            status: "pending",
            expires_at: new Date(Date.now() + 1800000).toISOString(),
            checkout: "https://pay.cryptomus.com/test",
            created_at: now,
          },
        ],
      };
      await r.fulfill({ json: latestPayment });
    });
    await user.route("**/api/user/orders/999999/query-payment", (r) =>
      r.fulfill({ json: latestPayment }),
    );
    await user.getByRole("link", { name: "订单账单", exact: true }).click();
    await user
      .getByRole("button", { name: "查看账单", exact: true })
      .first()
      .click();
    await user.getByLabel(/使用账户余额抵扣/).check();
    // A read started before checkout must not overwrite its newer result.
    holdRead = true;
    await user.evaluate(() => window.dispatchEvent(new Event("focus")));
    await started;
    await user.getByRole("button", { name: "Cryptomus", exact: true }).click();
    expect(useWallet).toBeTruthy();
    await expect(
      user.getByText(/已预付余额.*4\.00.*网关需支付.*6\.00/),
    ).toBeVisible();
    releaseRead();
    await finished;
    await expect(
      user.getByText(/已预付余额.*4\.00.*网关需支付.*6\.00/),
    ).toBeVisible();
    await user.route(
      "https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit",
      (r) =>
        r.fulfill({
          contentType: "application/javascript",
          body: `window.turnstile={render:function(el,opts){el.textContent='测试人机验证';opts.callback('mock-challenge-token');return 'widget-id'},remove:function(){}};`,
        }),
    );
    await user.route("**/api/public/capabilities", (r) =>
      r.fulfill({
        json: {
          mail_enabled: false,
          registration_verification: false,
          gateways: [],
          captcha: {
            enabled: true,
            available: true,
            site_key: "test-site-key",
          },
        },
      }),
    );
    expect(
      (
        await page.request.put("/api/admin/site", {
          headers,
          data: { name: "Northlink", registration_enabled: true },
        })
      ).ok(),
    ).toBeTruthy();
    await user.goto("/register");
    await expect(user.getByText("测试人机验证", { exact: true })).toBeVisible();
    expect(
      await user.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth + 1,
      ),
    ).toBeTruthy();
  } finally {
    await context.close();
  }
});

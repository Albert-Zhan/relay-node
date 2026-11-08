import { test, expect } from "@playwright/test";
import { adminLogin } from "./admin-session";

test("email verification and password recovery forms submit scoped codes", async ({
  page,
}) => {
  await page.route("**/api/public/site", (r) =>
    r.fulfill({
      json: {
        name: "Northlink",
        tagline: "账户与订阅",
        description: "账户与订阅",
        announcement: "",
        support_url: "",
        registration_enabled: true,
      },
    }),
  );
  await page.route("**/api/public/capabilities", (r) =>
    r.fulfill({
      json: {
        mail_enabled: true,
        registration_verification: true,
        gateways: [],
      },
    }),
  );
  await page.route("**/api/user/email-code", async (r) => {
    expect(["register", "reset"]).toContain(r.request().postDataJSON().purpose);
    await r.fulfill({
      status: 202,
      json: {
        challenge_id: "a".repeat(64),
        expires_in: 600,
        message: "验证码已发送，请检查邮箱",
      },
    });
  });
  await page.route("**/api/user/register", async (r) => {
    const b = r.request().postDataJSON();
    expect(b.challenge_id).toBe("a".repeat(64));
    expect(b.code).toBe("12345678");
    await r.fulfill({ status: 201, json: { role: "user" } });
  });
  await page.goto("/register");
  await page.getByLabel("姓名", { exact: true }).fill("Verified Buyer");
  await page
    .getByLabel("登录邮箱", { exact: true })
    .fill("verified-browser@example.com");
  await page
    .getByLabel("登录密码", { exact: false })
    .fill("verified-browser-password");
  await page
    .getByLabel("确认密码", { exact: true })
    .fill("verified-browser-password");
  await page
    .getByRole("button", { name: "发送邮箱验证码", exact: true })
    .click();
  await expect(page.getByRole("status")).toContainText("验证码已发送");
  await page.getByLabel("邮箱验证码", { exact: false }).fill("12345678");
  await page
    .getByRole("button", { name: "创建用户账户", exact: false })
    .click();
  await expect(
    page.getByRole("heading", { name: "注册成功", exact: true }),
  ).toBeVisible();
  await page.route("**/api/user/reset-password", async (r) => {
    const b = r.request().postDataJSON();
    expect(b.code).toBe("87654321");
    expect(b.password).toBe(b.password_confirmation);
    await r.fulfill({ json: { ok: true } });
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/forgot-password");
  await page
    .getByLabel("登录邮箱", { exact: true })
    .fill("verified-browser@example.com");
  await page
    .getByRole("button", { name: "发送邮箱验证码", exact: true })
    .click();
  await expect(page.getByRole("status")).toContainText("验证码已发送");
  await page.getByLabel("邮箱验证码", { exact: false }).fill("87654321");
  await page
    .getByLabel("新登录密码", { exact: false })
    .fill("reset-browser-password");
  await page
    .getByLabel("确认新密码", { exact: true })
    .fill("reset-browser-password");
  await page.screenshot({
    path: "test-results/email-recovery-mobile.png",
    fullPage: true,
  });
  await page
    .getByRole("button", { name: "验证并重置密码", exact: true })
    .click();
  await expect(page).toHaveURL(/\/login\?password=changed/);
  await expect(
    page.getByText("密码已更新，请重新登录。", { exact: true }),
  ).toBeVisible();
});

test("checkout opens hosted gateway and wallet refreshes after confirmed arrival", async ({
  page,
  browser,
}) => {
  test.setTimeout(60000);
  await adminLogin(page);
  const session = await (await page.request.get("/api/admin/session")).json();
  const headers = { "X-CSRF-Token": session.csrf_token };
  await page.request.put("/api/admin/site", {
    headers,
    data: { name: "Northlink", registration_enabled: true },
  });
  const context = await browser.newContext({
      viewport: { width: 390, height: 844 },
    }),
    user = await context.newPage();
  const email = `gateway-${Date.now()}@example.com`;
  let order: any = null,
    items: any[] = [];
  const errors: string[] = [];
  user.on("pageerror", (e) => errors.push(e.message));
  try {
    const registration = await context.request.post("/api/user/register", {
      data: {
        name: "Gateway Buyer",
        email,
        password: "gateway-browser-password",
        password_confirmation: "gateway-browser-password",
      },
    });
    expect(registration.status()).toBe(201);
    await user.route("**/api/public/capabilities", (r) =>
      r.fulfill({
        json: {
          mail_enabled: false,
          registration_verification: false,
          gateways: [
            { id: "alipay", name: "支付宝当面付" },
            { id: "cryptomus", name: "Cryptomus" },
          ],
        },
      }),
    );
    await user.route(/\/api\/user\/orders\/\d+\/payments$/, async (r) =>
      r.fulfill({ json: { order, items } }),
    );
    await user.route(/\/api\/user\/orders\/\d+\/checkout$/, async (r) => {
      const provider = r.request().postDataJSON().provider;
      items = [
        {
          id: 999,
          number: "payment-browser-001",
          provider,
          amount: order.amount,
          currency: "CNY",
          status: "pending",
          provider_status: "check",
          checkout: "https://pay.cryptomus.com/pay/browser-fixture",
          expires_at: new Date(Date.now() + 1800000).toISOString(),
          paid_at: null,
        },
      ];
      await r.fulfill({ json: { order, items } });
    });
    await user.route(/\/api\/user\/orders\/\d+\/query-payment$/, (r) =>
      r.fulfill({ json: { order, items } }),
    );
    await user.route("**/api/user/orders", async (r) => {
      if (r.request().method() !== "POST") {
        await r.continue();
        return;
      }
      const response = await r.fetch();
      order = await response.json();
      await r.fulfill({ response, json: order });
    });
    await user.goto("/login");
    await user.getByLabel("登录邮箱", { exact: true }).fill(email);
    await user
      .getByLabel("登录密码", { exact: false })
      .fill("gateway-browser-password");
    await user
      .getByRole("button", { name: "登录用户中心", exact: false })
      .click();
    await user.getByRole("link", { name: "我的钱包", exact: true }).click();
    await user.getByLabel("充值金额 / 元", { exact: true }).fill("8.00");
    await user
      .getByRole("button", { name: "创建充值订单", exact: true })
      .click();
    const dialog = user.getByRole("dialog");
    await expect(
      dialog.getByRole("button", { name: "支付宝当面付", exact: true }),
    ).toBeVisible();
    await dialog
      .getByRole("button", { name: "Cryptomus", exact: true })
      .click();
    await expect(
      dialog.getByRole("link", { name: "前往 Cryptomus 付款", exact: true }),
    ).toHaveAttribute("href", "https://pay.cryptomus.com/pay/browser-fixture");
    const bounds = await dialog.boundingBox();
    expect(bounds).not.toBeNull();
    expect(bounds!.x).toBeGreaterThanOrEqual(0);
    expect(bounds!.x + bounds!.width).toBeLessThanOrEqual(390);
    await user.screenshot({
      path: "test-results/payment-checkout-mobile.png",
      fullPage: true,
    });
    const paid = await page.request.post(`/api/admin/orders/${order.id}/pay`, {
      headers,
      data: { note: "Browser fixture confirmed arrival" },
    });
    expect(paid.ok()).toBeTruthy();
    order = await paid.json();
    items[0] = {
      ...items[0],
      status: "paid",
      paid_at: new Date().toISOString(),
      provider_status: "paid",
    };
    await expect(
      dialog.getByText("Cryptomus · 付款已确认", { exact: true }),
    ).toBeVisible({ timeout: 15000 });
    await dialog.getByRole("button", { name: "关闭", exact: true }).click();
    await expect(user.locator(".billing-amount")).toHaveText("¥8.00", {
      timeout: 15000,
    });
    expect(errors).toEqual([]);
    await page.getByRole("link", { name: "业务管理", exact: true }).click();
    await page.getByRole("button", { name: "支付网关", exact: true }).click();
    await expect(
      page.getByRole("heading", { name: "交易记录与查单", exact: true }),
    ).toBeVisible();
    await page.screenshot({
      path: "test-results/payment-admin.png",
      fullPage: true,
    });
  } finally {
    await context.close();
  }
});

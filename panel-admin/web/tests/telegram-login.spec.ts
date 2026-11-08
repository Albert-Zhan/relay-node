import { test, expect, type Page } from "@playwright/test";

async function loginMocks(page: Page) {
  await page.route("**/api/public/capabilities", (r) =>
    r.fulfill({
      json: {
        mail_enabled: false,
        registration_verification: false,
        gateways: [],
        telegram_login_enabled: true,
      },
    }),
  );
  await page.route("**/api/user/session", (r) =>
    r.fulfill({
      json: {
        role: "user",
        name: "Telegram Browser",
        email: "telegram@example.com",
        csrf_token: "browser-csrf",
      },
    }),
  );
  await page.route("**/api/user/profile", (r) =>
    r.fulfill({
      json: {
        role: "user",
        user: {
          id: 99,
          name: "Telegram Browser",
          email: "telegram@example.com",
          enabled: false,
          access_state: "disabled",
          quota: 0,
          upload: 0,
          download: 0,
          expires_at: null,
          speed_limit: 0,
          ip_limit: 0,
          created_at: new Date().toISOString(),
        },
        eligible_nodes: 0,
        daily: [],
      },
    }),
  );
  await page.route("**/api/user/notifications?**", (r) =>
    r.fulfill({ json: { items: [], total: 0, unread: 0 } }),
  );
  await page.route("**/api/user/billing", (r) =>
    r.fulfill({ json: { wallet: { balance: 0 }, service: null, queued: 0 } }),
  );
}
test("Telegram login waits for private approval, account confirmation and MFA", async ({
  page,
}) => {
  await loginMocks(page);
  let state = "pending",
    completed = 0;
  const flow = {
    status: "pending",
    verification_code: "ABCD-1234",
    expires_at: new Date(Date.now() + 300000).toISOString(),
    bot_url:
      "https://t.me/panel_test_bot?start=login_0123456789abcdef0123456789abcdef",
  };
  await page.route("**/api/user/telegram-login/start", (r) =>
    r.fulfill({ status: 201, json: flow }),
  );
  await page.route("**/api/user/telegram-login/status", (r) =>
    r.fulfill({
      json: {
        status: state,
        expires_at: flow.expires_at,
        mfa_required: true,
        ...(state === "approved"
          ? {
              account_name: "Telegram Browser",
              account_hint: "***@example.com",
            }
          : {}),
      },
    }),
  );
  await page.route("**/api/user/telegram-login/complete", (r) => {
    const data = r.request().postDataJSON();
    expect(data.confirm).toBe(true);
    completed++;
    return data.code === "654321"
      ? r.fulfill({ json: { role: "user" } })
      : r.fulfill({ status: 401, json: { error: "动态验证码无效" } });
  });
  await page.goto("/login");
  await page
    .getByRole("button", { name: "使用 Telegram 登录", exact: true })
    .click();
  await expect(page.getByText("ABCD-1234", { exact: true })).toBeVisible();
  await expect(
    page.getByRole("link", { name: "打开 Telegram 确认" }),
  ).toHaveAttribute("href", flow.bot_url);
  expect(completed).toBe(0);
  state = "confirming";
  await expect(page.getByRole("status")).toContainText(
    "等待你在 Telegram 中确认",
  );
  state = "approved";
  await expect(
    page.getByText("***@example.com", { exact: false }),
  ).toBeVisible();
  expect(completed).toBe(0);
  await page.getByLabel("这是我要登录的账户").check();
  await page.getByLabel("Telegram 登录动态验证码或恢复码").fill("000000");
  await page.getByRole("button", { name: "确认并登录", exact: true }).click();
  await expect(page.getByRole("alert")).toContainText("动态验证码无效");
  await expect(page).toHaveURL(/\/login$/);
  await page.getByLabel("Telegram 登录动态验证码或恢复码").fill("654321");
  await page.getByRole("button", { name: "确认并登录", exact: true }).click();
  await expect(page).toHaveURL(/\/user$/);
  await expect(
    page.getByRole("heading", { name: "你好，Telegram Browser", exact: true }),
  ).toBeVisible();
  expect(completed).toBe(2);
});

test("Telegram login cancellation and expiry can restart on mobile", async ({
  page,
}) => {
  await loginMocks(page);
  let cancelled = 0,
    starts = 0;
  await page.route("**/api/user/telegram-login/start", (r) =>
    r.fulfill({
      status: 201,
      json: {
        status: "pending",
        verification_code: "AAAA-BBBB",
        bot_url: "https://t.me/panel_test_bot?start=login_test",
        expires_at: new Date(
          Date.now() + (++starts === 1 ? 300000 : -1000),
        ).toISOString(),
      },
    }),
  );
  await page.route("**/api/user/telegram-login/status", (r) =>
    r.fulfill({ json: { status: "pending" } }),
  );
  await page.route("**/api/user/telegram-login/cancel", (r) => {
    cancelled++;
    return r.fulfill({ json: { ok: true } });
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/login");
  await page
    .getByRole("button", { name: "使用 Telegram 登录", exact: true })
    .click();
  await page
    .getByRole("button", { name: "取消 Telegram 登录", exact: true })
    .click();
  await expect(
    page.getByRole("button", { name: "使用 Telegram 登录", exact: true }),
  ).toBeVisible();
  expect(cancelled).toBe(1);
  await page
    .getByRole("button", { name: "使用 Telegram 登录", exact: true })
    .click();
  await expect(page.getByRole("status")).toContainText("已结束或过期");
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth + 1,
    ),
  ).toBeTruthy();
});

test("bound user explicitly enables Telegram login with existing security fields", async ({
  page,
}) => {
  await loginMocks(page);
  let enabled = false;
  const prefs = {
    email_enabled: false,
    telegram_enabled: false,
    daily_usage: false,
    low_traffic: true,
    expiry: true,
    payments: true,
    plans: true,
    tickets: true,
    maintenance: true,
    announcements: true,
    bot_subscription: false,
    low_traffic_percent: 10,
    expiry_days: 3,
  };
  await page.route("**/api/user/notification-preferences", (r) =>
    r.fulfill({ json: prefs }),
  );
  await page.route("**/api/user/telegram", (r) =>
    r.fulfill({
      json: {
        enabled: true,
        username: "panel_test_bot",
        binding: {
          telegram_id: 7001,
          username: "bound_user",
          created_at: new Date().toISOString(),
          login_enabled: enabled,
        },
      },
    }),
  );
  await page.route("**/api/user/telegram/login", (r) => {
    expect(r.request().headers()["x-csrf-token"]).toBe("browser-csrf");
    expect(r.request().postDataJSON()).toEqual({
      enabled: !enabled,
      password: "current-password",
      code: "654321",
    });
    enabled = !enabled;
    return r.fulfill({ json: { ok: true, login_enabled: enabled } });
  });
  await page.goto("/user#/notifications");
  const form = page
    .locator("form")
    .filter({ has: page.getByLabel("当前密码", { exact: true }) });
  await form.getByLabel("当前密码", { exact: true }).fill("current-password");
  await form
    .getByLabel("双重认证码 / 恢复码（已开启时必填）", { exact: true })
    .fill("654321");
  await form
    .getByRole("button", { name: "开启 Telegram 登录", exact: true })
    .click();
  await expect(
    form.getByRole("button", { name: "关闭 Telegram 登录", exact: true }),
  ).toBeVisible();
  await expect(form.getByLabel("当前密码", { exact: true })).toHaveValue("");
  expect(enabled).toBeTruthy();
});

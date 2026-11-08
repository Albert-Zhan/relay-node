import { test, expect } from "@playwright/test";
import { randomUUID } from "node:crypto";
import { adminLogin } from "./admin-session";

test("administrator schedules billing while user reads own audit, history, daily preferences and rate curve", async ({
  page,
  browser,
}) => {
  test.setTimeout(120000);
  page.setDefaultTimeout(15000);
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await adminLogin(page);
  const session = await (await page.request.get("/api/admin/session")).json(),
    headers = { "X-CSRF-Token": session.csrf_token };
  const node = await (
    await page.request.post("/api/admin/nodes", {
      headers,
      data: {
        name: "Activity Browser Node",
        address: "activity.example.com",
        protocol: "ss2022",
        enabled: true,
        traffic_rate: 1,
        settings: { port: 25443, method: "2022-blake3-aes-128-gcm" },
      },
    })
  ).json();
  expect(node.id).toBeGreaterThan(0);
  await page.getByRole("link", { name: "节点管理", exact: true }).click();
  let row = page.getByRole("row").filter({ hasText: "Activity Browser Node" });
  await row.getByRole("button", { name: "计费策略", exact: true }).click();
  let dialog = page.getByRole("dialog");
  await dialog.getByLabel("基础计费倍率", { exact: true }).fill("1.25");
  await dialog.getByLabel("计费时区", { exact: true }).fill("Asia/Shanghai");
  await dialog
    .getByRole("button", { name: "添加倍率时段", exact: true })
    .click();
  await expect(
    dialog.getByRole("img", { name: "周一计费倍率曲线", exact: true }),
  ).toBeVisible();
  await dialog
    .getByRole("button", { name: "保存计费策略", exact: true })
    .click();
  await expect(dialog).not.toBeVisible();
  await expect(row).toContainText("1.25×");
  await row.getByRole("button", { name: "计费策略", exact: true }).click();
  dialog = page.getByRole("dialog");
  await expect(dialog.getByLabel("时段 1 倍率", { exact: true })).toHaveValue(
    "0.5",
  );
  await dialog
    .getByRole("button", { name: "添加倍率时段", exact: true })
    .click();
  await dialog
    .getByRole("button", { name: "保存计费策略", exact: true })
    .click();
  await expect(dialog.getByRole("alert")).toContainText("不能重叠");
  await dialog.getByRole("button", { name: "删除时段 2", exact: true }).click();
  await dialog.getByLabel("时段 1 倍率", { exact: true }).fill("0.75");
  await dialog
    .getByRole("button", { name: "保存计费策略", exact: true })
    .click();
  await expect(dialog).not.toBeVisible();
  await page.getByRole("link", { name: "运营管理", exact: true }).click();
  await page
    .getByRole("button", { name: "用户日志与日报", exact: true })
    .click();
  await page.getByLabel("订阅历史保留天数", { exact: true }).fill("180");
  await page.getByLabel("用量日报发送小时（UTC）", { exact: true }).fill("2");
  await page
    .getByRole("button", { name: "保存用户日志设置", exact: true })
    .click();
  await expect(
    page.getByText("用户日志与日报设置已保存", { exact: true }),
  ).toBeVisible();
  const account = await (
    await page.request.post("/api/admin/users", {
      headers,
      data: {
        name: "Activity Browser",
        enabled: true,
        quota: 1024 ** 3,
        node_ids: [node.id],
      },
    })
  ).json();
  expect(account.id).toBeGreaterThan(0);
  const email = `activity-${Date.now()}@example.com`,
    password = "activity-browser-password";
  expect(
    (
      await page.request.put(`/api/admin/users/${account.id}/account`, {
        headers,
        data: { email, password, disabled: false },
      })
    ).ok(),
  ).toBeTruthy();
  const rule = await (
    await page.request.post("/api/admin/detection/rules", {
      headers,
      data: {
        name: "Activity browser rule",
        match_type: "domain",
        value: "restricted.example",
        action: "block",
        enabled: true,
        node_id: node.id,
      },
    })
  ).json();
  expect(rule.id).toBeGreaterThan(0);
  const detail = await (
      await page.request.get(`/api/admin/nodes/${node.id}`)
    ).json(),
    stamp = Math.floor(Date.now() / 1000);
  expect(
    (
      await page.request.post(
        `/mod_mu/users/detectlog?node_id=${node.id}&key=${detail.api_key}`,
        {
          data: {
            data: [
              {
                list_id: rule.id,
                user_id: account.id,
                event_id: randomUUID(),
                destination: "tcp:restricted.example:443",
                action: "block",
                count: 3,
                first_seen: stamp,
                last_seen: stamp,
              },
            ],
          },
        },
      )
    ).ok(),
  ).toBeTruthy();
  expect(
    (
      await page.request.post("/api/node/v1/traffic", {
        headers: { Authorization: `Bearer ${detail.api_key}` },
        data: {
          batch_id: randomUUID(),
          collected_at: stamp,
          data: [{ user_id: account.id, u: 1024 ** 2, d: 2 * 1024 ** 2 }],
        },
      })
    ).ok(),
  ).toBeTruthy();
  const context = await browser.newContext({
      viewport: { width: 1440, height: 1000 },
    }),
    user = await context.newPage();
  user.on("pageerror", (e) => errors.push(e.message));
  try {
    await user.goto("/login");
    await user.getByLabel("登录邮箱", { exact: true }).fill(email);
    await user.getByLabel("登录密码", { exact: false }).fill(password);
    await user
      .getByRole("button", { name: "登录用户中心", exact: false })
      .click();
    await expect(
      user.getByRole("heading", {
        name: "你好，Activity Browser",
        exact: true,
      }),
    ).toBeVisible();
    await user
      .getByRole("link", { name: "审计规则与记录", exact: true })
      .click();
    row = user.getByRole("row").filter({ hasText: "Activity browser rule" });
    await expect(row).toContainText("tcp:restricted.example:443");
    await expect(row).toContainText("阻断 · 3");
    await user
      .getByRole("button", { name: "适用审计规则", exact: true })
      .click();
    await expect(
      user.getByRole("row").filter({ hasText: "Activity browser rule" }),
    ).toContainText("restricted.example");
    const userSession = await (
      await context.request.get("/api/user/session")
    ).json();
    const sub = await (
      await context.request.post("/api/user/subscription", {
        headers: { "X-CSRF-Token": userSession.csrf_token },
      })
    ).json();
    expect(sub.initialized).toBe(true);
    const result = await context.request.get(new URL(sub.urls.xray).pathname);
    expect(result.status()).toBe(200);
    await user.getByRole("link", { name: "我的订阅", exact: true }).click();
    await expect(
      user.getByRole("heading", { name: "长期订阅历史", exact: true }),
    ).toBeVisible();
    await expect(
      user.getByRole("row").filter({ hasText: "xray" }),
    ).toContainText("200");
    await user.getByLabel("订阅历史响应状态", { exact: true }).fill("404");
    await user
      .getByRole("button", { name: "查询订阅历史", exact: true })
      .click();
    await expect(
      user.getByText("暂无持久化订阅记录", { exact: true }),
    ).toBeVisible();
    await user
      .getByRole("link", { name: "消息与 Telegram", exact: true })
      .click();
    await user
      .getByRole("checkbox", {
        name: "每日用量报告（上一 UTC 自然日）",
        exact: true,
      })
      .check();
    await user
      .getByRole("button", { name: "保存消息偏好", exact: true })
      .click();
    await expect
      .poll(
        async () =>
          (
            await (
              await context.request.get("/api/user/notification-preferences")
            ).json()
          ).daily_usage,
      )
      .toBe(true);
    await user
      .getByRole("link", { name: "服务状态与用量", exact: true })
      .click();
    await expect(
      user.getByRole("columnheader", { name: "倍率计费用量", exact: true }),
    ).toBeVisible();
    await user
      .getByRole("button", { name: "查看倍率曲线", exact: true })
      .click();
    dialog = user.getByRole("dialog");
    await expect(
      dialog.getByRole("img", { name: "周一计费倍率曲线", exact: true }),
    ).toBeVisible();
    await expect(
      dialog.getByRole("cell", { name: "0.75×", exact: true }),
    ).toBeVisible();
    await expect(
      dialog.getByRole("button", { name: "保存计费策略", exact: true }),
    ).toHaveCount(0);
    await user.setViewportSize({ width: 390, height: 844 });
    expect(
      await user.evaluate(
        () => document.documentElement.scrollWidth <= window.innerWidth,
      ),
    ).toBeTruthy();
    await user.screenshot({
      path: "test-results/activity-user-rate-mobile.png",
      fullPage: true,
    });
    await dialog.getByRole("button", { name: "关闭", exact: true }).click();
    await user.goto("/user#/activity");
    await expect(
      user.getByRole("heading", { name: "审计规则与记录", exact: true }),
    ).toBeVisible();
    expect(
      await user.evaluate(
        () => document.documentElement.scrollWidth <= window.innerWidth,
      ),
    ).toBeTruthy();
    await user.screenshot({
      path: "test-results/activity-user-audit-mobile.png",
      fullPage: true,
    });
    expect(errors).toEqual([]);
  } finally {
    await context.close();
  }
});

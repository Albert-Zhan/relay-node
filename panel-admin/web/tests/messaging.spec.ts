import { test, expect } from "@playwright/test";
import { adminLogin } from "./admin-session";
test("message preferences, unread inbox, group rules and reviewed announcements", async ({
  page,
  browser,
}) => {
  test.setTimeout(120000);
  const context = await browser.newContext(),
    user = await context.newPage(),
    errors: string[] = [];
  user.on("pageerror", (e) => errors.push(e.message));
  page.on("pageerror", (e) => errors.push(e.message));
  try {
    await adminLogin(page);
    const session = await (await page.request.get("/api/admin/session")).json(),
      headers = { "X-CSRF-Token": session.csrf_token };
    expect(
      (
        await page.request.put("/api/admin/site", {
          headers,
          data: { name: "Northlink", registration_enabled: true },
        })
      ).ok(),
    ).toBeTruthy();
    const email = `messaging-${Date.now()}@example.com`,
      password = "messaging-browser-password";
    expect(
      (
        await context.request.post("/api/user/register", {
          data: {
            name: "Messaging Browser",
            email,
            password,
            password_confirmation: password,
          },
        })
      ).status(),
    ).toBe(201);
    await user.goto("/login");
    await user.getByLabel("登录邮箱", { exact: true }).fill(email);
    await user.getByLabel("登录密码", { exact: false }).fill(password);
    await user
      .getByRole("button", { name: "登录用户中心", exact: false })
      .click();
    await expect(
      user.getByRole("heading", {
        name: "你好，Messaging Browser",
        exact: true,
      }),
    ).toBeVisible();
    const profile = await (await user.request.get("/api/user/profile")).json();
    expect(
      (
        await page.request.post(`/api/admin/users/${profile.user.id}/wallet`, {
          headers,
          data: {
            amount: 1234,
            note: "Messaging test credit",
            request_id: `notice-${Date.now()}`,
          },
        })
      ).ok(),
    ).toBeTruthy();
    await user
      .getByRole("link", { name: "消息与 Telegram", exact: true })
      .click();
    await expect(
      user.getByRole("heading", { name: "消息与 Telegram", exact: true }),
    ).toBeVisible();
    await expect(
      user.getByText("账户余额已到账", { exact: true }),
    ).toBeVisible();
    await expect(
      user.getByText("管理员尚未启用 Telegram 机器人。", { exact: true }),
    ).toBeVisible();
    await user.getByLabel("剩余流量阈值（%）", { exact: true }).fill("15");
    await user.getByLabel("提前提醒天数", { exact: true }).fill("5");
    await user
      .getByRole("button", { name: "保存消息偏好", exact: true })
      .click();
    await expect(
      user.getByText("消息偏好已保存", { exact: true }),
    ).toBeVisible();
    await user
      .getByRole("button", { name: "全部标为已读", exact: true })
      .click();
    await expect(
      user.getByRole("button", { name: "全部标为已读", exact: true }),
    ).toBeDisabled();
    await user.setViewportSize({ width: 390, height: 844 });
    expect(
      await user.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth + 1,
      ),
    ).toBeTruthy();
    await user.screenshot({
      path: "test-results/notification-center-mobile.png",
      fullPage: true,
    });
    await page
      .getByRole("link", { name: "通知与 Telegram", exact: true })
      .click();
    await expect(
      page.getByRole("heading", { name: "Telegram 与通知", exact: true }),
    ).toBeVisible();
    await expect(
      page.getByRole("button", {
        name: "注册 Webhook 与私聊菜单",
        exact: true,
      }),
    ).toBeDisabled();
    await page.getByRole("button", { name: "群组管理", exact: true }).click();
    await page.getByRole("button", { name: "添加群组", exact: true }).click();
    let dialog = page.getByRole("dialog");
    await dialog
      .getByLabel("群名称", { exact: true })
      .fill("Messaging Test Group");
    await dialog
      .getByLabel("Telegram 群 ID（负数）", { exact: true })
      .fill("-1007654321");
    await expect(
      dialog.getByLabel("服务失效后自动移出已观察到的成员", { exact: true }),
    ).not.toBeChecked();
    await dialog
      .getByLabel("入群必须拥有有效服务（含剩余流量）", { exact: true })
      .check();
    await expect(
      dialog.getByLabel("入群必须绑定面板账户", { exact: true }),
    ).toBeChecked();
    await dialog
      .getByLabel("允许管理员向此群推送公告", { exact: true })
      .check();
    await dialog
      .getByRole("button", { name: "保存群规则", exact: true })
      .click();
    await expect(dialog).not.toBeVisible();
    await expect(
      page.getByRole("heading", { name: /Messaging Test Group/ }),
    ).toBeVisible();
    await page.getByRole("button", { name: "公告推送", exact: true }).click();
    await page
      .getByLabel("标题", { exact: true })
      .fill("Messaging browser announcement");
    await page
      .getByLabel("正文", { exact: true })
      .fill("<script>plain text notice</script>");
    await page
      .getByRole("button", { name: "预览发送内容", exact: true })
      .click();
    dialog = page.getByRole("dialog");
    await expect(dialog).toContainText("<script>plain text notice</script>");
    await dialog.getByRole("button", { name: "返回修改", exact: true }).click();
    expect(
      (
        await (await page.request.get("/api/admin/messaging/broadcasts")).json()
      ).items.some(
        (r: { title: string }) => r.title === "Messaging browser announcement",
      ),
    ).toBeFalsy();
    await page
      .getByRole("button", { name: "预览发送内容", exact: true })
      .click();
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "确认加入发送队列", exact: true })
      .click();
    await expect(page.getByRole("dialog")).not.toBeVisible();
    await expect
      .poll(
        async () => {
          const inbox = await (
            await user.request.get("/api/user/notifications")
          ).json();
          return inbox.items.some(
            (r: { title: string }) =>
              r.title === "Messaging browser announcement",
          );
        },
        { timeout: 30000 },
      )
      .toBeTruthy();
    await user
      .getByRole("button", { name: "刷新消息与绑定状态", exact: true })
      .click();
    await expect(
      user.getByRole("heading", {
        name: "Messaging browser announcement",
        exact: true,
      }),
    ).toBeVisible();
    await expect(
      user.getByText("<script>plain text notice</script>", { exact: true }),
    ).toBeVisible();
    expect(errors).toEqual([]);
  } finally {
    await context.close();
  }
});

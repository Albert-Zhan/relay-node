import { test, expect, type BrowserContext, type Page } from "@playwright/test";
import { createHmac } from "node:crypto";
import { adminLogin } from "./admin-session";
const password = "services-browser-password";
async function setupUser(page: Page, context: BrowserContext, name: string) {
  await adminLogin(page);
  const session = await (await page.request.get("/api/admin/session")).json();
  const headers = { "X-CSRF-Token": session.csrf_token };
  expect(
    (
      await page.request.put("/api/admin/site", {
        headers,
        data: { name: "Northlink", registration_enabled: true },
      })
    ).ok(),
  ).toBeTruthy();
  const email = `${name.toLowerCase().replace(/[^a-z0-9]/g, "-")}-${Date.now()}@example.com`;
  expect(
    (
      await context.request.post("/api/user/register", {
        data: { name, email, password, password_confirmation: password },
      })
    ).status(),
  ).toBe(201);
  return { email, headers };
}
async function login(page: Page, email: string) {
  await page.goto("/login");
  await page.getByLabel("登录邮箱", { exact: true }).fill(email);
  await page.getByLabel("登录密码", { exact: false }).fill(password);
  await page
    .getByRole("button", { name: "登录用户中心", exact: false })
    .click();
}
function totp(key: string, offset = 0) {
  const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";
  let bits = "";
  for (const c of key) bits += alphabet.indexOf(c).toString(2).padStart(5, "0");
  const bytes = Buffer.from(
    Array.from({ length: Math.floor(bits.length / 8) }, (_, i) =>
      parseInt(bits.slice(i * 8, i * 8 + 8), 2),
    ),
  );
  const msg = Buffer.alloc(8);
  msg.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30000) + offset));
  const sum = createHmac("sha1", bytes).update(msg).digest(),
    at = sum[sum.length - 1] & 15;
  return ((sum.readUInt32BE(at) & 0x7fffffff) % 1000000)
    .toString()
    .padStart(6, "0");
}
async function noOverflow(page: Page) {
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth + 1,
    ),
  ).toBeTruthy();
}

test("user and administrator handle a ticket, publish help, and show client and status tools", async ({
  page,
  browser,
}) => {
  test.setTimeout(120000);
  const context = await browser.newContext(),
    user = await context.newPage(),
    errors: string[] = [];
  user.on("pageerror", (e) => errors.push(e.message));
  try {
    const { email, headers } = await setupUser(
      page,
      context,
      "Support Browser",
    );
    await login(user, email);
    await expect(
      user.getByRole("heading", { name: "你好，Support Browser", exact: true }),
    ).toBeVisible();
    const profile = await (await user.request.get("/api/user/profile")).json();
    const node = await (
      await page.request.post("/api/admin/nodes", {
        headers,
        data: {
          name: "Services Node",
          address: "services.example.com",
          protocol: "ss2022",
          enabled: true,
          traffic_rate: 1,
          settings: { port: 22443, method: "2022-blake3-aes-128-gcm" },
        },
      })
    ).json();
    expect(node.id).toBeGreaterThan(0);
    expect(
      (
        await page.request.put(`/api/admin/users/${profile.user.id}`, {
          headers,
          data: {
            name: "Support Browser",
            enabled: true,
            quota: 10 * 1024 ** 3,
            node_ids: [node.id],
            ip_limit: 2,
          },
        })
      ).ok(),
    ).toBeTruthy();
    await user.getByRole("link", { name: "我的工单", exact: true }).click();
    await user.getByRole("button", { name: "提交工单", exact: true }).click();
    let dialog = user.getByRole("dialog");
    await dialog
      .getByLabel("问题标题", { exact: true })
      .fill("Client connection help");
    await dialog
      .getByLabel("问题描述", { exact: false })
      .fill("Using the desktop client, import needs help.");
    await dialog
      .getByRole("button", { name: "确认提交工单", exact: true })
      .click();
    await expect(user.getByRole("dialog")).toContainText(
      "Using the desktop client",
    );
    await user
      .getByRole("dialog")
      .getByRole("button", { name: "关闭", exact: true })
      .click();
    await page.getByRole("link", { name: "支持与教程", exact: true }).click();
    await page.getByRole("button", { name: /Client connection help/ }).click();
    let ad = page.getByRole("dialog");
    await ad
      .getByLabel("回复内容", { exact: true })
      .fill("Please select the Mihomo format and import again.");
    await ad.getByRole("button", { name: "发送回复", exact: true }).click();
    await expect(
      ad.getByText("Please select the Mihomo format and import again.", {
        exact: true,
      }),
    ).toBeVisible();
    await ad.getByRole("button", { name: "关闭", exact: true }).click();
    await user.getByRole("button", { name: "刷新工单", exact: true }).click();
    await user.getByRole("button", { name: /Client connection help/ }).click();
    dialog = user.getByRole("dialog");
    await expect(
      dialog.getByText("Please select the Mihomo format and import again.", {
        exact: true,
      }),
    ).toBeVisible();
    await dialog.getByRole("button", { name: "关闭工单", exact: true }).click();
    await expect(
      dialog.getByText("工单已关闭。需要继续沟通时可以重新打开。", {
        exact: true,
      }),
    ).toBeVisible();
    await dialog.getByRole("button", { name: "关闭", exact: true }).click();
    await page.getByRole("button", { name: "帮助文章", exact: true }).click();
    await page
      .getByRole("button", { name: "新建帮助文章", exact: true })
      .click();
    ad = page.getByRole("dialog");
    await ad.getByLabel("文章标题", { exact: true }).fill("Browser guide");
    await ad
      .getByLabel("教程正文", { exact: false })
      .fill("First update the client.\nThen update the subscription.");
    await ad.getByLabel("发布文章", { exact: true }).check();
    await ad.getByRole("button", { name: "保存帮助文章", exact: true }).click();
    await expect(ad).not.toBeVisible();
    await user.getByRole("link", { name: "帮助中心", exact: true }).click();
    await user.getByLabel("使用平台", { exact: true }).selectOption("all");
    await user.getByLabel("搜索帮助", { exact: true }).fill("Browser guide");
    await user.getByRole("button", { name: "搜索教程", exact: true }).click();
    await user.getByRole("button", { name: /Browser guide/ }).click();
    await expect(user.getByRole("dialog")).toContainText(
      "Then update the subscription.",
    );
    await user
      .getByRole("dialog")
      .getByRole("button", { name: "关闭", exact: true })
      .click();
    await page.getByRole("button", { name: "维护公告", exact: true }).click();
    await page
      .getByRole("button", { name: "新建维护公告", exact: true })
      .click();
    ad = page.getByRole("dialog");
    await ad
      .getByLabel("维护标题", { exact: true })
      .fill("Global service notice");
    await ad
      .getByLabel("维护说明", { exact: true })
      .fill("Scheduled service review.");
    await ad.getByRole("button", { name: "保存维护公告", exact: true }).click();
    await expect(ad).not.toBeVisible();
    await user
      .getByRole("link", { name: "服务状态与用量", exact: true })
      .click();
    await expect(
      user.getByText("维护中 · Global service notice", { exact: true }),
    ).toBeVisible();
    await expect(
      user.getByRole("heading", { name: "Services Node", exact: true }),
    ).toBeVisible();
    await user.getByRole("button", { name: "最近 7 天", exact: true }).click();
    await expect(
      user.getByRole("heading", { name: "用量查询", exact: true }),
    ).toBeVisible();
    await user.setViewportSize({ width: 390, height: 844 });
    await noOverflow(user);
    await user.screenshot({
      path: "test-results/services-status-mobile.png",
      fullPage: true,
    });
    await user.setViewportSize({ width: 1440, height: 1000 });
    await user.getByRole("link", { name: "我的订阅", exact: true }).click();
    await user.getByRole("button", { name: "创建订阅", exact: true }).click();
    await user
      .getByLabel("客户端平台", { exact: true })
      .selectOption("windows");
    await user
      .getByLabel("目标客户端", { exact: true })
      .selectOption("flclash");
    await expect(
      user.getByRole("link", { name: "一键导入 FlClash", exact: true }),
    ).toHaveAttribute("href", /^flclash:\/\/install-config\?url=http/);
    await user
      .getByRole("button", { name: "显示订阅二维码", exact: true })
      .click();
    const qr = user.getByRole("img", {
      name: "当前订阅格式二维码",
      exact: true,
    });
    await expect(qr).toBeVisible();
    await expect
      .poll(() => qr.evaluate((img) => (img as HTMLImageElement).naturalWidth))
      .toBeGreaterThan(0);
    await qr.scrollIntoViewIfNeeded();
    const qrBounds = await qr.boundingBox();
    expect(qrBounds).not.toBeNull();
    expect(qrBounds!.height).toBeGreaterThan(200);
    await user.screenshot({
      path: "test-results/services-client-access.png",
      fullPage: true,
    });
    await page
      .getByRole("button", { name: "客户端与下载", exact: true })
      .click();
    await expect(
      page.getByRole("row").filter({ hasText: "FlClash" }),
    ).toBeVisible();
    await page.screenshot({
      path: "test-results/services-admin-clients.png",
      fullPage: true,
    });
    expect(errors).toEqual([]);
  } finally {
    await context.close();
  }
});

test("profile editing, authenticator enrollment, factor login and other-session revocation", async ({
  page,
  browser,
}) => {
  test.setTimeout(90000);
  const first = await browser.newContext(),
    user = await first.newPage(),
    second = await browser.newContext(),
    other = await second.newPage();
  try {
    const { email } = await setupUser(page, first, "Safety Browser");
    await login(user, email);
    await user.getByRole("link", { name: "账户安全", exact: true }).click();
    await user.getByLabel("显示名称", { exact: true }).fill("Updated Safety");
    await user
      .getByRole("button", { name: "保存个人资料", exact: true })
      .click();
    await expect(user.getByRole("status")).toContainText("个人资料已更新");
    await user.getByLabel("双重认证操作密码", { exact: true }).fill(password);
    await user
      .getByRole("button", { name: "设置双重认证", exact: true })
      .click();
    const key = await user
      .getByLabel("认证器手动密钥", { exact: true })
      .inputValue();
    await user.getByLabel("认证器验证码", { exact: false }).fill(totp(key, -1));
    await user
      .getByRole("button", { name: "确认启用双重认证", exact: true })
      .click();
    await expect(
      user.getByRole("heading", { name: "保存你的恢复码", exact: true }),
    ).toBeVisible();
    const recovery = await user
      .locator(".services-code-grid code")
      .first()
      .textContent();
    expect(recovery).toBeTruthy();
    await user.screenshot({
      path: "test-results/services-security-desktop.png",
      fullPage: true,
    });
    await login(other, email);
    await expect(
      other.getByLabel("登录动态验证码或恢复码", { exact: false }),
    ).toBeVisible();
    await other
      .getByLabel("登录动态验证码或恢复码", { exact: false })
      .fill(totp(key));
    await other
      .getByRole("button", { name: "验证并登录", exact: false })
      .click();
    await expect(
      other.getByRole("heading", { name: "你好，Updated Safety", exact: true }),
    ).toBeVisible();
    await user.reload();
    await expect(
      user.getByRole("button", { name: "退出其他会话", exact: true }),
    ).toBeEnabled();
    await user
      .getByRole("button", { name: "退出其他会话", exact: true })
      .click();
    await expect(user.getByRole("status")).toContainText("其他登录会话已退出");
    expect((await other.request.get("/api/user/session")).status()).toBe(401);
    await user.getByLabel("双重认证操作密码", { exact: true }).fill(password);
    await user
      .getByLabel("动态验证码或恢复码", { exact: false })
      .fill(recovery!);
    await user
      .getByRole("button", { name: "关闭双重认证", exact: true })
      .click();
    await expect(
      user.getByRole("button", { name: "设置双重认证", exact: true }),
    ).toBeVisible();
    await user.setViewportSize({ width: 390, height: 844 });
    await noOverflow(user);
    await user.screenshot({
      path: "test-results/services-security-mobile.png",
      fullPage: true,
    });
  } finally {
    await first.close();
    await second.close();
  }
});

import { test, expect, type Page } from "@playwright/test";
async function adminLogin(page: Page) {
  await page.goto("/admin");
  await page
    .getByLabel("用户名", { exact: true })
    .fill(process.env.PANEL_TEST_ADMIN_NAME || "admin");
  await page
    .getByLabel("密码", { exact: true })
    .fill(process.env.PANEL_TEST_ADMIN_PASSWORD || "browser-test-password");
  await page.getByRole("button", { name: "登录管理后台" }).click();
  await expect(
    page.getByRole("heading", { name: "概览", exact: true }),
  ).toBeVisible();
}
async function userLogin(page: Page, email: string, password: string) {
  await page.goto("/login");
  await page.getByLabel("登录邮箱", { exact: true }).fill(email);
  await page.getByLabel("登录密码", { exact: true }).fill(password);
  await page.getByRole("button", { name: "登录用户中心" }).click();
  await expect(page.getByRole("heading", { name: /你好，/ })).toBeVisible();
}
async function noOverflow(page: Page) {
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth + 1,
    ),
  ).toBeTruthy();
}
test("public website, registration, user portal and administrator account controls", async ({
  page,
  browser,
}) => {
  test.setTimeout(90000);
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await adminLogin(page);
  await page.getByRole("link", { name: "设置", exact: true }).click();
  await page.getByLabel("站点名称", { exact: true }).fill("Northlink");
  await page.getByLabel("站点标语").fill("连接与订阅，一处掌握。");
  await page
    .getByLabel("官网介绍")
    .fill("在用户中心查看你的流量、节点与订阅，随时了解服务状态。");
  await page
    .getByLabel("站点公告")
    .fill("欢迎使用用户中心。\n<script>window.portalInjected=true</script>");
  await page.getByLabel("开放用户注册").check();
  await page.getByRole("button", { name: "保存站点设置" }).click();
  await expect(page.getByRole("status")).toContainText("官网与注册设置已保存");
  const context = await browser.newContext({
      viewport: { width: 1440, height: 1000 },
    }),
    user = await context.newPage();
  user.on("pageerror", (e) => errors.push(e.message));
  try {
    const loaded: string[] = [];
    user.on("request", (r) => loaded.push(r.url()));
    await user.goto("/");
    await expect(
      user.getByRole("heading", { name: /一个账户，\s*管理你的连接。/ }),
    ).toBeVisible();
    await expect(
      user.getByText("<script>window.portalInjected=true</script>", {
        exact: false,
      }),
    ).toBeVisible();
    expect(await user.evaluate(() => "portalInjected" in window)).toBe(false);
    expect(loaded.some((u) => /\/assets\/App-/.test(u))).toBe(false);
    await noOverflow(user);
    await user.screenshot({
      path: "test-results/portal-home-desktop.png",
      fullPage: true,
    });
    await user.setViewportSize({ width: 390, height: 844 });
    await noOverflow(user);
    await user.screenshot({
      path: "test-results/portal-home-mobile.png",
      fullPage: true,
    });
    await user.setViewportSize({ width: 1440, height: 1000 });
    await user.goto("/register");
    const email = `portal-${Date.now()}@example.com`;
    const password = "portal-browser-password";
    await user.getByLabel("姓名", { exact: true }).fill("Portal Browser");
    await user.getByLabel("登录邮箱", { exact: true }).fill(email);
    await user.getByLabel("登录密码", { exact: false }).fill(password);
    await user.getByLabel("确认密码", { exact: true }).fill(password);
    await user.screenshot({
      path: "test-results/portal-register.png",
      fullPage: true,
    });
    await user.getByRole("button", { name: "创建用户账户" }).click();
    await expect(user.getByRole("heading", { name: "注册成功" })).toBeVisible();
    await userLogin(user, email, password);
    await expect(
      user
        .locator(".stat-card")
        .filter({ hasText: "剩余流量" })
        .getByText("待开通", { exact: true }),
    ).toBeVisible();
    await user.getByRole("link", { name: "我的节点", exact: true }).click();
    await expect(
      user.getByRole("heading", { name: "暂时没有可用节点" }),
    ).toBeVisible();
    // A user session does not authorize admin APIs or create an administrator session.
    expect((await context.request.get("/api/admin/session")).status()).toBe(
      401,
    );
    await page.getByRole("link", { name: "节点管理", exact: true }).click();
    await page.getByRole("button", { name: "新建节点", exact: true }).click();
    let dialog = page.getByRole("dialog");
    await dialog.getByLabel("节点名称", { exact: true }).fill("Portal Node");
    await dialog
      .getByLabel("连接地址", { exact: false })
      .fill("portal-node.example.com");
    await dialog.getByLabel("协议", { exact: true }).selectOption("ss2022");
    await dialog.getByLabel("实际监听端口").fill("19443");
    await dialog.getByRole("button", { name: "保存节点" }).click();
    await expect(dialog).not.toBeVisible();
    await page.getByRole("link", { name: "用户管理" }).click();
    await page.getByLabel("搜索用户", { exact: true }).fill(email);
    const row = page.getByRole("row").filter({ hasText: email });
    await row.getByRole("button", { name: "编辑", exact: true }).click();
    dialog = page.getByRole("dialog");
    await dialog.getByLabel("流量配额 / GiB", { exact: false }).fill("10");
    await dialog.getByRole("checkbox", { name: /Portal Node/ }).check();
    await dialog.getByLabel("状态", { exact: true }).selectOption("on");
    await dialog.getByRole("button", { name: "保存用户" }).click();
    await expect(dialog).not.toBeVisible();
    await user.goto("/user");
    await expect(
      user
        .locator(".stat-card")
        .filter({ hasText: "剩余流量" })
        .getByText("10.00 GiB", { exact: true }),
    ).toBeVisible();
    await user.screenshot({
      path: "test-results/portal-user-desktop.png",
      fullPage: true,
    });
    await user.setViewportSize({ width: 390, height: 844 });
    await noOverflow(user);
    await user.screenshot({
      path: "test-results/portal-user-mobile.png",
      fullPage: true,
    });
    await user.setViewportSize({ width: 1440, height: 1000 });
    await user.getByRole("link", { name: "我的节点", exact: true }).click();
    await expect(
      user.getByRole("heading", { name: "Portal Node", exact: true }),
    ).toBeVisible();
    await user.getByRole("button", { name: "查看连接配置" }).click();
    await expect(user.getByLabel("连接配置", { exact: true })).toHaveValue(
      /^ss:\/\//,
    );
    await user.getByRole("link", { name: "我的订阅", exact: true }).click();
    await user.getByRole("button", { name: "创建订阅", exact: true }).click();
    const subscription = user.getByLabel("订阅链接", { exact: true });
    await expect(subscription).toHaveValue(/\/sub\/[a-f0-9]{64}/);
    const old = await subscription.inputValue();
    await user
      .getByRole("button", { name: "重置订阅与连接凭据", exact: true })
      .click();
    await user.getByRole("button", { name: "确认重置订阅和凭据" }).click();
    await expect(subscription).not.toHaveValue(old);
    expect((await context.request.get(old)).status()).toBe(404);
    await user.getByRole("link", { name: "账户安全", exact: true }).click();
    await user.getByLabel("当前密码", { exact: true }).fill(password);
    await user
      .getByLabel("新登录密码", { exact: false })
      .fill("new-portal-browser-password");
    await user
      .getByLabel("确认新密码", { exact: true })
      .fill("new-portal-browser-password");
    await user.getByRole("button", { name: "更新登录密码" }).click();
    await expect(user).toHaveURL(/\/login\?password=changed$/);
    await userLogin(user, email, "new-portal-browser-password");
    // Administrators can manage a separate portal identity without changing proxy credentials.
    await row.getByRole("button", { name: "门户账户" }).click();
    dialog = page.getByRole("dialog");
    await expect(dialog.getByLabel("登录邮箱", { exact: true })).toHaveValue(
      email,
    );
    await dialog.getByLabel("停用门户登录").check();
    await dialog.getByRole("button", { name: "保存门户账户" }).click();
    await expect(dialog).not.toBeVisible();
    await user.reload();
    await expect(user).toHaveURL(/\/login$/);
    await expect(
      page.getByRole("heading", { name: "用户管理", exact: true }),
    ).toBeVisible();
    expect(errors).toEqual([]);
  } finally {
    await context.close();
  }
});

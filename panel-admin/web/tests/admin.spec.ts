import { test, expect } from "@playwright/test";

test("administrator manages node access and user limits", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto("/");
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
  await page.getByRole("link", { name: "节点管理", exact: true }).click();
  await page.getByRole("button", { name: "新建节点", exact: true }).click();
  let dialog = page.getByRole("dialog");
  await dialog.getByLabel("节点名称", { exact: true }).fill("E2E Node");
  await dialog
    .getByLabel("连接地址", { exact: false })
    .fill("node.example.com");
  await dialog.getByLabel("协议", { exact: true }).selectOption("ss2022");
  await dialog.getByLabel("实际监听端口").fill("18443");
  await dialog.getByRole("button", { name: "保存节点" }).click();
  await expect(dialog).not.toBeVisible();
  let row = page.getByRole("row").filter({ hasText: "E2E Node" });
  await expect(row).toBeVisible();
  await row.getByRole("button", { name: "接入配置" }).click();
  dialog = page.getByRole("dialog");
  await expect(dialog.getByLabel("配置内容")).toHaveValue(
    /ApiHost:.*\nApiKey: [a-f0-9]{64}\nNodeID: \d+/,
  );
  await dialog
    .getByRole("button", { name: "关闭", exact: true })
    .last()
    .click();
  await row.getByRole("button", { name: "编辑", exact: true }).click();
  await page
    .getByRole("dialog")
    .getByLabel("节点限速 / Mbps", { exact: false })
    .fill("100");
  await page.getByRole("button", { name: "保存节点" }).click();
  await expect(page.getByRole("dialog")).not.toBeVisible();
  await page.getByRole("link", { name: "用户管理" }).click();
  await page.getByRole("button", { name: "新建用户", exact: true }).click();
  dialog = page.getByRole("dialog");
  await dialog.getByLabel("用户名称", { exact: true }).fill("E2E User");
  await dialog.getByLabel("流量配额 / GiB", { exact: false }).fill("10");
  await dialog.getByLabel("来源 IP 数上限", { exact: false }).fill("2");
  await dialog.getByLabel("限速 / Mbps", { exact: false }).fill("20");
  await dialog.getByRole("checkbox", { name: /E2E Node/ }).check();
  await dialog.getByRole("button", { name: "保存用户" }).click();
  await expect(dialog).not.toBeVisible();
  row = page.getByRole("row").filter({ hasText: "E2E User" });
  await expect(row).toContainText("10.00 GiB");
  await expect(row).toContainText("最多 2 个来源 IP");
  await row.getByRole("button", { name: "客户端配置" }).click();
  dialog = page.getByRole("dialog");
  const config = JSON.parse(await dialog.getByLabel("配置内容").inputValue());
  expect(config.outbounds[0].protocol).toBe("shadowsocks");
  expect(config.outbounds[0].settings.servers[0].password).toMatch(
    /^[\w+/=]+:[\w+/=]+$/,
  );
  await dialog
    .getByRole("button", { name: "关闭", exact: true })
    .last()
    .click();
  await row.getByRole("button", { name: "已启用", exact: true }).click();
  await expect(
    row.getByRole("button", { name: "已停用", exact: true }),
  ).toBeVisible();
  await row.getByRole("button", { name: "已停用", exact: true }).click();
  await expect(
    row.getByRole("button", { name: "已启用", exact: true }),
  ).toBeVisible();
  await row.getByLabel("E2E User更多操作").click();
  await row.getByRole("button", { name: "重置流量", exact: true }).click();
  await page.getByRole("button", { name: "确定操作" }).click();
  await expect(page.getByRole("dialog")).not.toBeVisible();
  await page.getByRole("link", { name: "操作日志" }).click();
  await expect(
    page.getByRole("cell", { name: "创建用户", exact: true }),
  ).toBeVisible();
  await expect(
    page.getByRole("cell", { name: "更新节点", exact: true }),
  ).toBeVisible();
  await page.getByRole("link", { name: "概览" }).click();
  await expect(
    page.getByRole("img", { name: "最近七天上传和下载流量柱状图" }),
  ).not.toContainText("undefined");
  await page.screenshot({
    path: "test-results/overview-desktop.png",
    fullPage: true,
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(
    page.getByRole("heading", { name: "概览", exact: true }),
  ).toBeVisible();
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  ).toBe(true);
  await page.screenshot({
    path: "test-results/overview-mobile.png",
    fullPage: true,
  });
  await page.getByRole("link", { name: "节点管理", exact: true }).click();
  await expect(
    page.getByRole("row").filter({ hasText: "E2E Node" }),
  ).toBeVisible();
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  ).toBe(true);
  await page.getByRole("button", { name: "退出登录" }).click();
  await expect(page.getByRole("heading", { name: "管理员登录" })).toBeVisible();
  expect(errors).toEqual([]);
});

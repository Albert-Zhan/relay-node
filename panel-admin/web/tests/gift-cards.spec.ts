import { test, expect } from "@playwright/test";
import { readFile } from "node:fs/promises";
import { adminLogin } from "./admin-session";

test("administrator issues and revokes gift cards while user redeems once into wallet", async ({
  page,
  browser,
}) => {
  test.setTimeout(90000);
  page.setDefaultTimeout(15000);
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await adminLogin(page);
  const session = await (await page.request.get("/api/admin/session")).json();
  const headers = { "X-CSRF-Token": session.csrf_token };
  const account = await (
    await page.request.post("/api/admin/users", {
      headers,
      data: { name: "Gift Card Buyer", enabled: false, quota: 0, node_ids: [] },
    })
  ).json();
  expect(account.id).toBeGreaterThan(0);
  const email = `gift-${Date.now()}@example.com`,
    password = "gift-browser-password";
  expect(
    (
      await page.request.put(`/api/admin/users/${account.id}/account`, {
        headers,
        data: { email, password, disabled: false },
      })
    ).ok(),
  ).toBeTruthy();
  await page.getByRole("link", { name: "业务管理", exact: true }).click();
  await page.getByRole("button", { name: "充值码", exact: true }).click();
  await page
    .getByRole("button", { name: "批量生成充值码", exact: true })
    .click();
  let dialog = page.getByRole("dialog");
  await dialog.getByLabel("充值码面额 / 元", { exact: true }).fill("12.34");
  await dialog.getByLabel("生成数量", { exact: true }).fill("3");
  await dialog
    .getByLabel("批次说明（可选）", { exact: true })
    .fill("Browser gift batch");
  const generatedResponse = page.waitForResponse(
    (r) =>
      r.url().endsWith("/api/admin/gift-card-batches") &&
      r.request().method() === "POST",
  );
  await dialog
    .getByRole("button", { name: "确认生成充值码", exact: true })
    .click();
  const generated = await (await generatedResponse).json();
  expect(generated.codes).toHaveLength(3);
  const codes: string[] = generated.codes,
    batchID = generated.batch.id;
  await expect(
    dialog.getByLabel("本批完整充值码", { exact: true }),
  ).toHaveValue(codes.join("\n"));
  const downloadEvent = page.waitForEvent("download");
  await dialog
    .getByRole("button", { name: "下载充值码 CSV", exact: true })
    .click();
  const download = await downloadEvent;
  expect(download.suggestedFilename()).toBe(`gift-cards-${batchID}.csv`);
  const path = await download.path();
  expect(path).toBeTruthy();
  const content = await readFile(path!, "utf8");
  for (const code of codes) expect(content).toContain(code);
  await dialog.getByRole("button", { name: "完成并关闭", exact: true }).click();
  await expect(dialog.getByRole("alert")).toContainText("请保存完整码");
  await dialog
    .getByRole("checkbox", {
      name: "我已保存本批完整码，关闭后无法再次查看",
      exact: true,
    })
    .check();
  await dialog.getByRole("button", { name: "完成并关闭", exact: true }).click();
  await expect(dialog).not.toBeVisible();
  let row = page.getByRole("row").filter({ hasText: "Browser gift batch" });
  await row.getByRole("button", { name: "查看本批卡密", exact: true }).click();
  const hint = (code: string) =>
    `RC-${code.split("-")[1]}-…-${code.split("-").at(-1)}`;
  row = page.getByRole("row").filter({ hasText: hint(codes[2]) });
  await row.getByRole("button", { name: "停用此码", exact: true }).click();
  dialog = page.getByRole("dialog");
  await dialog
    .getByLabel("停用说明", { exact: true })
    .fill("Single code retired");
  await dialog
    .getByRole("checkbox", {
      name: "确认停用，保留已经兑换的余额",
      exact: true,
    })
    .check();
  await dialog.getByRole("button", { name: "确认停用", exact: true }).click();
  await expect(row).toContainText("已停用");
  const context = await browser.newContext({
      viewport: { width: 390, height: 844 },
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
      user.getByRole("heading", { name: "你好，Gift Card Buyer", exact: true }),
    ).toBeVisible();
    await user.goto("/user#/wallet");
    await expect(
      user.getByRole("heading", { name: "我的钱包", exact: true }),
    ).toBeVisible();
    await user.getByLabel("完整充值码", { exact: true }).fill(codes[2]);
    await user.getByRole("button", { name: "兑换至余额", exact: true }).click();
    await expect(user.getByRole("alert")).toContainText("充值码无效");
    await user
      .getByLabel("完整充值码", { exact: true })
      .fill(codes[0].toLowerCase());
    await user.getByRole("button", { name: "兑换至余额", exact: true }).click();
    await expect(user.getByRole("status")).toContainText("¥12.34 已计入余额");
    await expect(user.locator(".billing-amount")).toHaveText("¥12.34");
    await expect(
      user.getByRole("heading", { name: "我的充值码兑换记录", exact: true }),
    ).toBeVisible();
    await user.getByLabel("完整充值码", { exact: true }).fill(codes[0]);
    await user.getByRole("button", { name: "兑换至余额", exact: true }).click();
    await expect(user.getByRole("status")).toContainText("未重复入账");
    await expect(user.locator(".billing-amount")).toHaveText("¥12.34");
    await expect(user.locator("body")).not.toContainText(codes[0]);
    expect(
      await user.evaluate(
        () => document.documentElement.scrollWidth <= window.innerWidth,
      ),
    ).toBeTruthy();
    await user.screenshot({
      path: "test-results/gift-cards-user-mobile.png",
      fullPage: true,
    });
    await page.getByRole("button", { name: "生成批次", exact: true }).click();
    row = page.getByRole("row").filter({ hasText: "Browser gift batch" });
    await row.getByRole("button", { name: "停用本批", exact: true }).click();
    dialog = page.getByRole("dialog");
    await dialog
      .getByLabel("停用说明", { exact: true })
      .fill("End batch distribution");
    await dialog
      .getByRole("checkbox", {
        name: "确认停用，保留已经兑换的余额",
        exact: true,
      })
      .check();
    await dialog.getByRole("button", { name: "确认停用", exact: true }).click();
    await expect(row).toContainText("已停用剩余卡密");
    await user.getByLabel("完整充值码", { exact: true }).fill(codes[1]);
    await user.getByRole("button", { name: "兑换至余额", exact: true }).click();
    await expect(user.getByRole("alert")).toContainText("充值码无效");
    await expect(user.locator(".billing-amount")).toHaveText("¥12.34");
    await row
      .getByRole("button", { name: "查看本批卡密", exact: true })
      .click();
    await page
      .getByLabel("充值码状态", { exact: true })
      .selectOption("redeemed");
    await page.getByRole("button", { name: "查询充值码", exact: true }).click();
    await expect(
      page.getByRole("row").filter({ hasText: hint(codes[0]) }),
    ).toContainText(`用户 #${account.id}`);
    await expect(
      page.getByRole("row").filter({ hasText: hint(codes[1]) }),
    ).toHaveCount(0);
    await page.setViewportSize({ width: 390, height: 844 });
    expect(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= window.innerWidth,
      ),
    ).toBeTruthy();
    await page.screenshot({
      path: "test-results/gift-cards-admin-mobile.png",
      fullPage: true,
    });
    expect(errors).toEqual([]);
  } finally {
    await context.close();
  }
});

import { test, expect } from "@playwright/test";
import { adminLogin } from "./admin-session";

test("administrator sells plans, user pays with coupon, queued refund and manual topup", async ({
  page,
  browser,
}) => {
  test.setTimeout(90000);
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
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
  const node = await (
    await page.request.post("/api/admin/nodes", {
      headers,
      data: {
        name: "Commerce Node",
        address: "commerce.example.com",
        protocol: "ss2022",
        enabled: true,
        traffic_rate: 1,
        settings: { port: 20443, method: "2022-blake3-aes-128-gcm" },
      },
    })
  ).json();
  expect(node.id).toBeGreaterThan(0);
  const context = await browser.newContext({
      viewport: { width: 1440, height: 1000 },
    }),
    user = await context.newPage();
  user.on("pageerror", (e) => errors.push(e.message));
  const email = `commerce-${Date.now()}@example.com`;
  try {
    expect(
      (
        await context.request.post("/api/user/register", {
          data: {
            name: "Commerce Buyer",
            email,
            password: "commerce-browser-password",
            password_confirmation: "commerce-browser-password",
          },
        })
      ).status(),
    ).toBe(201);
    await page.getByRole("link", { name: "业务管理", exact: true }).click();
    await page.getByRole("button", { name: "新建商品", exact: true }).click();
    let dialog = page.getByRole("dialog");
    await dialog.getByLabel("商品名称", { exact: true }).fill("Everyday Plan");
    await dialog
      .getByLabel("商品介绍", { exact: true })
      .fill("适合日常连接的月度流量套餐。");
    await dialog.getByLabel("流量额度 / GiB", { exact: false }).fill("10");
    await dialog
      .getByRole("checkbox", { name: "Commerce Node", exact: true })
      .check();
    await dialog.getByLabel("售价 / 元 1", { exact: true }).fill("3.00");
    await dialog.getByLabel("库存", { exact: false }).fill("5");
    await dialog.getByLabel("上架商品", { exact: true }).check();
    await dialog
      .getByRole("button", { name: "添加价格周期", exact: true })
      .click();
    await dialog.getByLabel("周期名称 2", { exact: true }).fill("年付");
    await dialog.getByLabel("售价 / 元 2", { exact: true }).fill("30.00");
    await dialog.getByLabel("有效期数量 2", { exact: true }).fill("12");
    await dialog.getByRole("button", { name: "保存商品", exact: true }).click();
    await expect(dialog).not.toBeVisible();
    await expect(
      page.getByRole("row").filter({ hasText: "Everyday Plan" }),
    ).toContainText("年付");
    await page.screenshot({
      path: "test-results/commerce-admin-products.png",
      fullPage: true,
    });
    await page.getByRole("button", { name: "优惠码", exact: true }).click();
    await page.getByRole("button", { name: "新建优惠码", exact: true }).click();
    dialog = page.getByRole("dialog");
    await dialog.getByLabel("优惠码", { exact: true }).fill("WELCOME10");
    await dialog.getByLabel("总使用上限", { exact: false }).fill("1");
    await dialog
      .getByRole("button", { name: "保存优惠码", exact: true })
      .click();
    await expect(dialog).not.toBeVisible();
    await page.getByRole("button", { name: "余额账户", exact: true }).click();
    await page.getByLabel("搜索业务用户", { exact: true }).fill(email);
    await page.getByRole("button", { name: "搜索账户", exact: true }).click();
    await page.getByRole("button", { name: /Commerce Buyer/ }).click();
    await page.getByLabel("余额调整 / 元", { exact: false }).fill("50.00");
    await page
      .getByLabel("余额调整说明", { exact: true })
      .fill("实际收款 receipt-commerce-001");
    await page
      .getByRole("button", { name: "确认调整余额", exact: true })
      .click();
    await expect(page.locator(".billing-amount")).toHaveText("¥50.00");
    await user.goto("/plans");
    await expect(
      user.getByRole("heading", { name: "Everyday Plan", exact: true }),
    ).toBeVisible();
    await user.goto("/login");
    await user.getByLabel("登录邮箱", { exact: true }).fill(email);
    await user
      .getByLabel("登录密码", { exact: true })
      .fill("commerce-browser-password");
    await user
      .getByRole("button", { name: "登录用户中心", exact: true })
      .click();
    await expect(
      user.getByRole("heading", { name: "我的套餐与余额", exact: true }),
    ).toBeVisible();
    await user.getByRole("link", { name: "购买套餐", exact: true }).click();
    await user
      .getByLabel("Everyday Plan · 购买周期", { exact: true })
      .selectOption({ label: "年付 · 12 个月 · ¥30.00" });
    await user
      .getByRole("button", { name: "购买 Everyday Plan", exact: true })
      .click();
    let ud = user.getByRole("dialog");
    await ud.getByLabel("优惠码（可选）", { exact: true }).fill("WELCOME10");
    await ud
      .getByRole("button", { name: "生成订单并核对金额", exact: true })
      .click();
    await expect(ud.getByText("¥27.00", { exact: true })).toBeVisible();
    await ud
      .getByRole("button", { name: "确认余额支付 ¥27.00", exact: true })
      .click();
    await expect(ud.getByText("使用中", { exact: true })).toBeVisible();
    await ud.getByRole("button", { name: "完成", exact: true }).click();
    await user.setViewportSize({ width: 390, height: 844 });
    expect(
      await user.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth + 1,
      ),
    ).toBeTruthy();
    await user.screenshot({
      path: "test-results/commerce-shop-mobile.png",
      fullPage: true,
    });
    await user.setViewportSize({ width: 1440, height: 1000 });
    await user
      .getByLabel("Everyday Plan · 购买周期", { exact: true })
      .selectOption({ label: "月付 · 1 个月 · ¥3.00" });
    await user
      .getByRole("button", { name: "购买 Everyday Plan", exact: true })
      .click();
    ud = user.getByRole("dialog");
    await ud
      .getByRole("button", { name: "生成订单并核对金额", exact: true })
      .click();
    await ud
      .getByRole("button", { name: "确认余额支付 ¥3.00", exact: true })
      .click();
    await expect(ud.getByText("待生效", { exact: true })).toBeVisible();
    await ud.getByRole("button", { name: "完成", exact: true }).click();
    await page.getByRole("button", { name: "订单账单", exact: true }).click();
    await page
      .getByRole("row")
      .filter({ hasText: "待生效" })
      .getByRole("button", { name: "查看订单", exact: true })
      .click();
    dialog = page.getByRole("dialog");
    await dialog
      .getByRole("button", { name: "确认退款至余额", exact: true })
      .click();
    await expect(dialog).not.toBeVisible();
    await user.getByRole("link", { name: "我的钱包", exact: true }).click();
    await expect(user.locator(".billing-amount")).toHaveText("¥23.00");
    await user.getByLabel("充值金额 / 元", { exact: true }).fill("5.00");
    await user
      .getByRole("button", { name: "创建充值订单", exact: true })
      .click();
    ud = user.getByRole("dialog");
    await expect(ud.getByText("余额充值", { exact: true })).toBeVisible();
    await ud.getByRole("button", { name: "关闭", exact: true }).click();
    await page.getByRole("link", { name: "业务管理", exact: true }).click();
    await page.reload();
    await page.getByRole("button", { name: "订单账单", exact: true }).click();
    await page
      .getByRole("row")
      .filter({ hasText: "余额充值" })
      .getByRole("button", { name: "查看订单", exact: true })
      .click();
    dialog = page.getByRole("dialog");
    await dialog
      .getByLabel("实际收款凭据或说明", { exact: true })
      .fill("实际收款 receipt-commerce-002");
    await dialog
      .getByRole("button", { name: "核实并确认收款", exact: true })
      .click();
    await expect(dialog).not.toBeVisible();
    await user.reload();
    await expect(user.locator(".billing-amount")).toHaveText("¥28.00");
    await user.screenshot({
      path: "test-results/commerce-wallet.png",
      fullPage: true,
    });
    expect(errors).toEqual([]);
  } finally {
    await context.close();
  }
});

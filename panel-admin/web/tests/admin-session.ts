import { expect, type BrowserContext, type Page } from "@playwright/test";

let cookies: Awaited<ReturnType<BrowserContext["cookies"]>> = [];

// Keep the browser and node suites within the production login rate limit.
// Each scenario still uses a fresh context and restores its CSRF through the UI.
export async function adminLogin(page: Page) {
  if (cookies.length) {
    await page.context().addCookies(cookies);
    const session = await page.request.get("/api/admin/session");
    expect([200, 401]).toContain(session.status());
    if (session.status() === 401) cookies = [];
    else expect((await session.json()).role).toBe("admin");
  }
  await page.goto("/admin");
  if (!cookies.length) {
    await page
      .getByLabel("用户名", { exact: true })
      .fill(process.env.PANEL_TEST_ADMIN_NAME || "admin");
    await page
      .getByLabel("密码", { exact: true })
      .fill(process.env.PANEL_TEST_ADMIN_PASSWORD || "browser-test-password");
    await page.getByRole("button", { name: "登录管理后台" }).click();
  }
  await expect(
    page.getByRole("heading", { name: "概览", exact: true }),
  ).toBeVisible();
  cookies = (await page.context().cookies()).filter(
    (cookie) => cookie.name === "panel_session",
  );
  expect(cookies).toHaveLength(1);
}

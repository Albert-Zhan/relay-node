import { test, expect } from "@playwright/test";

test("administrator manages node access and user limits", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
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
    page.getByRole("cell", { name: "创建用户", exact: true }).first(),
  ).toBeVisible();
  await expect(
    page.getByRole("cell", { name: "更新节点", exact: true }).first(),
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

test("VLESS REALITY and XHTTP export derived public credentials", async ({
  page,
}) => {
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
  await page.getByRole("link", { name: "节点管理", exact: true }).click();
  await page.getByRole("button", { name: "新建节点", exact: true }).click();
  let dialog = page.getByRole("dialog");
  await dialog.getByLabel("节点名称", { exact: true }).fill("E2E VLESS");
  await dialog.getByLabel("连接地址", { exact: true }).fill("node.example.com");
  await dialog.getByLabel("协议", { exact: true }).selectOption("vless");
  await dialog
    .getByLabel("SNI / Host", { exact: true })
    .fill("target.example.com");
  await dialog
    .getByLabel("REALITY 目标", { exact: true })
    .fill("target.example.com:443");
  await dialog
    .getByRole("checkbox", { name: "启用 VLESS Encryption（ML-KEM-768）" })
    .check();
  await dialog.getByRole("button", { name: "保存节点" }).click();
  await expect(dialog).not.toBeVisible();
  let row = page.getByRole("row").filter({ hasText: "E2E VLESS" });
  await expect(row).toContainText("REALITY");
  await row.getByRole("button", { name: "编辑", exact: true }).click();
  dialog = page.getByRole("dialog");
  await dialog
    .getByText("密钥与高级设置（留空自动生成）", { exact: true })
    .click();
  const privateKey = await dialog
    .getByLabel("REALITY 私钥", { exact: true })
    .inputValue();
  const publicKey = await dialog
    .getByLabel("REALITY 公钥", { exact: true })
    .inputValue();
  expect(privateKey).toHaveLength(43);
  expect(publicKey).toHaveLength(43);
  expect(privateKey).not.toBe(publicKey);
  await dialog.getByRole("button", { name: "取消" }).click();
  await page.getByRole("link", { name: "用户管理", exact: true }).click();
  await page.getByRole("button", { name: "新建用户", exact: true }).click();
  dialog = page.getByRole("dialog");
  await dialog.getByLabel("用户名称", { exact: true }).fill("E2E VLESS User");
  await dialog.getByRole("checkbox", { name: /E2E VLESS/ }).check();
  await dialog.getByRole("button", { name: "保存用户" }).click();
  await expect(dialog).not.toBeVisible();
  row = page.getByRole("row").filter({ hasText: "E2E VLESS User" });
  await row.getByRole("button", { name: "客户端配置" }).click();
  dialog = page.getByRole("dialog");
  let text = await dialog.getByLabel("配置内容").inputValue();
  let config = JSON.parse(text).outbounds[0];
  expect(config.protocol).toBe("vless");
  expect(config.streamSettings.realitySettings.publicKey).toBe(publicKey);
  expect(config.settings.vnext[0].users[0].flow).toBe("xtls-rprx-vision");
  expect(config.settings.vnext[0].users[0].encryption).toMatch(
    /^mlkem768x25519plus.native.1rtt./,
  );
  expect(text).not.toContain(privateKey);
  await dialog
    .getByRole("button", { name: "关闭", exact: true })
    .last()
    .click();
  await page.getByRole("link", { name: "节点管理", exact: true }).click();
  row = page.getByRole("row").filter({ hasText: "E2E VLESS" });
  await row.getByRole("button", { name: "编辑", exact: true }).click();
  dialog = page.getByRole("dialog");
  await dialog.getByLabel("传输方式", { exact: true }).selectOption("xhttp");
  await dialog
    .getByLabel("XHTTP 模式", { exact: true })
    .selectOption("stream-one");
  await dialog.getByRole("button", { name: "保存节点" }).click();
  await expect(dialog).not.toBeVisible();
  await page.getByRole("link", { name: "用户管理", exact: true }).click();
  row = page.getByRole("row").filter({ hasText: "E2E VLESS User" });
  await row.getByRole("button", { name: "客户端配置" }).click();
  text = await page.getByRole("dialog").getByLabel("配置内容").inputValue();
  config = JSON.parse(text).outbounds[0];
  expect(config.streamSettings.network).toBe("xhttp");
  expect(config.streamSettings.xhttpSettings.mode).toBe("stream-one");
  expect(config.settings.vnext[0].users[0].flow).toBe("xtls-rprx-vision");
});

test("certificate upload and TLS node binding", async ({ page }) => {
  const { execFileSync } = await import("node:child_process");
  const { mkdtempSync, readFileSync, rmSync } = await import("node:fs");
  const { tmpdir } = await import("node:os");
  const { join } = await import("node:path");
  const folder = mkdtempSync(join(tmpdir(), "panel-cert-browser-"));
  let chain = "",
    key = "";
  try {
    execFileSync(
      "openssl",
      [
        "req",
        "-x509",
        "-newkey",
        "ec",
        "-pkeyopt",
        "ec_paramgen_curve:P-256",
        "-nodes",
        "-keyout",
        join(folder, "key.pem"),
        "-out",
        join(folder, "cert.pem"),
        "-days",
        "1",
        "-subj",
        "/CN=node.example.test",
        "-addext",
        "subjectAltName=DNS:node.example.test",
        "-addext",
        "basicConstraints=critical,CA:FALSE",
      ],
      { stdio: "ignore" },
    );
    chain = readFileSync(join(folder, "cert.pem"), "utf8");
    key = readFileSync(join(folder, "key.pem"), "utf8");
  } finally {
    rmSync(folder, { recursive: true, force: true });
  }
  await page.goto("/admin");
  await page
    .getByLabel("用户名", { exact: true })
    .fill(process.env.PANEL_TEST_ADMIN_NAME || "admin");
  await page
    .getByLabel("密码", { exact: true })
    .fill(process.env.PANEL_TEST_ADMIN_PASSWORD || "browser-test-password");
  await page.getByRole("button", { name: "登录管理后台" }).click();
  await page.getByRole("link", { name: "证书管理", exact: true }).click();
  await page.getByRole("button", { name: "新建证书", exact: true }).click();
  await page
    .getByLabel("证书名称", { exact: true })
    .fill("E2E TLS certificate");
  await page.getByLabel("证书来源", { exact: true }).selectOption("upload");
  await page.getByLabel("证书域名", { exact: true }).fill("node.example.test");
  await page.getByLabel("完整证书链 PEM", { exact: true }).fill(chain);
  await page.getByLabel("证书私钥 PEM", { exact: true }).fill(key);
  await page.getByRole("button", { name: "保存证书", exact: true }).click();
  const certRow = page
    .getByRole("row")
    .filter({ hasText: "E2E TLS certificate" });
  await expect(certRow).toContainText("版本 1");
  await certRow.getByRole("button", { name: "编辑证书" }).click();
  await expect(page.getByLabel("证书私钥 PEM", { exact: true })).toHaveValue(
    "",
  );
  await page.getByRole("button", { name: "取消编辑" }).click();
  await page.screenshot({
    path: "test-results/certificates-desktop.png",
    fullPage: true,
  });
  await page.setViewportSize({ width: 390, height: 844 });
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  ).toBe(true);
  await page.screenshot({
    path: "test-results/certificates-mobile.png",
    fullPage: true,
  });
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.getByRole("link", { name: "节点管理", exact: true }).click();
  await page.getByRole("button", { name: "新建节点", exact: true }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("节点名称", { exact: true }).fill("E2E Managed TLS");
  await dialog
    .getByLabel("连接地址", { exact: true })
    .fill("node.example.test");
  await dialog.getByLabel("协议", { exact: true }).selectOption("vmess");
  await dialog.getByLabel("传输加密", { exact: true }).selectOption("tls");
  await dialog
    .getByLabel("SNI / Host", { exact: true })
    .fill("node.example.test");
  await dialog
    .getByLabel("证书来源", { exact: true })
    .selectOption({ label: "E2E TLS certificate · node.example.test" });
  await dialog.getByRole("button", { name: "保存节点" }).click();
  await expect(dialog).not.toBeVisible();
  await page
    .getByRole("row")
    .filter({ hasText: "E2E Managed TLS" })
    .getByRole("button", { name: "编辑", exact: true })
    .click();
  await expect(dialog.getByLabel("证书来源", { exact: true })).not.toHaveValue(
    "0",
  );
  await dialog.getByRole("button", { name: "保存节点" }).click();
  await expect(dialog).not.toBeVisible();
  await page.getByRole("link", { name: "证书管理", exact: true }).click();
  await expect(certRow).toContainText("0 / 1 已应用");
});

test("administrator tests and manages destination rules", async ({ page }) => {
  await page.goto("/admin");
  await page
    .getByLabel("用户名", { exact: true })
    .fill(process.env.PANEL_TEST_ADMIN_NAME || "admin");
  await page
    .getByLabel("密码", { exact: true })
    .fill(process.env.PANEL_TEST_ADMIN_PASSWORD || "browser-test-password");
  await page.getByRole("button", { name: "登录管理后台" }).click();
  await page.getByRole("link", { name: "访问审计", exact: true }).click();
  await page.getByRole("button", { name: "新建规则", exact: true }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("规则名称", { exact: true }).fill("E2E Audit Rule");
  await dialog.getByLabel("匹配内容", { exact: true }).fill("example.com");
  await dialog.getByLabel("命中动作").selectOption("log");
  await dialog
    .getByLabel("测试目标", { exact: true })
    .fill("tcp:sub.example.com:443");
  await dialog.getByRole("button", { name: "测试匹配" }).click();
  await expect(dialog.getByRole("status")).toHaveText("匹配成功");
  await dialog.getByRole("button", { name: "保存规则" }).click();
  await expect(dialog).not.toBeVisible();
  const row = page.getByRole("row").filter({ hasText: "E2E Audit Rule" });
  await expect(row).toContainText("仅记录");
  await page.screenshot({
    path: "test-results/destination-rules.png",
    fullPage: true,
  });
  await row.getByRole("button", { name: "已启用", exact: true }).click();
  await expect(row.getByRole("button", { name: "已停用" })).toBeVisible();
  await row.getByRole("button", { name: "编辑", exact: true }).click();
  await dialog.getByLabel("匹配方式").selectOption("regex");
  await dialog.getByLabel("匹配内容", { exact: true }).fill("[");
  await dialog.getByRole("button", { name: "保存规则" }).click();
  await expect(dialog.getByRole("alert")).toBeVisible();
  await dialog.getByRole("button", { name: "取消", exact: true }).click();
  await row.getByRole("button", { name: "删除", exact: true }).click();
  await page.getByRole("button", { name: "确认删除规则" }).click();
  await expect(row).not.toBeVisible();
  await page.getByRole("button", { name: "命中日志", exact: true }).click();
  await expect(page.getByLabel("筛选命中节点")).toBeVisible();
  await expect(page.getByLabel("日志保留天数")).toHaveValue("30");
  await page.screenshot({
    path: "test-results/destination-logs.png",
    fullPage: true,
  });
});

test("node runtime distinguishes applied configuration and an update failure", async ({
  page,
}) => {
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
  const session = await (await page.request.get("/api/admin/session")).json();
  const headers = { "X-CSRF-Token": session.csrf_token };
  const created = await page.request.post("/api/admin/nodes", {
    headers,
    data: {
      name: "E2E Runtime",
      address: "127.0.0.1",
      protocol: "vmess",
      enabled: true,
      traffic_rate: 1,
      settings: { port: 18444, transport: "tcp", security: "none" },
    },
  });
  expect(created.ok()).toBeTruthy();
  const { id } = await created.json();
  try {
    const detail = await (
      await page.request.get(`/api/admin/nodes/${id}`)
    ).json();
    const status = {
      observed_at: Math.floor(Date.now() / 1000),
      state: "running",
      listener_ready: true,
      applied_config_revision: detail.node.desired_config_revision,
      applied_rules_revision: detail.node.desired_rules_revision,
      users_status_version: 1,
      applied_users_revision: detail.node.desired_users_revision,
      xrayr_version: "browser-test",
      core_version: "test",
      report_interval: 1,
      pending_batches: 1,
      pending_bytes: 42,
      audit_status_version: 1,
      audit_pending_events: 3,
      audit_pending_hits: 9,
      audit_buffered_events: 1,
      audit_dropped_total: 7,
      audit_last_error: "audit_report_failed",
    };
    const auth = { Authorization: `Bearer ${detail.api_key}` };
    expect(
      (
        await page.request.post("/api/node/v1/status", {
          headers: auth,
          data: status,
        })
      ).ok(),
    ).toBeTruthy();
    await page.getByRole("link", { name: "节点管理", exact: true }).click();
    const row = page.getByRole("row").filter({ hasText: "E2E Runtime" });
    await row.getByText("监听已启动", { exact: true }).click();
    await expect(row).toContainText("节点配置：已应用");
    await expect(row).toContainText("访问规则：已应用");
    await expect(row).toContainText("用户权限：已应用");
    await expect(row).toContainText("待报流量：42 B / 1 批");
    await expect(row).toContainText("审计事件：3 条待报 / 1 条未落盘");
    await expect(row).toContainText("累计省略命中：7 次");
    const failed = {
      ...status,
      observed_at: status.observed_at + 1,
      state: "degraded",
      applied_config_revision: "0".repeat(64),
      users_error: "users_apply_failed",
      last_error: "configuration_sync_failed",
    };
    expect(
      (
        await page.request.post("/api/node/v1/status", {
          headers: auth,
          data: failed,
        })
      ).ok(),
    ).toBeTruthy();
    await page.getByRole("button", { name: "刷新", exact: true }).click();
    await expect(row).toContainText("应用失败 / 保留旧配置");
  } finally {
    await page.request.delete(`/api/admin/nodes/${id}`, { headers });
  }
});

test("administrator configures bounded audit retention", async ({ page }) => {
  await page.goto("/admin");
  await page
    .getByLabel("用户名", { exact: true })
    .fill(process.env.PANEL_TEST_ADMIN_NAME || "admin");
  await page
    .getByLabel("密码", { exact: true })
    .fill(process.env.PANEL_TEST_ADMIN_PASSWORD || "browser-test-password");
  await page.getByRole("button", { name: "登录管理后台" }).click();
  await page.getByRole("link", { name: "访问审计", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "审计上报状态", exact: true }),
  ).toBeVisible();
  const section = page.getByRole("region", {
    name: "审计日志自动清理",
    exact: true,
  });
  await expect(section.getByLabel("自动清理开关")).toHaveValue("off");
  try {
    await section.getByLabel("自动清理开关").selectOption("on");
    await section.getByLabel("自动清理保留天数").fill("7");
    await section.getByLabel("自动清理批次大小").fill("100");
    await section.getByLabel("自动清理间隔分钟").fill("5");
    await section.getByRole("button", { name: "保存清理策略" }).click();
    await expect(section.getByRole("status")).toContainText("策略已保存");
    await page.reload();
    await expect(section.getByLabel("自动清理开关")).toHaveValue("on");
    await expect(section.getByLabel("自动清理保留天数")).toHaveValue("7");
  } finally {
    await section.getByLabel("自动清理开关").selectOption("off");
    await section.getByLabel("自动清理保留天数").fill("30");
    await section.getByLabel("自动清理批次大小").fill("1000");
    await section.getByLabel("自动清理间隔分钟").fill("60");
    await section.getByRole("button", { name: "保存清理策略" }).click();
    await expect(section.getByRole("status")).toContainText("策略已保存");
  }
});

test("administrator distributes and revokes user subscriptions", async ({
  page,
  request,
}) => {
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
  const session = await (await page.request.get("/api/admin/session")).json();
  const headers = { "X-CSRF-Token": session.csrf_token };
  const name = `Subscription ${Date.now()}`;
  const nr = await page.request.post("/api/admin/nodes", {
    headers,
    data: {
      name,
      address: "node.example.com",
      protocol: "ss2022",
      enabled: true,
      traffic_rate: 1,
      settings: { port: 8443 },
    },
  });
  expect(nr.ok()).toBeTruthy();
  const node = await nr.json();
  const ur = await page.request.post("/api/admin/users", {
    headers,
    data: { name, enabled: true, quota: 1000, node_ids: [node.id] },
  });
  expect(ur.ok()).toBeTruthy();
  const user = await ur.json();
  try {
    await page.getByRole("link", { name: "用户管理", exact: true }).click();
    const row = page.getByRole("row").filter({ hasText: name });
    await row.getByRole("button", { name: "订阅管理", exact: true }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByRole("button", { name: "创建订阅", exact: true }).click();
    await expect(
      dialog.getByText("订阅状态：已启用", { exact: true }),
    ).toBeVisible();
    const options = await dialog
      .getByLabel("订阅格式")
      .locator("option")
      .evaluateAll((items) =>
        items.map((item) => (item as HTMLOptionElement).value),
      );
    expect(options).toEqual(
      expect.arrayContaining([
        "json",
        "clash",
        "mihomo",
        "singbox",
        "v2rayjson",
        "sip008",
        "sip002",
        "ss",
        "v2ray",
        "trojan",
      ]),
    );
    await expect(
      dialog.getByText(/剩余流量：.*已用流量：.*套餐到期：长期有效/),
    ).toBeVisible();
    const credentialsBefore = await (
      await page.request.get(`/api/admin/users/${user.id}`)
    ).json();

    await page.setViewportSize({ width: 390, height: 844 });
    const bounds = await dialog.boundingBox();
    expect(bounds).not.toBeNull();
    expect(bounds!.x).toBeGreaterThanOrEqual(0);
    expect(bounds!.x + bounds!.width).toBeLessThanOrEqual(390);
    expect(
      await dialog.evaluate(
        (element) => element.scrollWidth <= element.clientWidth,
      ),
    ).toBeTruthy();
    await dialog.getByLabel("订阅格式").selectOption("xray");
    const link = dialog.getByLabel("订阅链接", { exact: true });
    await expect(link).toHaveValue(/\/sub\/[a-f0-9]{64}\/xray$/);
    await dialog.getByLabel("在订阅列表显示流量与到期信息").uncheck();
    await expect(link).toHaveValue(/\?info=0$/);
    await dialog.getByLabel("在订阅列表显示流量与到期信息").check();
    const oldURL = await link.inputValue();
    let response = await request.get(oldURL);
    expect(response.status()).toBe(200);
    expect((await response.json()).length).toBe(1);
    expect(response.headers()["subscription-userinfo"]).toContain("total=1000");
    await dialog
      .getByRole("button", { name: "重置订阅与连接凭据", exact: true })
      .click();
    await dialog
      .getByRole("button", { name: "确认重置订阅和凭据", exact: true })
      .click();
    await expect(link).not.toHaveValue(oldURL);
    const newURL = await link.inputValue();
    const credentialsAfter = await (
      await page.request.get(`/api/admin/users/${user.id}`)
    ).json();
    expect(credentialsAfter.credentials.uuid).not.toBe(
      credentialsBefore.credentials.uuid,
    );
    expect(credentialsAfter.credentials.password).not.toBe(
      credentialsBefore.credentials.password,
    );

    expect((await request.get(oldURL)).status()).toBe(404);
    await dialog.getByRole("button", { name: "禁用订阅", exact: true }).click();
    await dialog
      .getByRole("button", { name: "确认禁用订阅", exact: true })
      .click();
    await expect(
      dialog.getByText("订阅状态：已禁用", { exact: true }),
    ).toBeVisible();
    expect((await request.get(newURL)).status()).toBe(404);
    await dialog.getByRole("button", { name: "启用订阅", exact: true }).click();
    await expect(
      dialog.getByText("订阅状态：已启用", { exact: true }),
    ).toBeVisible();
    expect((await request.get(newURL)).status()).toBe(200);
    await dialog.getByRole("button", { name: "关闭", exact: true }).click();
    await page.request.post(`/api/admin/users/${user.id}/status`, {
      headers,
      data: { enabled: false },
    });
    expect((await request.get(newURL)).status()).toBe(403);
    await page.reload();
    await expect(page.getByRole("row").filter({ hasText: name })).toContainText(
      "已停用",
    );
  } finally {
    await page.request.delete(`/api/admin/users/${user.id}`, { headers });
    await page.request.delete(`/api/admin/nodes/${node.id}`, { headers });
  }
});

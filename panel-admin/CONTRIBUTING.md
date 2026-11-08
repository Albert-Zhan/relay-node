# 开发与维护

[项目首页](README.md) · [接口规范](docs/api.md) · [结构与扩展](docs/architecture.md) · [独立仓库配置](docs/repository.md)

以下命令从面板项目根目录执行。Go 版本以 `go.mod` 的 toolchain 为准，Node.js 使用 24+；集成环境使用 MySQL 8.4 和 Redis 7+。

## 本地开发

```bash
go run ./cmd/panel init-env
```

将 `.env` 的 MySQL DSN / Redis URL 改为开发服务地址，数据库使用 utf8mb4。应用账户需要建表、变更表结构、索引和数据操作权限。开发时设置 `PANEL_LISTEN=127.0.0.1:8080`、`PANEL_PUBLIC_URL=http://127.0.0.1:5173`，与浏览器地址一致。

```bash
# 终端一
go run ./cmd/panel config check
go run ./cmd/panel serve
# 终端二
cd web
npm ci
npm run dev
```

Vite 将 `/api`、`/mod_mu`、`/healthz` 代理到 Go 后端。生产前端由 Go 提供，无需 Vite 服务器：

```bash
npm --prefix web ci
npm --prefix web run build
go build -trimpath -o dist/panel ./cmd/panel
# 将 PANEL_PUBLIC_URL 改为 Go 服务的对外 origin
./dist/panel config check
./dist/panel serve
```

启动配置支持 `.env` 和显式 YAML；优先级、路径与离线检查范围见[部署说明](docs/deployment.md#启动配置与命令)。诊断命令不启动数据服务或证书 worker。

版本命令默认输出 `dev`；发行构建可用 `go build -trimpath -ldflags="-X main.version=vX.Y.Z" -o dist/panel ./cmd/panel` 注入版本。Docker 对应 `--build-arg VERSION=vX.Y.Z`；独立仓库的镜像发布工作流自动使用 Release tag。

## 自动检查

```bash
bash scripts/check.sh
```

脚本检查 gofmt、module 整洁、vet、race 测试、后端构建、实际 CLI 的帮助 / 版本 / 配置生成 / 离线校验，以及 TypeScript / Vite 构建。未配置测试数据服务时，数据库集成用例会跳过，不表示完成接口集成验证。订阅集成用例另覆盖准入筛选、令牌加密、令牌与 UUID / 密码的原子轮换及失败回滚、条件请求授权、PHP 九类格式、自动识别、用量 / 到期信息、限流及 Redis 故障。

只使用独立的测试实例；Go 集成测试会创建并删除随机命名的数据库，测试账户需要 CREATE / DROP DATABASE 权限。Redis 测试使用独立前缀。

```bash
export PANEL_TEST_MYSQL_DSN='root:TEST_PASSWORD@tcp(127.0.0.1:3306)/?parseTime=true'
export PANEL_TEST_REDIS_URL='redis://127.0.0.1:6379/15'
bash scripts/check.sh
```

安装 actionlint 后校验工作流：

```bash
go install github.com/rhysd/actionlint/cmd/actionlint@v1.7.12
bash scripts/check-workflows.sh
```

也可用 `ACTIONLINT=/absolute/path/actionlint` 指定程序。脚本在临时仓库根目录检查面板工作流，避免当前父仓库的同名工作流影响相对引用解析。

## 浏览器与节点联调

准备独立、空数据的面板数据库，在进程环境或 `.env` 中配置应用连接。设置 `PANEL_PUBLIC_URL=http://127.0.0.1:8080`，`PANEL_TEST_ADMIN_PASSWORD` 与测试面板的初始管理员密码一致。不要指向生产面板。

```bash
# 先执行 check.sh 构建后端与前端
npm --prefix web exec -- playwright install --with-deps chromium
PANEL_TEST_ADMIN_PASSWORD=browser-test-password bash scripts/test-browser.sh
```

脚本启动 `dist/panel`、等待健康检查、执行 Playwright，并在退出时停止面板。测试会创建节点和用户；失败日志为 `panel.log` 与 `web/test-results/`。自定义测试地址时，`PANEL_LISTEN`、`PANEL_PUBLIC_URL` 和 `PANEL_TEST_BASE_URL` 应指向同一个本地实例。

提供兼容的 XrayR 与 Xray 客户端二进制后，可追加真实节点联调：

```bash
PANEL_TEST_ADMIN_PASSWORD=browser-test-password bash scripts/test-browser.sh \
  /absolute/path/XrayR /absolute/path/xray-client
```

联调从无管理员 Cookie 的公开 Xray JSON 订阅获取客户端配置，并与管理导出核对节点和参数；随后使用这些配置建立真实 TCP / UDP 连接及验证密钥轮换后的订阅刷新。联调另需 Python 3、OpenSSL 与 Go。覆盖 VMess、Trojan、SS2022、VLESS 各传输、TLS / REALITY、XHTTP 四种模式、VLESS Encryption、流量上报、密钥更新、托管证书下载 / 轮换 / 版本确认及节点暂停恢复。脚本创建本地 TLS 1.3 / H2 目标，结束时软删除测试数据，不访问公网伪装站点。证书任务通过假签发器测试互斥、持久重试和账户保存，不调用真实 CA 或改写公网 DNS；实际 DNS / CA 验证请使用独立测试域名和最小权限凭据。二进制可在 [XrayR 仓库](https://github.com/Albert-Zhan/xrayR/tree/dev)通过其构建说明准备，面板独立 CI 不下载该私有仓库。

## JSON 处理

业务与接口使用 `encoding/json/v2`，原始 JSON 使用 `encoding/json/jsontext.Value`。HTTP 响应经本项目的 v2 编码入口写入 Gin，避免退回框架默认的旧 JSON 编码。ETag 编码必须使用 `json.Deterministic(true)`，保持相同配置的哈希稳定。

请求字段严格匹配 JSON 标签，拒绝重复字段、无效 UTF-8、未知字段和尾随 JSON 值。新增请求模型要显式填写 JSON 标签，并补接口回归。

## 修改约定

- 管理 API、节点协议和计量修改补接口或真实数据流回归，同步 `docs/api.md` 与节点后端。
- 数据库变更使用编号递增的 SQL，保留已执行文件的校验和；显式设计 DDL 中断恢复和数据一致性。
- 文档按当前能力组织，功能说明集中在对应模块，首页提供导航；不追加开发轮次、修复经过或逐功能升级记录。协议版本、保留策略、备份与真实兼容限制应保留。
- 界面修改使用真实 API 验证，配置和部署命令同步 README 与 `docs/deployment.md`。
- 不提交 `.env`、数据库备份、会话、接入密钥、协议私钥或未经脱敏的日志。

## 原生客户端格式验证

CI 使用 `python3 scripts/install-test-clients.py DIRECTORY` 下载固定版本的官方 Linux amd64 二进制，核对仓库固定的 SHA256 后设置 `GITHUB_ENV`。普通运行不会下载客户端。独立仓库 CI 同样启用原生解析；父仓库 CI 还执行真实握手，sing-box 的系统权限错误在 CI 中不能跳过。

本地可准备独立客户端二进制；它们只用于测试，不成为面板运行依赖：

```bash
export PANEL_TEST_MIHOMO=/absolute/path/mihomo
export PANEL_TEST_SINGBOX=/absolute/path/sing-box
export PANEL_TEST_V2RAY=/absolute/path/v2ray
go test -count=1 ./internal/protocol -run TestNativeSubscriptionClients
```

该用例对空配置、混合节点和各个单节点运行实际客户端配置检查。已验证版本：Mihomo 1.19.33、sing-box 1.14.4、V2Fly 5.53.0。sing-box REALITY 与当前核心的握手不兼容，兼容目录会筛除并解释；普通 VLESS 仍验证真实连接，详见[订阅兼容说明](docs/subscriptions.md)。未提供二进制时这些检查跳过，普通格式和筛选测试仍运行。

使用上述环境变量运行 `scripts/interop.py`，或通过 `test-browser.sh` 的双二进制联调入口，可追加原生客户端 TCP / UDP 与 Vision HTTPS 验证；Mihomo 部分另需 Python PyYAML。脚本从公开订阅下载配置，只对本地自签名测试证书加入信任或测试用验证设置，面板正常输出保持证书验证。

脚本还会重置订阅并验证旧 URL、VMess / VLESS / Trojan / SS2022 旧凭据无法新建连接，四种协议已建立的 TCP 连接被取消，新订阅能连接，并等待节点确认用户版本后断言。sing-box 启动需要执行环境允许创建 netlink socket；受限环境可显式设置 `PANEL_TEST_ALLOW_SINGBOX_UNAVAILABLE=1`，只跳过这一已识别的系统权限错误，输出 SKIP。该设置不跳过配置检查，也不掩盖其他协议或连接错误；不能将 SKIP 当作实际连接验证通过。

门户回归覆盖注册关闭 / 待开通、邮箱冲突回滚、管理员 / 用户会话隔离、CSRF、个人数据范围、密码会话撤销与订阅凭据重置。浏览器管理入口为 `/admin`；`web/tests/portal.spec.ts` 另覆盖公开官网、移动布局和完整用户开通流程。测试仅操作独立测试数据库。

业务模块的真实数据库回归包含并发库存 / 优惠码、余额流水、订单快照、跨用户权限、排队续购、退款、闰年月底及多实例重置；`web/tests/commerce.spec.ts` 验证商品上架、购买支付、钱包与人工收款。使用独立测试数据库，测试会创建商品和资金记录。

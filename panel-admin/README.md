# Panel Admin

使用 Go、Gin、GORM、go-redis v9 和 React / TypeScript / Vite 的简约节点管理后台。MySQL 保存配置与计量，Redis 保存会话、登录限流和近期在线 IP。

目前放在 XrayR 的 `dev/panel-admin` 下，拥有独立的 Go module、前端依赖、数据库迁移和构建流程，可在后续拆成独立仓库。它实现 SSPanel master 的节点 WebAPI 兼容层，数据库由本项目独立维护，不直接连接 SSPanel-UIM 的数据库。

## 当前功能

- 管理员登录、修改密码、退出登录；修改密码使所有旧会话失效。
- 节点增删改、启停、限速、流量配额与倍率、独立接入密钥及来源 IP / CIDR 白名单。
- 用户增删改、节点分配、配额、有效期、限速、来源 IP 数上限、凭据轮换。
- 复制三字段 XrayR 接入配置，按节点导出用户的 Xray 客户端出站配置。
- 流量统计、最近七天趋势、近期在线 IP、管理员操作日志。
- `/mod_mu` 节点配置、用户、流量与在线 IP 接口，支持 ETag / 304。

| 协议 | 本版配置 |
| --- | --- |
| VLESS | TCP/RAW、WebSocket、gRPC、HTTPUpgrade、XHTTP；TLS / REALITY、Vision、可选 VLESS Encryption |
| VMess | TCP、WebSocket、gRPC、HTTPUpgrade、XHTTP；可选普通 TLS |
| Trojan | TCP、WebSocket、gRPC、HTTPUpgrade、XHTTP；普通 TLS |
| SS2022 | AES-128 / AES-256，多用户原生 TCP / UDP |

REALITY 支持 TCP/RAW、gRPC、XHTTP。未启用 VLESS Encryption 时，Vision 仅用于 TCP/RAW + TLS/REALITY；启用 Encryption 后可用于以上各传输。XHTTP 模式支持 auto、packet-up、stream-up、stream-one。客户端导出使用 XUDP，并可启用 Vision 的 UDP443 变体。

传统 SS 多端口、TUIC 后续考虑；mKCP 未接入本面板。旧 `h2/http` 不接受保存。

首版仅有管理后台：不含用户门户、注册、支付、套餐、订阅分发、自动签发证书、远程执行节点命令或完整 SSPanel 数据导入。

## Docker 部署

进入本目录；需要 Docker Engine 和 Compose v2。

```bash
cd panel-admin
docker build -t panel-admin:local .
docker run --rm --user "$(id -u):$(id -g)" \
  --mount type=bind,src="$PWD",dst=/config --workdir /config \
  panel-admin:local init-env
```

生成的 `.env` 包含独立随机密码、数据库凭据和主加密密钥，已有文件不会被覆盖。编辑：

- `PANEL_PUBLIC_URL`：浏览器和节点访问的面板根地址，生产环境使用 HTTPS，例如 `https://panel.example.com`。
- 初始登录账户见 `PANEL_ADMIN_NAME` / `PANEL_ADMIN_PASSWORD`。首次成功初始化后，更改环境变量不会重置数据库中的密码；请通过管理后台修改。

```bash
docker compose up -d --build
docker compose logs --tail=100 panel
```

默认只在宿主机 `127.0.0.1:8080` 发布面板，MySQL / Redis 不发布端口。本机试用保持 `PANEL_PUBLIC_URL=http://127.0.0.1:8080`，浏览器使用这个地址。远程部署请按[部署说明](docs/deployment.md)配置 HTTPS 反向代理。

登录后依次创建节点 → 创建用户并分配节点 → 复制节点接入配置 → 启动 XrayR。不要对已使用的数据卷执行 `docker compose down -v`。

## 节点接入

节点列表点击“接入配置”，保存到节点的 `config.yml`：

```yaml
ApiHost: https://panel.example.com
ApiKey: <该节点独立的接入密钥>
NodeID: 1
```

然后运行当前仓库 `dev` 版本的 XrayR：

```bash
./XrayR -c config.yml
```

节点协议、监听端口与用户限制由面板下发。连接地址用于客户端连接；“实际监听端口”用于 XrayR 监听，“对外端口”用于端口映射后的客户端配置，0 表示与监听端口相同。

TLS 证书由节点提供：默认在节点配置目录下 `certs/<NodeID>/fullchain.pem` 和 `privkey.pem`。面板不保存、分发普通 TLS 私钥。修改密钥后要同步更新节点 `ApiKey`。

## 配置 VLESS / REALITY

1. 新建节点，协议选 **VLESS**；默认 TCP/RAW + REALITY + Vision。
2. 填写连接地址、监听端口、客户端 SNI、REALITY 目标（例如 `target.example.com:443`）。目标需要从节点可达并支持 TLS 1.3。
3. 保存时自动生成 X25519 密钥与 Short ID；高级设置可导入已有私钥、配置多个 SNI / Short ID、选择客户端指纹。
4. 给用户分配节点，复制节点接入配置启动 XrayR，再在用户列表导出客户端配置。

REALITY 不需要节点证书；TLS 方案仍需节点本地证书。私钥保存在加密的节点配置中，列表不返回私钥；客户端导出只含 REALITY 公钥与 Short ID。

切换 WS / HTTPUpgrade 时先将传输加密改为 TLS 或 none；这两种传输不支持 REALITY。XHTTP 可选择 TLS 或 REALITY，未启用 VLESS Encryption 时将 Flow 留空。

可选 **VLESS Encryption** 使用 ML-KEM-768 的节点密钥，客户端自动导出匹配的公钥配置；采用 native 外观、1-RTT 握手，不启用会话恢复。该功能和 REALITY 密钥彼此独立。编辑时清空私钥 / seed 会重新生成，需重新导出客户端配置。必须同时升级面板、XrayR 与客户端到支持对应功能的版本。

无 TLS / REALITY 且未启用 Encryption 的 VLESS 仅适用于受信链路；前置 TLS 终止场景需要另外匹配客户端与反代配置。本面板不会从公网域名推测反代的传输安全设置。

接口字段与自定义 SSPanel 扩展见 [API](docs/api.md)。

## 本地开发

需要 Go 1.27.3、Node.js 24+、MySQL 8.4 和 Redis 7+；数据库使用 utf8mb4。MySQL 账户需有该数据库的建表、索引和数据操作权限。

```bash
go run ./cmd/panel init-env
```

修改 `.env` 的 MySQL DSN / Redis URL 为开发服务地址。开发模式将 `PANEL_PUBLIC_URL` 设为 `http://127.0.0.1:5173`，与浏览器地址一致；保留 Go 后端监听 `127.0.0.1:8080`。生成配置的监听地址也可改为 loopback。

```bash
# 终端一
go run ./cmd/panel
# 终端二
cd web
npm ci
npm run dev
```

Vite 代理 `/api`、`/mod_mu` 和 `/healthz` 到 Go 后端。生产构建后由 Go 提供静态文件，不需要 Vite 服务器：

```bash
npm --prefix web run build
go build -trimpath -o dist/panel ./cmd/panel
# 将 PANEL_PUBLIC_URL 改回 Go 服务的对外地址
./dist/panel
```

## 验证

```bash
bash scripts/check.sh
```

Go 集成测试会创建并删除一个随机命名的临时数据库，Redis 使用独立前缀。只向测试数据库实例提供下列变量；测试账户需有 CREATE / DROP DATABASE 权限：

```bash
export PANEL_TEST_MYSQL_DSN='root:TEST_PASSWORD@tcp(127.0.0.1:3306)/?parseTime=true'
export PANEL_TEST_REDIS_URL='redis://127.0.0.1:6379/15'
go test -race -count=1 ./...
```

浏览器测试需要一个独立、空数据的测试面板，使用 `PANEL_TEST_ADMIN_PASSWORD` 指定其管理员密码。测试会创建节点与用户；不要指向生产面板。

```bash
cd web
npx playwright install --with-deps chromium
PANEL_TEST_BASE_URL=http://127.0.0.1:8080 \
  PANEL_TEST_ADMIN_PASSWORD=browser-test-password npm run test:e2e
```

还可用真实 XrayR 和 Xray 客户端验证 VMess、Trojan、SS2022 与 VLESS 各传输、TLS / REALITY、XHTTP 四种模式、VLESS Encryption + Vision 的转发和流量回报（需要 Python 3、OpenSSL、独立测试面板）：

```bash
# 从仓库根目录构建节点和客户端
bash scripts/build.sh dist/XrayR
go build -o dist/xray-client github.com/xtls/xray-core/main
PANEL_TEST_ADMIN_PASSWORD=browser-test-password python3 panel-admin/scripts/interop.py \
  --panel-url http://127.0.0.1:8080 --xrayr dist/XrayR --client dist/xray-client
```

脚本会创建临时节点和用户，以及本地 TLS 1.3 / H2 目标；结束时软删除。自签证书只用于测试客户端，不修改面板导出配置。还检查 REALITY 与用户密钥热更新、节点暂停恢复，不访问公网伪装站点。CI 单独运行本目录的 MySQL 8.4 / Redis 集成测试、浏览器测试与上述转发测试。XrayR 主程序的发布包与 Docker 构建保持独立。

## 运行语义

- 用户配额按节点倍率计费，上传 / 下载分别四舍五入到整数个字节；节点与每日历史记录原始字节。清零只重置当前配额计数，保留历史统计。
- 用户到期、超额、停用、撤销分配与凭据更新，在节点下一次同步后影响准入。已建立连接按节点行为处理，不承诺即时强制下线。
- 来源 IP 数限制由节点执行，表示 IP 数而非物理设备数；跨节点共享限制需额外配置 XrayR 的 Redis 全局来源 IP 限制。面板 Redis 会话库不会自动启用该能力。
- “在线 IP”表示近 180 秒收到过上报；节点“在线”表示近 10 分钟拉取过用户配置，不是实时连接或进程健康检查。
- 旧 WebAPI 没有批次 ID，响应丢失后的重试可能重复计费。首版保留兼容语义，没有用相同内容哈希去重，后续版本化协议应加入批次幂等标识。
- 主密钥必须随数据库备份；丢失后无法解密节点密钥与用户凭据。Redis 丢失会使会话失效、近期在线记录清空，持久计量仍在 MySQL。

更多：[部署与备份](docs/deployment.md) · [接口规范](docs/api.md) · [结构与扩展](docs/architecture.md)。

本项目采用 [MPL-2.0](LICENSE)，延续当前仓库许可。兼容设计参考 [SSPanel-UIM master](https://github.com/Anankke/SSPanel-Uim) 的 WebAPI；基础管理交互参考 [3x-ui](https://github.com/MHSanaei/3x-ui) 的功能划分，未引入其实现代码或数据库结构。

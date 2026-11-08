# Panel Admin

面向 [XrayR](../README.md) 的管理面板，提供官网、用户中心和管理员后台，集中管理节点、用户、套餐、订单、订阅与运营。项目处于开发阶段，尚未正式发布，以下按当前源码说明。

后端使用 Go / Gin / GORM / go-redis，前端使用 React / TypeScript / Vite。MySQL 保存配置、计量与业务数据，Redis 提供会话、限流和近期在线记录。面板与 XrayR 分别构建和部署，通过 SSPanel 兼容 WebAPI 及显式扩展通信，不共用 PHP SSPanel 数据库。

## 界面预览

以下为本地运行面板后截取的管理后台，使用独立演示数据。[查看全部 10 张后台截图](screenshots/README.md)，包含节点、用户、套餐、订单、财务、证书、审计和 Telegram 群组配置。

![管理后台概览](screenshots/01-overview.png)

## 功能与文档

| 模块                                                                                                         | 功能与操作说明                                                                     |
| ------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------- |
| [官网与用户门户](docs/portal.md)                                                                             | 站点介绍、公告、注册、个人节点与订阅、用户和管理员独立身份                         |
| [套餐与订单](docs/commerce.md)                                                                               | 套餐、时间包、流量包、多周期价格、优惠码、余额、排队续购、周期流量重置与待生效退款 |
| [邮件与支付](docs/payments.md)                                                                               | SMTP 验证、找回与换邮箱，支付宝当面付、Cryptomus、查单与异常款项                   |
| [充值码](docs/gift-cards.md)                                                                                 | 批量生成、CSV 发放、一次性兑换、停用与独立财务口径                                 |
| [用户支持与安全](docs/user-services.md)                                                                      | 工单、帮助中心、客户端指引、资料、TOTP、恢复码、登录会话与个人状态                 |
| [通知与 Telegram](docs/notifications-telegram.md)                                                            | 站内、邮件与私聊通知，机器人绑定、私聊查询、入群审批与群管理                       |
| [Telegram 登录](docs/telegram-login.md)                                                                      | 用户主动授权、私聊确认、浏览器账户核对，保留网站 MFA                               |
| [用户日志与时段倍率](docs/user-activity.md)                                                                  | 本人审计、用量日报、长期订阅历史、节点每周倍率策略与曲线                           |
| [客户端订阅](docs/subscriptions.md)                                                                          | SSPanel 格式入口、Mihomo / sing-box / V2Fly / Xray、自动识别、导入与二维码         |
| [访问审计](docs/detection.md)                                                                                | 域名、IP / CIDR、正则、拦截或仅记录、持久命中日志与保留策略                        |
| [证书管理](docs/certificates.md)                                                                             | PEM 上传、DNS 自动签发与续期、节点绑定、缓存及应用确认                             |
| [运营与安全](docs/operations.md)                                                                             | 管理员 MFA、组合支付、节点月度重置、离线告警、财务报告与注册防刷                   |
| [计量与运行状态](docs/reliability.md)                                                                        | 幂等入账、倍率余数、节点持久队列、运行及权限应用确认                               |
| [部署与备份](docs/deployment.md)                                                                             | Docker、启动命令、配置、HTTPS、数据服务与备份                                      |
| [API](docs/api.md) · [架构](docs/architecture.md) · [开发](CONTRIBUTING.md) · [独立仓库](docs/repository.md) | 接口、模块职责、验证与构建流程                                                     |

## 协议支持

| 协议   | 传输与安全                                                                                 |
| ------ | ------------------------------------------------------------------------------------------ |
| VLESS  | TCP/RAW、WebSocket、gRPC、HTTPUpgrade、XHTTP；TLS / REALITY、Vision、可选 VLESS Encryption |
| VMess  | TCP/RAW、WebSocket、gRPC、HTTPUpgrade、XHTTP；可选 TLS                                     |
| Trojan | TCP/RAW、WebSocket、gRPC、HTTPUpgrade、XHTTP；TLS                                          |
| SS2022 | AES-128 / AES-256，多用户原生 TCP / UDP                                                    |

REALITY 支持 TCP/RAW、gRPC、XHTTP。未启用 VLESS Encryption 时，Vision 需要 TCP/RAW + TLS/REALITY；启用后可用于以上传输。XHTTP 支持 auto、packet-up、stream-up、stream-one。不同客户端按能力筛选节点，页面显示兼容范围与排除原因。

不支持传统 SS 多端口、TUIC、mKCP、`h2/http`，不提供远程执行节点命令、完整 PHP SSPanel 数据导入、签到或邀请返利。

## Docker 部署

以下命令从面板项目根目录执行，需要 Docker Engine 和 Compose v2。在当前仓库先进入 `panel-admin/`；拆为独立仓库后直接进入克隆目录。

```bash
docker build -t panel-admin:local .
docker run --rm --user "$(id -u):$(id -g)" \
  --mount type=bind,src="$PWD",dst=/config --workdir /config \
  panel-admin:local init-env
```

生成的 `.env` 包含独立随机密码、数据库凭据和主加密密钥，已有文件不会被覆盖。编辑：

- `PANEL_PUBLIC_URL`：浏览器和节点访问的面板根地址，生产环境使用 HTTPS，例如 `https://panel.example.com`。
- 初始登录账户见 `PANEL_ADMIN_NAME` / `PANEL_ADMIN_PASSWORD`。首次成功初始化后，更改环境变量不会重置数据库中的密码；请通过管理后台修改。

```bash
docker compose -f docker-compose.yml config --quiet
docker compose up -d --no-build
docker compose logs --tail=100 panel
```

默认只在宿主机 `127.0.0.1:8080` 发布面板，MySQL / Redis 不发布端口。本机试用保持 `PANEL_PUBLIC_URL=http://127.0.0.1:8080`，浏览器使用这个地址。远程部署请按[部署说明](docs/deployment.md)配置 HTTPS 反向代理。

访问 `/admin` 登录管理后台。根路径 `/` 为官网，用户从 `/login` 登录。注册默认关闭，可在“设置 → 官网与用户门户”开启；新账户可购买套餐自动开通，也可由管理员分配节点、配额并启用服务。完整流程见[官网与用户门户](docs/portal.md)。

管理员登录后依次创建节点 → 创建用户并分配节点 → 复制节点接入配置 → 启动 XrayR。然后在用户列表打开“订阅管理”创建并复制客户端订阅；也可单独复制节点分享链接。不要对已使用的数据卷执行 `docker compose down -v`。

## 启动命令与配置

默认使用工作目录下的 `.env`，也可只通过进程环境变量运行。

```bash
./dist/panel                    # 等价于 serve
./dist/panel serve
./dist/panel --help
./dist/panel version
./dist/panel config check       # 离线校验，不连接数据库或启动证书任务
./dist/panel serve --config /etc/panel-admin/panel.env
```

需要 YAML 时，参考 [config.example.yaml](config.example.yaml)，复制为 `config.yaml` 并填写已有连接信息与主密钥，再执行 `./dist/panel config check -c config.yaml`、`./dist/panel serve -c config.yaml`。显式指定的文件必须存在；只读取选定的一个文件，不会同时叠加另一份 `.env`。

优先级为 **显式命令行参数 > 进程环境变量 > 配置文件 > 默认值**。`--listen`、`--public-url`、`--web-dir` 可覆盖对应设置；密码与主密钥使用文件或环境变量。配置在启动时解析、校验后传入服务，修改基础配置需重启。

`serve` 同时启动 HTTP 服务与证书续期 worker，退出时统一关闭；节点、用户及证书配置仍存 MySQL，由节点按同步周期应用。详细格式、路径与校验范围见[部署说明](docs/deployment.md#启动配置与命令)。

## 节点接入

节点列表点击“接入配置”，保存到节点的 `config.yml`：

```yaml
ApiHost: https://panel.example.com
ApiKey: <该节点独立的接入密钥>
NodeID: 1
```

使用与本面板扩展兼容的 [XrayR](https://github.com/Albert-Zhan/xrayR/tree/dev) 构建运行节点：

```bash
./XrayR -c config.yml
```

节点协议、监听端口与用户限制由面板下发。连接地址用于客户端连接；“实际监听端口”用于 XrayR 监听，“对外端口”用于端口映射后的客户端配置，0 表示与监听端口相同。

普通 TLS 节点可在“证书管理”创建证书，然后在节点编辑页选择绑定。DNS 模式由面板后台签发并自动续期，上传模式需自行更新；节点自动下载、校验、缓存并上报版本。未绑定时仍使用节点本地 `certs/<NodeID>/fullchain.pem` 和 `privkey.pem`。生产节点接入地址必须使用 HTTPS，详见[证书管理](docs/certificates.md)。轮换接入密钥后需同步更新节点 `ApiKey`。

## 客户端订阅

用户列表打开“订阅管理”，按需创建链接。默认按客户端识别，也可固定选择 SSPanel 风格的 json / clash / singbox / v2rayjson / sip008 / sip002 / ss / v2ray / trojan，以及 Mihomo、通用 Base64 / 原始链接和 Xray JSON。后台展示每种格式的兼容节点及筛选原因。

客户端可显示上传、下载、总配额和到期摘要；支持的列表另有“剩余流量、已用流量、套餐到期”条目，可关闭。重置订阅会同时轮换 UUID 和协议密码，在节点同步后拒绝旧凭据的新连接并取消其活动连接；禁用订阅只停止获取配置。

Mihomo 与 Clash 通用配置、V2Fly JSON V5 与 Xray JSON 分别提供，按客户端核心选择。格式、重置语义、用量显示和部署缓存要求见[客户端订阅](docs/subscriptions.md)。

## 配置 VLESS / REALITY

1. 新建节点，协议选 **VLESS**；默认 TCP/RAW + REALITY + Vision。
2. 填写连接地址、监听端口、客户端 SNI、REALITY 目标（例如 `target.example.com:443`）。目标需要从节点可达并支持 TLS 1.3。
3. 保存时自动生成 X25519 密钥与 Short ID；高级设置可导入已有私钥、配置多个 SNI / Short ID、选择客户端指纹。
4. 给用户分配节点，复制节点接入配置启动 XrayR，再在用户列表导出客户端配置。

REALITY 不需要节点证书；普通 TLS 可选择面板托管或节点本地文件。私钥保存在加密的节点配置中，列表不返回私钥；客户端导出只含 REALITY 公钥与 Short ID。

切换 WS / HTTPUpgrade 时先将传输加密改为 TLS 或 none；这两种传输不支持 REALITY。XHTTP 可选择 TLS 或 REALITY，未启用 VLESS Encryption 时将 Flow 留空。

可选 **VLESS Encryption** 使用 ML-KEM-768 的节点密钥，客户端自动导出匹配的公钥配置；采用 native 外观、1-RTT 握手，不启用会话恢复。该功能和 REALITY 密钥彼此独立。编辑时清空私钥 / seed 会重新生成，需重新导出客户端配置。面板、XrayR 与客户端均需支持所选功能。

无 TLS / REALITY 且未启用 Encryption 的 VLESS 仅适用于受信链路；前置 TLS 终止场景需要另外匹配客户端与反代配置。本面板不会从公网域名推测反代的传输安全设置。

接口字段与自定义 SSPanel 扩展见 [API](docs/api.md)。

## 运行与数据

- 用户配额按节点倍率计费，每节点 / 用户分别累计千分之一字节余数，拆批不改变累计计费。每日统计同时展示原始字节与计费用量；套餐周期计数独立重置。
- 用户停用、到期、超额、撤销分配或凭据轮换，在 XrayR 下一次成功同步后撤销准入并取消旧凭据的活动连接；不是面板保存时立即断流。
- 来源 IP 数由节点执行，不等于物理设备数。跨节点共享名额需配置 XrayR 的 Redis 全局来源 IP 限制。
- 在线 IP 表示最近 180 秒收到过上报。节点可用在线要求运行上报新鲜、监听就绪、启用且配额可用；接口拉取时间单独展示，不等于健康检查。
- `/api/node/v1/traffic` 使用批次 ID 去重；兼容 `/mod_mu/users/traffic` 没有批次标识，不保证网络重试幂等。
- MySQL 与原主密钥必须配套备份。Redis 丢失会使会话失效、近期在线记录清空，持久业务和计量仍在 MySQL。

本地开发、数据库 / 浏览器测试及真实节点联调见[维护指南](CONTRIBUTING.md)。独立构建与工作流配置见[独立仓库说明](docs/repository.md)。

本项目采用 [MPL-2.0](LICENSE)。兼容设计参考 [SSPanel-UIM](https://github.com/Anankke/SSPanel-Uim) 的 WebAPI，管理交互参考 [3x-ui](https://github.com/MHSanaei/3x-ui) 的功能划分。

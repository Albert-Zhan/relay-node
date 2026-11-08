# Panel Admin

面向 XrayR 节点的管理面板，提供官网、用户门户和管理员后台，集中管理节点协议、用户、配额、限速和来源 IP 限制，并查看流量与操作记录。

后端使用 Go / Gin / GORM / go-redis v9，Cobra 管理启动命令、Viper 解析启动配置；前端使用 React / TypeScript / Vite。MySQL 保存配置与计量，Redis 保存会话、登录限流和近期在线 IP。应用提供 SSPanel WebAPI 兼容接口，使用独立数据库。

[套餐与订单](docs/commerce.md) · [官网与用户门户](docs/portal.md) · [客户端订阅](docs/subscriptions.md) · [可靠计量与状态](docs/reliability.md) · [访问审计](docs/detection.md) · [部署与备份](docs/deployment.md) · [接口规范](docs/api.md) · [开发与测试](CONTRIBUTING.md) · [独立仓库配置](docs/repository.md)

## 当前功能

- 管理员 TOTP / 一次性恢复码、注册 Turnstile 与邮箱域名过滤。
- 余额与网关组合支付、节点总流量月度重置、节点离线 / 恢复通知。
- 今日 / 本月 / 累计收款、财务明细和 CSV、财务日报 / 周报 / 月报。
- 用户审计规则与本人命中、可选用量日报、长期订阅历史及 Telegram 私聊日志查询。
- [Telegram 登录](docs/telegram-login.md)：绑定账户主动开启，机器人私聊确认、浏览器核对账户，保留 TOTP / 恢复码验证。
- 节点每周时段倍率与曲线、IANA 时区、历史策略和持久化批次时间计费。

- 用户工单、可发布帮助教程、客户端目录、维护公告与个人状态 / 用量查询。
- TOTP 双重认证、一次性恢复码、个人资料与登录会话管理。
- 套餐、时间包、流量包与多周期价格；订单快照、排队续购、余额支付、人工收款、支付宝当面付、Cryptomus、优惠码、充值码与余额流水。
- 按购买日每 N 天 / 每 N 月重置流量，支持月底、闰年、多实例并发与重启补跑；待生效套餐退款到余额。

- 官网介绍与公告、注册开关；用户注册 / 登录、个人流量与节点、订阅管理和账户安全。
- 管理员与用户独立认证、会话与接口权限；管理员可为现有代理用户建立门户账户、重置登录密码。
- 管理员登录、修改密码、退出登录；修改密码使所有旧管理会话失效。
- 节点增删改、启停、限速、流量配额与倍率、独立接入密钥及来源 IP / CIDR 白名单。
- 用户增删改、节点分配、配额、有效期、限速、来源 IP 数上限、凭据轮换。
- 复制三字段 XrayR 接入配置；导出有效节点的 Xray 出站配置与分享链接。
- 用户独立订阅令牌、启停、订阅与连接凭据一并重置；SSPanel 九类格式、Mihomo、通用链接及 Xray JSON，自动识别与流量 / 到期显示。
- 流量统计、累计倍率余数、幂等批次入账、最近七天趋势、近期在线 IP、管理员操作日志。
- 节点监听自检、配置/用户/规则应用版本与待报流量状态，区分监听在线和业务可用。
- 目标域名 / IP / CIDR / 正则访问规则，拦截或仅记录、节点范围、规则测试与命中日志。
- 审计本地持久化、积压/省略计数与错误状态、批量入库、可配置自动保留策略。
- 新版后端同步撤权后取消旧凭据的活动连接，防止停用或重置后仍保持旧连接。
- 普通 TLS 证书上传、DNS 自动签发与续期、节点绑定、版本和应用状态。
- `/mod_mu` 节点配置、用户、流量与在线 IP 接口，支持 ETag / 304。

| 协议 | 本版配置 |
| --- | --- |
| VLESS | TCP/RAW、WebSocket、gRPC、HTTPUpgrade、XHTTP；TLS / REALITY、Vision、可选 VLESS Encryption |
| VMess | TCP、WebSocket、gRPC、HTTPUpgrade、XHTTP；可选普通 TLS |
| Trojan | TCP、WebSocket、gRPC、HTTPUpgrade、XHTTP；普通 TLS |
| SS2022 | AES-128 / AES-256，多用户原生 TCP / UDP |

REALITY 支持 TCP/RAW、gRPC、XHTTP。未启用 VLESS Encryption 时，Vision 仅用于 TCP/RAW + TLS/REALITY；启用 Encryption 后可用于以上各传输。XHTTP 模式支持 auto、packet-up、stream-up、stream-one。客户端导出使用 XUDP，并可启用 Vision 的 UDP443 变体。

传统 SS 多端口、TUIC、mKCP 尚未接入；旧 `h2/http` 不接受保存。

当前提供官网、用户门户、管理后台及令牌授权的客户端订阅，支持 SMTP 邮箱验证、邮件找回和自助换邮箱，支持两种在线支付网关；不包含远程执行节点命令或完整 SSPanel 数据导入。不同客户端按协议能力筛选节点，后台展示兼容范围。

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

访问 `/admin` 登录管理后台。根路径 `/` 为官网，用户从 `/login` 登录。注册默认关闭，可在“设置 → 官网与用户门户”开启；新注册用户需要管理员分配节点、配额并启用服务。完整流程见[官网与用户门户](docs/portal.md)。

管理员登录后依次创建节点 → 创建用户并分配节点 → 复制节点接入配置 → 启动 XrayR。然后在用户列表打开“订阅管理”创建并复制客户端订阅；也可单独复制节点分享链接。不要对已使用的数据卷执行 `docker compose down -v`。

## 启动命令与配置

默认使用工作目录下的 `.env`，也可只通过进程环境变量运行。既有 Docker / Compose 用法继续有效，配置无需迁移。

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

`serve` 同时启动 HTTP 服务与证书续期 worker，退出时统一关闭；节点、用户及证书配置仍存 MySQL，按原有同步流程生效。详细格式、路径与校验范围见[部署说明](docs/deployment.md#启动配置与命令)。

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

客户端可显示上传、下载、总配额和到期摘要；支持的列表另有“剩余流量、已用流量、套餐到期”条目，可关闭。重置订阅会同时轮换 UUID 和协议密码，让旧下载配置在节点同步后停止接受新连接；禁用订阅只停止获取配置。

Mihomo 与 Clash 通用配置、V2Fly JSON V5 与 Xray JSON 分别提供，按客户端核心选择。格式、重置语义、用量显示和部署缓存要求见[客户端订阅](docs/subscriptions.md)。

## 配置 VLESS / REALITY

1. 新建节点，协议选 **VLESS**；默认 TCP/RAW + REALITY + Vision。
2. 填写连接地址、监听端口、客户端 SNI、REALITY 目标（例如 `target.example.com:443`）。目标需要从节点可达并支持 TLS 1.3。
3. 保存时自动生成 X25519 密钥与 Short ID；高级设置可导入已有私钥、配置多个 SNI / Short ID、选择客户端指纹。
4. 给用户分配节点，复制节点接入配置启动 XrayR，再在用户列表导出客户端配置。

REALITY 不需要节点证书；普通 TLS 可选择面板托管或节点本地文件。私钥保存在加密的节点配置中，列表不返回私钥；客户端导出只含 REALITY 公钥与 Short ID。

切换 WS / HTTPUpgrade 时先将传输加密改为 TLS 或 none；这两种传输不支持 REALITY。XHTTP 可选择 TLS 或 REALITY，未启用 VLESS Encryption 时将 Flow 留空。

可选 **VLESS Encryption** 使用 ML-KEM-768 的节点密钥，客户端自动导出匹配的公钥配置；采用 native 外观、1-RTT 握手，不启用会话恢复。该功能和 REALITY 密钥彼此独立。编辑时清空私钥 / seed 会重新生成，需重新导出客户端配置。必须同时升级面板、XrayR 与客户端到支持对应功能的版本。

无 TLS / REALITY 且未启用 Encryption 的 VLESS 仅适用于受信链路；前置 TLS 终止场景需要另外匹配客户端与反代配置。本面板不会从公网域名推测反代的传输安全设置。

接口字段与自定义 SSPanel 扩展见 [API](docs/api.md)。

## 开发与维护

本地开发、数据库集成测试、浏览器测试和真实节点联调见 [维护指南](CONTRIBUTING.md)。接口字段变更需要同时核对节点后端和客户端导出。

项目带有独立仓库使用的 `.github/`，包括 CI、镜像发布、依赖更新和提报模板。当前放在子目录时由 XrayR 根目录的工作流验证，拆仓步骤和发布行为见[独立仓库配置](docs/repository.md)。

## 运行语义

- 用户配额按节点倍率计费，上传 / 下载分别四舍五入到整数个字节；节点与每日历史记录原始字节。清零只重置当前配额计数，保留历史统计。
- 用户到期、超额、停用、撤销分配与凭据更新，在节点下一次同步后影响准入。已建立连接按节点行为处理，不承诺即时强制下线。
- 来源 IP 数限制由节点执行，表示 IP 数而非物理设备数；跨节点共享限制需额外配置 XrayR 的 Redis 全局来源 IP 限制。面板 Redis 会话库不会自动启用该能力。
- “在线 IP”表示近 180 秒收到过上报；节点“在线”表示近 10 分钟拉取过用户配置，不是实时连接或进程健康检查。
- 旧 WebAPI 没有批次 ID，响应丢失后的重试可能重复计费。当前保留兼容语义，没有用相同内容哈希去重；对账时需考虑这一限制。
- 主密钥必须随数据库备份；丢失后无法解密节点密钥、用户凭据、DNS 凭据、ACME 账户及证书私钥。Redis 丢失会使会话失效、近期在线记录清空，持久计量仍在 MySQL。

更多：[部署与备份](docs/deployment.md) · [接口规范](docs/api.md) · [结构与扩展](docs/architecture.md)。

本项目采用 [MPL-2.0](LICENSE)。兼容设计参考 [SSPanel-UIM master](https://github.com/Anankke/SSPanel-Uim) 的 WebAPI；基础管理交互参考 [3x-ui](https://github.com/MHSanaei/3x-ui) 的功能划分，未引入其实现代码或数据库结构。

邮件与商户配置、回调、查单补单及异常款项处理见 [邮件与支付](docs/payments.md)。

用户工单、帮助中心、TOTP、登录会话、客户端接入与状态查询见 [用户支持、安全与接入](docs/user-services.md)。

站内消息、邮件 / Telegram 通知、机器人绑定和私聊查询、入群校验、审批与群管理见 [通知与 Telegram](docs/notifications-telegram.md)。

管理员 MFA、组合支付、节点周期、运营告警、财务与注册策略见 [运营与安全](docs/operations.md)。

批量生成、发放、兑换和停用充值码见 [充值码与礼品余额](docs/gift-cards.md)。

用户审计、长期订阅历史、用量日报、私聊查询和节点时段计费见 [用户日志与时段倍率](docs/user-activity.md)。

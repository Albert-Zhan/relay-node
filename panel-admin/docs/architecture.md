# 结构与扩展

[项目首页](../README.md) · [接口规范](api.md) · [独立仓库配置](repository.md)

应用使用独立的 Go module、前端依赖、数据库迁移和构建流程，不依赖父目录 Go 包。当前仓库额外执行与 XrayR 的联调；独立仓库的构建与浏览器测试可单独运行。

| 目录 | 职责 |
| --- | --- |
| `cmd/panel` | init-env、启动、信号关闭 |
| `internal/config` | 环境配置、来源校验基础配置 |
| `internal/secret` | 密钥生成与 AES-GCM 带用途认证的加密 |
| `internal/protocol` | 协议验证、SSPanel runtime 映射、客户端出站、分享链接与配置集生成 |
| `internal/store` | GORM 持久层、事务、计费、SQL 迁移 |
| `internal/httpapi` | Gin 管理 / 用户 / 公开 API、独立会话 / CSRF、兼容节点接口 |
| `web/src` | React 官网、用户门户与管理后台，按入口延迟加载 |
| `web/tests` | Playwright 管理与门户流程测试 |

MySQL 是业务状态来源。Redis 不参与流量入账，宕机会影响登录、健康检查与在线展示，但不会让已提交的流量丢失。敏感字段在 MySQL 中加密，哈希用于查询节点密钥和订阅令牌；主密钥与数据库分开保管。主密钥指纹用于阻止误配置，当前没有在线主密钥轮换工具。

迁移使用显式 SQL 与校验和，不依赖 AutoMigrate 隐式变更。当前仅建表迁移，DDL 失败可重跑；后续数据迁移必须单独设计中断恢复。节点配置与用户修改、计费、敏感操作均在事务中提交，操作审计与配置修改同事务。

SSPanel 兼容层提供 VLESS / REALITY 扩展，协议层进行组合验证与密钥生成；XrayR 接收有类型的 `vless_decryption` 和 `xhttp-opts`，不接受面板直接下发任意核心配置。REALITY 使用 X25519，VLESS Encryption 使用 ML-KEM-768，密钥都保存在已有加密 settings 中，不需要修改现有 SQL 迁移。

## 后续扩展

`/api/node/v1` 承载托管证书、幂等流量和运行状态扩展，保留 `/mod_mu` 兼容入口。节点上报配置 / 规则实际应用版本，管理后台区分拉取心跳和配置应用状态；用户逐项的应用确认尚未实现。

可按需增加：管理员恢复 CLI、MFA / 多管理员权限、历史归档、告警、节点配置校验与连接诊断、用户分组和周期配额重置。这些功能尚未实现。

## 托管证书

`internal/certificates` 负责域名 / PEM 校验、三种 DNS 服务商、ACME 账户和续期调度。`cmd/panel` 在 HTTP 服务旁启动一个可取消的后台 worker，无需额外 cron 或 Redis 队列。任务期限、失败次数与下次检查时间保存在 MySQL；每张证书使用连接级 advisory lock，允许多实例启动时避免同时签发同一证书。数据库恢复后可继续检查。

`certificates` 保存配置及当前版本，`certificate_versions` 保存不可变的证书与加密私钥，`node_certificates` 保存节点绑定和实际应用状态。凭据、账户、私钥按独立用途加密，不进入普通列表或日志。修改凭据会递增配置版本；运行中的旧任务不能覆盖新配置。签发成功并验证后才递增证书版本，失败保留旧版本。

节点配置只携带扩展版本、证书 ID、目标版本和域名。独立 Bearer 接口仅返回当前节点绑定的证书；节点将证书校验后放入原子缓存，实际安装成功才上报 applied。证书更新沿用后端不可变核心配置和受影响节点重建机制，首版不承诺无连接中断。

## 启动生命周期与配置

`cmd/panel` 只负责 Cobra 命令、参数和随机配置生成。`internal/config` 使用独立 Viper 实例合并文件、环境变量与非敏感 CLI 覆盖值，严格解码为配置结构体并验证。`.env` 注册兼容解码器，保留密码中的字面字符；不会将文件导入全局进程环境。配置检查与服务启动共用加载 / 校验入口。

`internal/app.Run(ctx, cfg)` 持有 MySQL、Redis、HTTP server 与证书、审计维护、套餐周期和支付核对 worker。完成数据服务准备并成功绑定 HTTP 端口后启动 worker；父 context 控制两者的退出，HTTP 有 15 秒的优雅关闭窗口，数据库在后台任务退出后关闭。后台任务不由 HTTP 请求触发，`help`、`version`、`init-env`、`config check` 不启动它。

基础配置只在启动时读取，无热更新。业务层不持有 Viper 或从全局读取可变配置；节点、用户及证书业务状态继续经由 MySQL 管理。

## 准入与订阅

`internal/store/access.go` 集中定义用户和节点的有效性规则及 SQL 筛选。节点用户下发、管理员客户端导出与订阅共用它；后台的 `access_state` 由同一规则计算，管理员开关继续单独保存。

管理员和用户分别通过各自会话 / CSRF 管理授权范围内的订阅，客户端通过独立令牌获取配置。MySQL 保存持久授权、令牌哈希、可重新展示的加密原值和长期请求历史；修改与操作审计同事务，订阅重置在同一用户行锁中一并轮换 UUID 和协议密码。Redis 负责限流与有上限、带过期的兼容请求缓存，不缓存连接凭据。`internal/protocol` 提供客户端格式生成，Gin 层负责授权、响应元数据和格式错误，XrayR 不承担订阅生成。详见[使用与边界](subscriptions.md)。

客户端格式目录与兼容性筛选位于 `internal/protocol/formats.go`，Mihomo、Clash、sing-box 和 V2Fly 的原生字段生成位于 `client_formats.go`。同一节点保留公开连接参数并按目标格式生成；不支持的组合有明确筛选原因。流量信息使用已入账的用户计数，信息条目复用有效节点，不参与自动选择组。格式扩展不向 XrayR 下发任意客户端配置，也不引入额外数据库或后台更新任务。


## 门户身份

`portal_accounts` 以 user_id 一对一绑定代理用户，独立保存规范化邮箱、bcrypt 登录密码、网页登录开关和会话版本；管理员身份继续保存在 `admins`。代理服务开关、配额与节点分配只由管理员管理。`portal_site_settings` 保存公开站点配置，注册默认关闭。注册在事务中读取注册开关并创建待开通用户、账户与活动；重复邮箱回滚整笔创建。

用户 Redis 会话使用 `user-session:` 命名空间和 `panel_user_session` Cookie，管理员保持原命名空间与 Cookie；门户授权每次核对数据库会话版本、账户开关和用户未删除状态。写操作在事务内重验版本并按用户行 → 门户账户行的统一顺序加锁，密码重置与订阅轮换不会通过旧会话越权提交。用户活动保存于 `portal_audits`，不把用户 ID 当成管理员 ID。详细边界和开通流程见[官网与门户](portal.md)。

## 业务与周期

`products` / `product_prices` 管理商品与时长，`commerce_orders` 保存价格与权益快照。`wallets` / `wallet_entries` 记录余额与不可变流水，`coupons` 在付款事务内占用使用次数。`user_services` 只保存当前生效服务，排队套餐留在订单表；`service_cycles` 为重置前计费流量提供历史记录。

所有用户业务写入先锁用户行，随后校验门户会话版本、订单、商品库存和优惠码，再提交资金及权益。业务 worker 与证书、审计维护 worker 一同随 Go 服务启动和退出，每 30 秒推进到期订单和周期重置，通过数据库锁与唯一周期键协调副本。无需额外 Cron 或新服务。

## 邮件与支付核对

`internal/mailer` 使用经过证书验证的 SMTP TLS 发送安全验证码；`email_challenges` 保存 HMAC 摘要、用途、目标、会话版本及有效期。成功验证与账户更改在一个事务中，重置密码和换邮箱同时撤销旧会话。

`internal/payments` 实现支付宝 RSA2 和 Cryptomus 协议，`internal/checkout` 管理有界查单任务，HTTP 层处理所有权、CSRF 与回调验签。签名通知只触发服务器主动查单；`payment_attempts`、唯一 `payment_receipts`、`payment_events` 记录核对过程，结算复用商品订单事务。到账与交付冲突时保留凭据并进入待核对，不丢弃款项或重复开通。见 [邮件与支付](payments.md)。

## 用户支持与安全

`internal/otp` 提供带 RFC 测试向量的 TOTP。登录第二因素与会话授予均重新验证账户、会话版本和 MFA 配置版本；MySQL 登录会话记录与 Redis 令牌共同鉴权。`internal/maintenance.Portal` 分批清理已过期 30 天的会话元数据，随服务启动并接受统一 context 取消。

`support_tickets` 与 `ticket_messages` 在用户锁下提交，用户身份由会话取得，客服身份由管理员会话取得；请求编号约束提供提单和回复幂等。公开帮助查询只读已发布文章，客户端目录与维护公告由管理员维护。用户状态仅投影自己的分配节点和所需运行字段；在线报告同时更新用户隔离的 Redis 索引，用量查询沿用原始日统计。参见 [用户支持、安全与接入](user-services.md)。

`internal/messaging` 负责通知调度、加密 outbox 投递、Telegram Webhook 更新与群策略；`internal/telegram` 仅封装固定官方 Bot API。业务事务通过 `store.NotificationTx` 追加幂等事件，后台 worker 分批展开渠道和公告、领取租约并发送；不在业务 / Webhook 事务中执行外部网络请求。通知不依赖支付网关是否启用。详见 [通知与 Telegram](notifications-telegram.md)。

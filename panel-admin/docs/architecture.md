# 结构与扩展

[项目首页](../README.md) · [接口规范](api.md) · [开发与维护](../CONTRIBUTING.md) · [独立仓库配置](repository.md)

panel-admin 使用独立的 Go module、前端依赖、数据库和构建流程，不依赖父目录 Go 包。与 XrayR 通过 SSPanel 兼容 WebAPI 及显式扩展通信；XrayR 运行代理，面板负责管理、订阅和业务结算。

## 模块职责

| 目录                                      | 职责                                                     |
| ----------------------------------------- | -------------------------------------------------------- |
| `cmd/panel`                               | Cobra 命令、配置生成、管理员 MFA 恢复入口                |
| `internal/config` / `internal/app`        | 启动配置验证、数据服务与 HTTP / worker 生命周期          |
| `internal/secret` / `internal/otp`        | 用途隔离加密、令牌摘要、TOTP 与恢复码验证                |
| `internal/protocol`                       | 节点参数校验、SSPanel 映射、客户端格式与兼容筛选         |
| `internal/store`                          | GORM 持久层、显式 SQL、权限、订单、余额与计量事务        |
| `internal/httpapi`                        | 管理 / 用户 / 公开 / 节点 API、角色会话、CSRF 与来源校验 |
| `internal/certificates`                   | DNS 签发、ACME 账户、证书验证及续期调度                  |
| `internal/payments` / `internal/checkout` | 支付网关协议与有界查单核对                               |
| `internal/mailer` / `internal/telegram`   | SMTP TLS 与 Telegram Bot API 客户端                      |
| `internal/messaging`                      | 通知事件、加密投递队列、Telegram 登录确认、私聊及群策略  |
| `internal/maintenance`                    | 会话、用户日志等保留期清理                               |
| `web/src` / `web/tests`                   | React 官网、用户与管理入口，以及 Playwright 流程验证     |

## 存储与事务

MySQL 是配置、订单、资金、计量、审计和投递任务的持久来源。Redis 提供会话、请求与发送限流、近期在线 IP；不参与流量入账事务。Redis 故障会影响认证、写操作、通知发送与健康检查，不会删除已提交的 MySQL 业务数据。

敏感字段使用主密钥和独立用途加密，节点接入密钥、订阅令牌和恢复码使用摘要查询。主密钥与数据库配套备份；数据库内的主密钥指纹阻止误配置，不提供在线主密钥轮换工具。

数据库使用内置显式 SQL 与校验和，不使用 AutoMigrate。启动通过连接级 advisory lock 串行准备结构；DDL 可能部分提交，变更必须设计中断恢复，不能假定重跑全部语句安全。已执行 SQL 保持不变，结构变更使用编号递增的文件。

用户业务写入按用户行、门户账户行的顺序加锁，再校验会话版本及资源归属。余额、库存、优惠码、订单、权益与操作审计在同一事务中提交；稳定业务编号、唯一约束和回执负责重试幂等。

## 启动与后台任务

`internal/config` 使用独立 Viper 实例合并文件、环境变量与非敏感 CLI 覆盖值，严格解码并验证。配置只在启动时读取，不持有全局可变 Viper，不将文件值导入进程环境。业务设置由 MySQL 管理。

`internal/app.Run(ctx, cfg)` 持有 MySQL、Redis、HTTP server 和后台任务。数据服务就绪并成功绑定 HTTP 端口后启动任务；父 context 控制退出，HTTP 有 15 秒优雅关闭窗口，后台任务结束后关闭数据库。`help`、`version`、`init-env`、`config check` 不启动这些任务。

后台任务包括证书续期、订单与服务周期、支付核对、通知及公告投递、节点告警、财务报告与保留期清理。任务计划、租约和业务状态保存在 MySQL，行锁、advisory lock 或唯一键协调多个实例，无需额外 Cron 或队列服务。

## 节点协议与计量

`/mod_mu` 提供 SSPanel 兼容入口；`/api/node/v1` 承载托管证书、幂等流量和运行状态。面板在节点响应中声明各扩展版本，节点只发送已协商字段。运行、配置 / 用户 / 规则摘要及监听状态用于应用确认，接口拉取心跳单独保留，见[计量与运行状态](reliability.md)。

协议层校验组合并生成密钥，不接受面板直接下发任意核心 JSON。REALITY 使用 X25519，VLESS Encryption 使用 ML-KEM-768；密钥保存在加密节点配置中，客户端导出仅含所需公开参数。

流量事务按节点与固定批次 ID 去重，同时更新原始字节、倍率余数、配额和日统计。时段策略只追加版本，带采集时间的批次读取对应历史策略；已确认批次重试不重新计费。节点月度重置与用户套餐周期分别归档和推进，见[时段倍率](user-activity.md)与[运营管理](operations.md)。

## 证书

`certificates` 保存配置及当前版本，`certificate_versions` 保存不可变的证书与加密私钥，`node_certificates` 保存绑定和应用状态。每张证书使用连接级 advisory lock 避免并发签发，配置版本阻止过期任务覆盖新配置。

节点使用自身 Bearer 密钥下载绑定证书，校验后写入原子缓存；实际安装成功才上报 applied。DNS 凭据留在面板，节点不接触签发账户。证书变化通过受影响节点重建应用，可能中断连接，详见[证书管理](certificates.md)。

## 门户身份与订阅

`portal_accounts` 与代理用户一对一关联，保存规范化邮箱、bcrypt 密码、登录开关、MFA 及会话版本；管理员身份保存于 `admins`。网络权限由管理配置和已支付订单权益决定，用户不能直接改写配额或节点分配。注册默认关闭，开启后在事务中创建待开通用户及门户账户。

用户和管理员的 Cookie、CSRF、Redis 命名空间与 SQL 会话分别校验。敏感写入重验版本与账户状态，第二因素消费和登录授予使用账户锁。Telegram 登录需绑定账户主动授权，由浏览器证明和私聊确认共同授权，保留 MFA 校验，见[Telegram 登录](telegram-login.md)。

`internal/store/access.go` 定义用户和节点有效性规则，节点用户下发、管理导出、`access_state` 与订阅共用。订阅使用独立令牌，重置在用户锁内同时轮换令牌、UUID 和协议密码。MySQL 保存授权、摘要、加密令牌及长期访问历史，Redis 负责订阅请求限流，不保存访问历史。

`internal/protocol/formats.go` 管理格式目录和兼容筛选，`client_formats.go` 生成 Mihomo、Clash、sing-box、V2Fly 等原生字段。订阅由面板生成，XrayR 不承担格式转换，详见[客户端订阅](subscriptions.md)。

## 订单、支付与通知

`products` / `product_prices` 管理商品与时长，`commerce_orders` 保存成交价格及权益快照。`wallets` / `wallet_entries` 保存余额和不可变流水，优惠码在付款事务内占用次数，充值码按摘要一次性兑换。当前服务保存在 `user_services`，待生效套餐留在订单表，周期归档使用 `service_cycles`。

支付宝 RSA2 与 Cryptomus 回调先验签，再由服务器主动查单。`payment_attempts`、`payment_receipts`、`payment_events` 保存核对过程，结算复用订单事务；余额预付与网关差额使用同一冻结方案。交付冲突保留原收款并进入待核对，不重复收款或开通，详见[邮件与支付](payments.md)。

邮件验证码由请求通过 SMTP TLS 提交，`email_challenges` 保存用途隔离的 HMAC 摘要、有效期和会话版本，验证消费与账户修改同事务。工单回复、套餐生效、到账、维护与用户日报通过业务事务追加通知事件。

`internal/messaging` 展开渠道、领取投递租约并发送加密 outbox；发送前复查偏好、绑定和当前权限。Webhook 更新 ID 在 SQL 中去重，业务及 Webhook 事务内不请求外部网络。群审批与管理动作另核对发起人、目标和机器人权限，详见[通知与 Telegram](notifications-telegram.md)。

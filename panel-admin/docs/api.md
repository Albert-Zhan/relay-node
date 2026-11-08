# API 契约

[项目首页](../README.md) · [部署配置](deployment.md) · [架构](architecture.md)

所有管理接口使用 JSON。大小上限 1 MiB，未知字段拒绝；ID 为正整数，列表使用 `page` / `page_size`，每页最多 100。错误使用 HTTP 4xx / 5xx 与 `{ "error": "..." }`，不返回数据库内部信息。时间为 UTC RFC3339。

JSON 编解码使用 Go JSON v2。请求字段名区分大小写，重复字段、无效 UTF-8、管理 / 上报模型中的未知字段和尾随 JSON 值会被拒绝。响应中的普通 nil 切片 / map 按 v2 默认输出 `[]` / `{}`；配置 ETag 使用确定性编码。

## 管理 API

前缀 `/api/admin`。`POST /login` 输入 `{ "name": "admin", "password": "...", "code": "..." }`；未开启 MFA 时可省略 code，开启后缺少 code 返回 `{mfa_required:true}`，不授予会话。完成验证后返回 `{ "role": "admin", "name": "admin", "csrf_token": "..." }`，并设置 HttpOnly、SameSite=Strict 会话 Cookie；HTTPS 使用 Secure。登录每来源 IP 每分钟最多 10 次。

除登录外均需 Cookie。写请求还需 `X-CSRF-Token`；如果存在 Origin，必须等于 `PANEL_PUBLIC_URL`。会话绝对有效期 8 小时，前端仅在内存持有 CSRF，不把凭据放入 localStorage。

| 方法               | 路径                             | 含义                                                                                 |
| ------------------ | -------------------------------- | ------------------------------------------------------------------------------------ |
| GET                | `/session`                       | 当前账户与 CSRF                                                                      |
| POST               | `/logout`                        | 撤销当前登录会话                                                                     |
| POST               | `/password`                      | `{current,password}`；变更后所有会话失效                                             |
| GET                | `/dashboard`                     | 配置数量、在线统计、累计原始流量与最近七天日统计                                     |
| GET / POST         | `/nodes`                         | 分页列表 / 新建，支持 q 搜索                                                         |
| GET / PUT / DELETE | `/nodes/:id`                     | 配置详情与接入密钥 / 完整替换配置 / 软删除                                           |
| GET                | `/nodes/:id/runtime`             | 按需读取运行详情及配置、用户、规则目标摘要，不返回接入密钥                            |
| POST               | `/nodes/:id/status`              | `{enabled:true/false}`                                                               |
| POST               | `/nodes/:id/rotate-key`          | 旧接入密钥立即失效，详情接口获取新值                                                 |
| POST               | `/nodes/:id/reset-traffic`       | 清零节点当前配额计数                                                                 |
| GET / POST         | `/users`                         | 分页列表 / 新建，支持 q 搜索                                                         |
| GET / PUT / DELETE | `/users/:id`                     | 网络凭据 / 完整替换用户配置 / 软删除                                                 |
| GET                | `/users/:id/connections`         | 仅导出当前有效用户与节点；返回 Xray outbounds、可表达时的 share_link；含敏感凭据     |
| GET / POST         | `/users/:id/subscription`        | 读取状态 / 幂等创建；返回 urls、formats、info_names、eligible_nodes、recent_requests |
| POST               | `/users/:id/subscription/rotate` | 同事务轮换令牌、UUID、协议密码，保留订阅开关与配额                                   |
| POST               | `/users/:id/subscription/status` | `{enabled:true/false}`，只控制订阅获取                                               |
| POST               | `/users/:id/status`              | `{enabled:true/false}`                                                               |
| POST               | `/users/:id/rotate-credentials`  | 重新生成 UUID 与协议密码                                                             |
| POST               | `/users/:id/reset-traffic`       | 清零用户当前已用流量                                                                 |
| GET                | `/online`                        | 近 180 秒上报，支持 node_id / user_id 过滤                                           |
| GET                | `/audits`                        | 操作日志，不含密码、密钥与配置正文                                                   |

创建 / 更新节点：

```json
{
  "name": "Node 01",
  "address": "node.example.com",
  "protocol": "vmess",
  "enabled": true,
  "speed_limit": 100,
  "traffic_limit": 0,
  "traffic_rate": 1,
  "allowed_ips": ["203.0.113.10"],
  "settings": {
    "port": 10086,
    "public_port": 0,
    "transport": "ws",
    "security": "tls",
    "server_name": "node.example.com",
    "path": "/ray",
    "service_name": "",
    "method": "",
    "server_key": "",
    "udp": true
  }
}
```

`protocol` 为 vless / vmess / trojan / ss2022。Trojan 强制 TLS；SS2022 强制 tcp + none，method 为 2022-blake3-aes-128-gcm 或 2022-blake3-aes-256-gcm，server_key 留空自动生成匹配长度随机密钥。新增 / 更新返回 `{id}`。详情包含 node、api_key、xrayr_config；列表不返回接入密钥与 SS2022 服务器密钥。

创建 / 更新用户：

```json
{
  "name": "User 01",
  "enabled": true,
  "quota": 10737418240,
  "speed_limit": 20,
  "ip_limit": 2,
  "expires_at": null,
  "node_ids": [1]
}
```

流量单位字节，速度 Mbps，0 表示不限。凭据自动生成，更新用户配置保留原凭据与已用流量。node_ids 是完整的当前分配列表；撤销绑定保留历史关系，允许节点补报最后一批流量。历史用户 / 节点 ID 不重用。

## 官网与门户 API

| 方法与路径                                   | 权限 / 用途                                                                                                      |
| -------------------------------------------- | ---------------------------------------------------------------------------------------------------------------- |
| `GET /api/public/site`                       | 公开站点介绍、公告和注册开关                                                                                     |
| `POST /api/user/register`                    | `{name,email,password,password_confirmation}`；201 注册待开通用户                                                |
| `POST /api/user/login`                       | `{email,password,code?}`；启用 MFA 时校验 code，成功返回 `{role:"user",name,email,csrf_token}` 并设置门户 Cookie |
| `GET /api/user/session`                      | 当前门户身份与 CSRF                                                                                              |
| `GET /api/user/profile`                      | 自己的用户状态、配额、已用流量、限制、有效期、有效节点数与七天原始用量                                           |
| `GET /api/user/nodes`                        | 自己的有效节点摘要，省略服务端密钥                                                                               |
| `GET /api/user/connections`                  | 自己的有效节点客户端出站 / 分享链接                                                                              |
| `GET /api/user/activity`                     | 自己最近 20 条门户操作                                                                                           |
| `GET /api/user/subscription`                 | 自己的订阅与格式兼容范围                                                                                         |
| `POST /api/user/subscription`                | 幂等创建个人订阅                                                                                                 |
| `POST /api/user/subscription/rotate`         | 原子轮换个人订阅令牌与连接凭据                                                                                   |
| `POST /api/user/subscription/status`         | `{enabled}`，切换个人订阅                                                                                        |
| `POST /api/user/password`                    | `{current,password,password_confirmation}`；撤销全部门户会话                                                     |
| `POST /api/user/logout`                      | 撤销当前门户会话                                                                                                 |
| `GET /api/admin/site`、`PUT /api/admin/site` | 管理员读取 / 保存站点公开配置                                                                                    |
| `GET /api/admin/users/:id/account`           | 门户绑定状态；不存在时 `initialized:false`                                                                       |
| `PUT /api/admin/users/:id/account`           | `{email,password,disabled}`；首次密码必填，之后留空保留；保存撤销全部门户会话                                    |
| `GET /api/admin/users/:id/activity`          | 管理员查看该用户的门户活动                                                                                       |

站点 PUT 正文为 `{name,tagline,description,announcement,support_url,registration_enabled}`，支持链接仅允许 HTTPS。用户列表可按名称或登录邮箱搜索，返回 `portal_email/portal_disabled`；不会返回密码哈希或会话版本。

公开认证接口（注册、登录、邮箱验证码、密码找回、Telegram 登录请求）按各自证明与限流规则校验；其余 `/api/user` 接口要求独立的 `panel_user_session` Cookie。写接口要求门户 `X-CSRF-Token`，Origin 校验沿用 `PANEL_PUBLIC_URL`。不能使用管理员 Cookie 或节点密钥认证。注册 / 登录拒绝未知字段，不接受 role、node_ids、quota 或任意目标用户 ID。门户所有数据范围取自服务器会话。网页账户和网络服务权限的区别见[门户说明](portal.md)。

注册每 IP 每小时 6 次；登录每 IP 每分钟 20 次、每规范化邮箱每分钟 10 次；修改密码每用户每分钟 5 次；订阅写操作每用户每分钟 10 次。超限返回 429 与 Retry-After，Redis 故障返回 503，注册关闭返回 403，邮箱冲突返回 409。新注册不会创建管理员，也不会自动授予网络访问权。

## 工单、账户安全与状态

| 接口                                                                                | 用途                                                                        |
| ----------------------------------------------------------------------------------- | --------------------------------------------------------------------------- |
| `GET/POST /api/user/tickets`                                                        | 自己的工单列表 / 创建，创建字段 `subject/category/body/request_id`          |
| `GET /api/user/tickets/:id`                                                         | 工单详情及最新 50 条回复，`before_id` 加载更早回复                          |
| `POST /api/user/tickets/:id/:action`                                                | `reply/close/reopen`，回复使用 `body/request_id`，其他操作提交 `{}`         |
| `GET /api/admin/support/tickets`                                                    | 后台工单，支持状态与 `user_id` 筛选                                         |
| `GET /api/admin/support/tickets/:id`，`POST /api/admin/support/tickets/:id/:action` | 后台详情及回复 / 状态操作                                                   |
| `GET /api/public/help[/:id]`                                                        | 公开已发布教程，列表支持 `client_key/platform/q`                            |
| `GET/POST /api/admin/help`，`PUT /api/admin/help/:id`                               | 后台教程管理                                                                |
| `GET /api/public/clients`                                                           | 启用的客户端目录                                                            |
| `GET/POST /api/admin/client-guides`，`PUT /api/admin/client-guides/:id`             | 客户端目录与 HTTPS 下载地址                                                 |
| `GET/POST /api/admin/maintenance`，`PUT /api/admin/maintenance/:id`                 | 全站或节点维护公告                                                          |
| `PUT /api/user/profile`                                                             | 仅修改 `name`                                                               |
| `GET /api/user/security`                                                            | TOTP 启用状态、剩余恢复码数量                                               |
| `POST /api/user/security/setup`                                                     | 当前 `password` 验证后生成暂存密钥与二维码                                  |
| `POST /api/user/security/:action`                                                   | `enable/disable/recovery`，字段 `password/code`；恢复码明文仅成功操作时返回 |
| `GET /api/user/sessions`                                                            | 本账户有效登录会话                                                          |
| `POST /api/user/sessions/revoke`                                                    | `id` 为会话编号或 `others`                                                  |
| `POST /api/admin/users/:id/mfa/reset`                                               | 管理员核对重置，必须填写 `note`                                             |
| `GET /api/user/status`                                                              | 本账户节点状态、维护公告、近期在线 IP                                       |
| `GET /api/user/usage`                                                               | `from/to`（UTC YYYY-MM-DD）、可选 `node_id`，单次最多 93 天                 |
| `GET /api/user/subscription/qr`                                                     | 订阅 PNG，`format`、`info=0/1`                                              |
| `GET /api/user/connections/:id/qr`                                                  | 本账户有效单节点分享 PNG                                                    |

`POST /api/user/login` 在密码正确但缺少已启用的第二因素时返回 `{mfa_required:true}`，不会授予 Cookie；继续提交原邮箱 / 密码和 `code` 完成登录。所有用户资源以服务端身份为准，写接口保留 Origin、角色及 CSRF 校验。详见 [用户支持、安全与接入](user-services.md)。

## 通知与 Telegram

用户认证接口：`GET /api/user/notifications`（分页，含 `unread`）、`POST /api/user/notifications/read`（`id=0` 标记本人全部未读）、`GET/PUT /api/user/notification-preferences`、`GET /api/user/telegram`、`POST /api/user/telegram/bind|unbind`（当前密码及可选 MFA 码）。偏好字段与规则见 [通知与 Telegram](notifications-telegram.md)。全部写入遵循用户 Cookie、Origin 和 CSRF 校验。

后台接口位于 `/api/admin/messaging`：`GET /` 状态、`POST /telegram/check|register|delete`、`GET/POST /groups`、`PUT /groups/:id`（包含当前 `version`）、`POST /groups/:id/check`、`GET /moderation`、`GET /deliveries`（分页 / 状态筛选）、`POST /deliveries/:id/retry`、`GET/POST /broadcasts`。公告提交 `title`、`body`、`audience=users|groups|all`、`node_id`（0 全部用户）、`group_ids`（内部群 ID 数组）、幂等 `request_id`。

`POST /api/telegram/webhook` 仅接受启动配置的 `X-Telegram-Bot-Api-Secret-Token`；不使用管理员或用户 Cookie。更新类型容许 Telegram 新增字段，更新 ID 在 SQL 中去重，成功持久化后返回 200。

### Telegram 网站登录

`GET /api/public/capabilities` 返回 `telegram_login_enabled`，表示机器人可用；用户是否授权以绑定记录的 `login_enabled` 为准，默认 false。

| 接口                                     | 身份与参数                                                                                                                   |
| ---------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------- |
| `POST /api/user/telegram/login`          | 用户会话、Origin、CSRF；`{enabled,password,code}`，code 为已开启的 TOTP / 恢复码                                             |
| `POST /api/user/telegram-login/start`    | 匿名、Origin；创建 5 分钟请求，返回 `status,verification_code,expires_at,bot_url` 并设置 HttpOnly 浏览器证明 Cookie          |
| `GET /api/user/telegram-login/status`    | 仅浏览器证明 Cookie；返回状态、有效期、是否需要 MFA；批准后包含账户名和掩码邮箱                                              |
| `POST /api/user/telegram-login/cancel`   | 浏览器证明 Cookie、Origin；取消并删除证明 Cookie                                                                             |
| `POST /api/user/telegram-login/complete` | 浏览器证明 Cookie、Origin；`{confirm:true,code}`，缺 MFA 时返回 `{mfa_required:true}`，成功返回普通用户登录响应和用户 Cookie |

证明 Cookie `panel_telegram_login` 的 Path 为 `/api/user/telegram-login`，SameSite=Strict，服务器仅保存摘要。状态为 `pending/confirming/approved/cancelled/expired/used`，轮询不创建会话。Telegram 确认只接受已绑定并授权账户的私聊真实发送者，通过 Webhook 校验、更新去重、限流及版本复查；成功请求只可使用一次。登录会话及历史包含 `auth_method=password|telegram`。完整边界见 [Telegram 登录](telegram-login.md)。

## 套餐与订单

金额均为人民币分，必须为整数；价格、优惠和权益由服务器计算。用户接口从门户会话确定归属，不能指定其他用户。所有写接口使用对应会话的 CSRF / Origin 校验。

| 方法与地址                           | 功能                                                                                               |
| ------------------------------------ | -------------------------------------------------------------------------------------------------- |
| `GET /api/public/products`           | 公开的已上架商品与价格，不返回节点分配                                                             |
| `GET /api/user/products`             | 可购买商品                                                                                         |
| `GET /api/user/billing`              | 本人余额、服务、待生效数量、余额流水与周期记录                                                     |
| `GET /api/user/orders`               | 本人订单，支持 `page`、`page_size`、`status`                                                       |
| `POST /api/user/orders`              | 下单：`kind=product` + `price_id` + 可选 `coupon`，或 `kind=topup` + `amount`；必须带 `request_id` |
| `POST /api/user/orders/:id/pay`      | 用余额支付商品订单；重复支付幂等                                                                   |
| `POST /api/user/orders/:id/cancel`   | 取消本人的未付订单                                                                                 |
| `POST /api/user/orders/:id/activate` | 立即切换到本人待生效套餐；要求 `{"confirm":true}`                                                  |
| `GET/POST /api/admin/products`       | 商品列表 / 新建商品                                                                                |
| `PUT /api/admin/products/:id`        | 修改商品与价格选项                                                                                 |
| `GET/POST /api/admin/coupons`        | 优惠码分页列表 / 新建                                                                              |
| `PUT /api/admin/coupons/:id`         | 修改优惠码，保留已使用次数                                                                         |
| `GET /api/admin/orders`              | 全部订单，可筛选 `user_id`、`status`，支持分页                                                     |
| `POST /api/admin/orders/:id/pay`     | 人工确认实际收款，要求 `note`；商品开通或充值入账                                                  |
| `POST /api/admin/orders/:id/cancel`  | 取消未付订单                                                                                       |
| `POST /api/admin/orders/:id/refund`  | 将待生效套餐退到账户余额                                                                           |
| `GET /api/admin/users/:id/billing`   | 用户业务账户与流水                                                                                 |
| `POST /api/admin/users/:id/wallet`   | 管理员余额调整：`amount`、`note`、`request_id`                                                     |

商品 `kind` 为 `plan` / `time` / `traffic`，价格选项为 `label`、`amount`、`months` 或 `days`，流量包二者均为 0。权益包括 `quota`（字节）、`node_ids`、`speed_limit`、`ip_limit`、`reset_unit`（`none` / `month` / `day`）和 `reset_every`。可配置 `target_product_id`、`stock`、`per_user_limit`、`new_user_only` 与 `sort_order`。

优惠码 `kind=percent` 时 `value=10` 表示减免 10%；`kind=fixed` 时单位为分。可指定 `product_id`、`min_amount`、`max_uses`、`per_user_limit` 与 `expires_at`。

业务条件冲突返回 409，字段格式错误返回 400；账户会话失效返回 401，其他用户的订单返回 404。相同用户和 `request_id` 的下单内容必须一致，否则拒绝；余额调整重试也必须保持金额和说明一致。详见[业务规则](commerce.md)。

## 邮件验证与支付

- `GET /api/public/capabilities`：邮件和网关可用性，不包含凭据。
- `POST /api/user/email-code`：公开请求注册 / 找回验证码，字段 `purpose` (`register/reset`)、`email`。统一返回 `challenge_id`、`expires_in`。
- `POST /api/user/register`：启用 SMTP 时额外必填 `challenge_id`、`code`。
- `POST /api/user/reset-password`：`challenge_id`、`code`、`password`、`password_confirmation`。成功撤销全部旧会话。
- `POST /api/user/email/code`：已登录请求验证 / 换邮箱验证码，字段 `purpose` (`verify/change`)、`email`，换邮箱额外需要当前 `password`。
- `POST /api/user/email/confirm`：`challenge_id`、`code`，换邮箱附当前 `password`；换邮箱后需重新登录。
- `POST /api/user/orders/:id/checkout`：`provider` (`alipay/cryptomus`)，创建或恢复同订单同网关的支付单。
- `GET /api/user/orders/:id/payments`：自己的订单与支付单。
- `POST /api/user/orders/:id/query-payment`：`payment_id`，主动查单。
- `GET /api/user/payments/:id/qr`：自己的支付宝 PNG 二维码。
- `POST /api/payment/:provider/notify`：网关原始签名回调，不使用浏览器 Cookie / CSRF，验签后主动查单。
- `GET /api/admin/payments`：分页交易记录，可筛选 `status/provider/user_id/order_id`。
- `POST /api/admin/payments/:id/query`：管理员查单补单，返回最近核对事件。
- `GET /api/admin/capabilities`：管理员查看已配置能力。

除公开认证流程（验证码、密码找回、Telegram 登录）和网关回调，写接口保留对应角色会话、Origin 和 CSRF 校验；Telegram 登录使用下述浏览器证明及 Origin 校验。金额使用 CNY 分整数，网关传输十进制字符串。详见 [邮件与支付](payments.md)。

## 充值码与礼品余额

| 接口                                            | 作用                                           |
| ----------------------------------------------- | ---------------------------------------------- |
| `GET /api/admin/gift-card-batches`              | 批次分页，可用 `q` 查询说明或请求编号          |
| `POST /api/admin/gift-card-batches`             | 批量生成充值码，完整码仅此响应提供             |
| `POST /api/admin/gift-card-batches/:id/disable` | 停用整批尚未兑换的码                           |
| `GET /api/admin/gift-cards`                     | 卡密分页，支持 `batch_id`、`user_id`、`status` |
| `POST /api/admin/gift-cards/:id/disable`        | 停用单张未兑换码                               |
| `POST /api/user/gift-cards/redeem`              | 兑换完整码到当前账户余额                       |
| `GET /api/user/gift-cards`                      | 当前用户的兑换历史，分页参数同其他列表         |

生成请求包含 `request_id`（8–64 位字母、数字、下划线或横线）、`amount`（分，正整数）、`count`（1–1000）、可选 `expires_at`（RFC3339 / null）和 `note`（最多 500 字节）。单批总面额不能超过 `MaxMoney`。成功返回 201：`{batch,codes,replay:false}`。相同请求重试返回同批元数据及 `codes:[],replay:true`；同编号不同参数拒绝。完整码不持久化，响应丢失后的处理见 [充值码说明](gift-cards.md)。

停用请求包含 `confirm:true` 及必填说明 `note`。重复停用幂等；不能通过停用已兑换码扣回余额。列表只返回掩码 `code_hint`，不返回完整码或摘要；状态为 `active`、`redeemed`、`expired`、`disabled`，过期状态在读取时计算。

兑换请求为 `{code:"RC-…"}`，不接受客户端提供金额或用户 ID。返回 `{id,code_hint,amount,redeemed_at,balance,already_redeemed}`，`balance` 为该事务内可用余额。同一用户重试自己的成功码返回 `already_redeemed:true`，不重复入账；其他不可用情况统一返回 409。受用户会话、CSRF、账户 / IP 限流约束，触限返回 429。

财务响应 `totals` / `days` 包含 `gift_redemptions`（分），CSV 末尾追加充值码兑换列，定期报告同步列出；该项不计入现金收款或商品销售。

## 管理员安全与运营

- `GET /api/admin/security`、`POST /security/setup`、`POST /security/enable|disable|recovery`：当前密码和 TOTP / 恢复码。管理员登录可返回 `mfa_required`，再次提交密码及 `code` 后才创建会话。
- `POST /api/user/orders/:id/checkout` 使用 `use_wallet`，确定该订单是否使用余额预付；响应订单包含 `checkout_mode`、`wallet_reserved`、`wallet_paid`，付款单包含 `wallet_amount`。网关 `amount` 是实际剩余应付金额，订单 `amount` 仍是完整成交价。
- `POST /api/admin/payments/:id/fulfill`：`confirm=true` 和核对说明 `note`，重新向原网关查单后重试原权益交付，不新建收款。
- 节点写入支持 `traffic_reset_day=0..31`；节点读取包含 `next_traffic_reset_at`、`last_traffic_reset_at`、`traffic_cycle_started_at`。`GET /api/admin/nodes/:id/traffic-cycles` 分页读取归档。
- `GET /api/admin/finance?from=YYYY-MM-DD&to=YYYY-MM-DD` 与 `/finance/export`：UTC 1–366 天，后者下载 CSV；响应今日、本月及累计概览按查询时日期计算。
- `GET/PUT /api/admin/operations/settings`：运营设置需包含当前 `version`；读取同时提供运营收件邮箱和渠道可用状态。`GET /api/admin/operations/events` 分页读取节点告警与财务报告事件。
- `GET/PUT /api/admin/registration-policy`：`captcha_enabled`、`domain_mode=off|allow|deny`、`domains` 和当前 `version`。公开 capabilities 返回 `captcha.enabled/available/site_key`，不提供 Secret。
- 注册及公开注册发码请求可携带 `captcha_token`；启用策略时服务端强制检查。邮件验证码证明记录注册策略版本，完成注册时原子消费，不重复使用 Turnstile token。

使用步骤、资金和报告口径见 [运营与安全](operations.md)。

## 用户日志、日报与时段倍率

| 接口                                            | 说明                                                                                        |
| ----------------------------------------------- | ------------------------------------------------------------------------------------------- |
| `GET /api/user/audit/rules`                     | 本人已分配节点适用的当前规则，分页                                                          |
| `GET /api/user/audit/logs`                      | 本人命中，支持 `from/to=YYYY-MM-DD`，action 为 `log` 或 `block`                             |
| `GET /api/user/subscription/history`            | 本人持久化订阅历史，支持 `from/to`、HTTP `status`、分页                                     |
| `GET /api/admin/users/:id/subscription/history` | 管理员查询指定账户订阅历史                                                                  |
| `GET/PUT /api/admin/activity/settings`          | `subscription_retention_days=7..730`、`daily_report_hour_utc=0..23`；写入需带当前 `version` |
| `GET/PUT /api/admin/nodes/:id/billing-policy`   | 当前计费策略及每周阶梯曲线；写入需带当前策略 `id`                                           |
| `GET /api/admin/nodes/:id/billing-history`      | 该节点历史策略版本，分页                                                                    |
| `GET /api/user/nodes/:id/billing-policy`        | 仅可读取本人当前分配节点的策略                                                              |

`notification-preferences.daily_usage` 控制自动日报，默认 false；保存偏好沿用会话版本、CSRF 及渠道授权。`/api/user/usage` 的 `daily` 包含 `billed_upload`、`billed_download`、`billing_complete`，顶层区间计费汇总为 `period_billed_upload` / `period_billed_download`；顶层 `billed_upload` / `billed_download` 表示账户当前周期计数。

计费策略写入：`{id,base_rate_millis,timezone,periods:[{days:[0..6],start_minute,end_minute,rate_millis}]}`。星期 0 为周日，分钟范围 0–1440，开始小于结束，结束时刻不包含；每段至少一个星期，同星期不能重叠，最多 64 段。倍率为 1–100000 的整数千分比。生效时间由服务器在锁内确定，不能通过接口回写历史版本。

策略读取返回 `{policy,current_rate_millis,curve:[{weekday,segments:[{start_minute,end_minute,rate_millis}]}]}`。策略改变不重算已确认回执；历史和日志均不包含连接凭据，详见[用户日志与时段倍率](user-activity.md)。

## 客户端订阅 API

`GET /sub/:token` 或 `/auto` 按 User-Agent 识别；固定后缀支持 SSPanel 的 json、clash、singbox、v2rayjson、sip008、sip002、ss、v2ray、trojan，以及 mihomo、base64、links、xray。`sing-box` 为 singbox 别名；无固定后缀时可用 format query 指定。支持 HEAD。

`info=0` 去除列表中的流量与到期条目，默认 1；`strict=1` 在存在客户端不支持的节点时返回 422，默认筛选并报告计数。格式和协议范围见[客户端订阅](subscriptions.md)。通过独立令牌授权，不使用管理员 Cookie、CSRF 或节点 ApiKey。

响应带 Subscription-Userinfo、Profile-Update-Interval、Profile-Title、Profile-Web-Page-Url、ETag 与私有缓存策略。用量为字节，expire 为 Unix 时间戳，0 表示无到期；total=0 不限量。X-Subscription-Node-Count、X-Subscription-Skipped-Nodes、X-Subscription-Info-Nodes 报告节点与筛选结果。自动识别设置 Vary: User-Agent，304 之前仍检查当前授权。

未知 / 禁用令牌返回 404，用户停用 / 到期 / 超额 / 删除返回 403，格式或选项无效 400，严格模式不兼容 422，限流 429，Redis 故障 503。节点 / 用户列表与客户端导出的 access_state 为 available、disabled、expired、quota_exhausted、deleted，节点没有 expired。

管理读取返回 initialized、enabled、access_state、eligible_nodes、urls、formats、info_names、recent_requests，初始化后含 updated_at。formats 为 `{id,name,description,compatible_nodes,excluded_nodes:[{node_id,name,reason}]}`；recent_requests 返回 MySQL 中最近 10 条访问记录，包含规范化的 client 类型；没有记录时返回空数组。记录不可读时 logs_unavailable=true，不返回其他来源的历史。兼容字段 unsupported_links 继续返回通用链接的筛选原因。

GET 不创建令牌，POST 创建幂等，rotate / status 要求先创建。rotate 同时修改令牌与连接凭据，失败整体回滚；status 不修改连接凭据。XrayR 在成功同步后拒绝旧凭据并取消其活动策略连接。

## SSPanel master 兼容 WebAPI

每个节点有独立 64 字符 ApiKey，以 query `key` 传入，与 SSPanel 的全局 muKey 在格式上兼容，权限范围仅限自己的节点。

| 方法 | 路径                        | 参数 / 数据                                                      |
| ---- | --------------------------- | ---------------------------------------------------------------- |
| GET  | `/mod_mu/nodes/:id/info`    | key；返回 sort、server、node_speedlimit、custom_config           |
| GET  | `/mod_mu/users`             | key、node_id；有效且已分配用户数组                               |
| GET  | `/mod_mu/func/detect_rules` | key；按节点下发启用规则，扩展客户端携带 node_id、audit_version=1 |
| POST | `/mod_mu/users/traffic`     | key、node_id；`{"data":[{"user_id":1,"u":100,"d":200}]}`         |
| POST | `/mod_mu/users/aliveip`     | key、node_id；`{"data":[{"user_id":1,"ip":"203.0.113.20"}]}`     |
| POST | `/mod_mu/users/detectlog`   | key、node_id；保存规则命中，扩展事件支持去重                     |

正常响应 `{ret:1,data:...}`。配置、用户、规则接口带 ETag，If-None-Match 命中返回 304。空用户列表返回 `[]`，避免保留已撤销用户。

sort=11 VMess、14 Trojan、1 SS2022。节点下发 `offset_port_node` / `offset_port_user`，以及网络、安全和对应传输选项。用户下发 id、uuid 或 passwd、node_speedlimit、node_iplimit。SS2022 passwd 按 SSPanel master 的 SHA3-256 十六进制字符串前缀派生，再做 Base64；服务器密钥与用户密钥分别维护。

节点暂停以 HTTP 200 + ret=0 返回 `Node is not enabled.` / `Node out of bandwidth.` / `Node not found.`，与当前 XrayR 的暂停恢复识别一致。鉴权失败 401，越权 node_id 为 403。暂停或软删除后仍接受已绑定用户的最终流量上报。

流量每批最多 5000 行，每方向累计最多 1 TiB；同用户重复行先合并，再在同一事务中锁节点、按用户 ID 顺序锁用户，更新原始计量、倍率计费与日统计。无效行或未分配用户导致整批回滚。legacy 请求没有批次标识，不保证网络重试幂等。

在线 IP 转为规范形式（IPv4-mapped IPv6 合并），不接受 zone ID，仅接受该节点历史分配过的用户，保留 180 秒。该数据只作近期展示，实际来源 IP 限制由 XrayR 在连接时执行。

## VLESS / REALITY 自定义扩展

VLESS 在兼容 WebAPI 中仍使用 sort=11，并设置 `enable_vless: true`；SSPanel 官方 master 不提供独立的 VLESS sort。Panel Admin 以独立节点协议 `vless` 保存和导出，不能依靠 `type` 字段识别协议。

管理 API 的 VLESS settings 示例：

```json
{
  "port": 443,
  "public_port": 0,
  "transport": "tcp",
  "security": "reality",
  "server_name": "target.example.com",
  "flow": "xtls-rprx-vision",
  "vless_encryption": false,
  "reality": {
    "target": "target.example.com:443",
    "server_names": ["target.example.com"],
    "private_key": "",
    "short_ids": [],
    "fingerprint": "chrome"
  }
}
```

REALITY 空私钥自动生成 X25519 密钥，公钥重新派生；空 Short ID 列表生成 8 字节随机 ID。允许 1–16 个 SNI / Short ID；Short ID 为偶数长度 2–16 位十六进制。SNI 不使用 IP 或通配符，客户端使用 `server_name`（省略则取允许列表第一项）。目标仅接受域名 / IP 与 TCP 端口，IPv6 用方括号。指纹支持 chrome、firefox、safari、edge、ios。`public_key` 为派生输出，传入时也会按私钥重新计算。

| 管理 settings                                           | 节点 custom_config                                         | 客户端配置                               |
| ------------------------------------------------------- | ---------------------------------------------------------- | ---------------------------------------- |
| protocol=vless                                          | enable_vless=true，sort=11                                 | protocol=vless、用户 UUID                |
| flow                                                    | flow                                                       | users[].flow                             |
| reality.target / server_names / private_key / short_ids | reality-opts.dest / server_names / private_key / short_ids | SNI、公钥、首个 Short ID、指纹；不含私钥 |
| xhttp_mode（默认 auto）                                 | xhttp-opts.mode                                            | xhttpSettings.mode                       |
| path / server_name                                      | path / host                                                | 对应传输的 path / host                   |
| vless_encryption=true、vless_private_key                | vless_decryption                                           | users[].encryption，仅含派生公钥         |

`transport` 支持 tcp / raw、ws、grpc、httpupgrade、xhttp / splithttp，别名保存时规范为 tcp / xhttp。XHTTP 模式为 auto / packet-up / stream-up / stream-one。REALITY 仅支持 tcp / grpc / xhttp；普通 Vision 仅支持 TCP + TLS/REALITY，VLESS Encryption 可让 Vision 用于其他传输。

VLESS Encryption 的 `vless_private_key` 是 Base64URL 的 64 字节 ML-KEM-768 seed，留空生成随机值。节点收到 `mlkem768x25519plus.native.0s.<seed>`，客户端收到 `mlkem768x25519plus.native.1rtt.<public-key>`。密钥的本地导入与自动派生保证两端匹配，不接受任意未验证的加密字符串或 Xray JSON。列表省略该 seed；节点详情只向已认证管理员返回完整配置。

客户端出站使用 `packetEncoding: xudp`。设置 `allow_udp443: true` 时，Vision 客户端 Flow 为 `xtls-rprx-vision-udp443`；节点仍使用 `xtls-rprx-vision`，该选项不改变服务器准入协议。

更改密钥会改变配置 ETag，XrayR 在下一轮同步重建相应入站；用户 UUID 轮换也会更新用户 ETag。旧客户端需要重新导出配置。VLESS Encryption 与后端 fallback 不能同时启用。

## 托管证书扩展 v1

管理接口：`GET /certificates` 返回最多 500 张证书元数据与节点应用状态；`POST /certificates` 创建；`PUT /certificates/:id` 更新名称 / 凭据或上传新版本；`DELETE /certificates/:id` 删除未绑定证书；`POST /certificates/:id/check` 安排 DNS 证书续期检查（202）。这些接口均使用管理 Cookie / CSRF。

DNS 创建输入：

```json
{
  "name": "Node TLS",
  "source": "dns",
  "domains": ["node.example.com"],
  "provider": "cloudflare",
  "email": "admin@example.com",
  "staging": false,
  "credentials": { "api_token": "..." }
}
```

上传输入使用 `source: "upload"`、`domains`、`fullchain`、`private_key`，不填写 provider。更新时域名、来源、服务商、邮箱和 CA 环境保持原值；留空凭据保留原凭据，上传的两个 PEM 都留空时保留原证书。列表永不返回 DNS 凭据、ACME 账户或私钥。来源和操作说明见[证书管理](certificates.md)。

节点管理输入可选 `certificate_id`，省略 / 0 表示使用本地证书，PUT 时应带回当前绑定以保留。仅普通 TLS 允许绑定，域名需覆盖 settings.server_name（缺省时为 address）。节点详情与列表返回 certificate_id、certificate_status；status 包含实际 applied_revision、fingerprint、status、reported_at。更改或删除绑定会重置状态。

已绑定节点的 `/mod_mu/nodes/:id/info` 在 **data** 中包含：

```json
{
  "extensions": {
    "xrayr": {
      "version": 1,
      "certificate": {
        "source": "panel",
        "id": 1,
        "revision": 2,
        "server_name": "node.example.com"
      }
    }
  }
}
```

revision=0 表示首次等待签发。未绑定时不输出此扩展；证书版本变化更新节点 ETag，状态上报不会改变 ETag。未知扩展版本不能默默降级使用其他私钥。

节点证书接口：

| 方法 | 路径                              | 内容                                                                                           |
| ---- | --------------------------------- | ---------------------------------------------------------------------------------------------- |
| GET  | `/api/node/v1/certificate`        | 返回自身绑定证书 `{id,revision,fingerprint,not_after,fullchain,private_key}`；无可用版本为 409 |
| POST | `/api/node/v1/certificate/status` | `{id,revision,fingerprint,status}`；status 为 applied / waiting / failed，成功 `{ok:true}`     |

独立接口使用 `Authorization: Bearer <该节点 ApiKey>`，不接收 query 密钥或任意证书 ID；同时检查节点来源白名单及启用状态。生产必须 HTTPS，只有 loopback HTTP 开发访问或明确受信 HTTPS 终止代理可例外。响应 `Cache-Control: no-store`，证书私钥仅在这一受限下载接口返回。指纹是叶子证书 DER 的 SHA-256 小写十六进制；not_after 为 RFC3339 UTC。

applied 必须匹配该证书的真实历史版本与指纹，实际应用版本不能倒退；waiting / failed 不清除已成功版本。绑定变更后旧证书 ACK 无法更改新绑定。XrayR 安装完成才上报 applied，上传成功或下载成功本身均不代表应用成功。

访问规则管理、测试、命中查询与清理，以及扩展事件字段见[访问审计](detection.md)。流量限制仍为最多 5000 行、每方向累计 1 TiB；当前 XrayR 每批最多 500 行并按字节上限拆分，逐批确认。`/mod_mu/users/traffic` 不保证重试幂等，XrayR 使用已协商的可靠计量扩展。

## 可靠计量与运行状态扩展

节点响应 `extensions.xrayr` 声明 `traffic_version: 1`、`traffic_time_version: 1`、`status_version: 1` 和 `config_revision`。时间能力只在已声明的面板使用；配置修订值为面板生成的规范配置摘要，不包含运行状态和接口访问时间。面板未声明能力时，后端不发送对应扩展字段。

以下接口复用证书接口的 HTTPS、Bearer 节点密钥和来源白名单校验；生产不允许明文 HTTP，节点身份从密钥确定：

| 方法 | 路径                   | 正文 / 返回                                                                |
| ---- | ---------------------- | -------------------------------------------------------------------------- |
| POST | `/api/node/v1/traffic` | `{batch_id,data:[{user_id,u,d}],collected_at?}`；返回 `{ok:true,batch_id}` |
| POST | `/api/node/v1/status`  | 运行状态；返回 `{ok:true}`                                                 |

扩展流量接口每批最多 500 行、每方向最多 1 TiB。`batch_id` 为固定的 UUID 字符串，相同节点与 ID 的重复请求仅确认已有结果；改变正文返回 409。入账、计费余数和回执在同一事务中更新。旧 `/mod_mu/users/traffic` 仍无幂等保证，但同样使用累计计费余数。

`collected_at` 为持久化批次封存时刻的 Unix 秒，存在时参与回执摘要，并决定历史倍率与 UTC 日统计；不得早于 2000 年或超前服务器超过 5 分钟。省略时使用不含采集时间的请求摘要，按首次接收时间计费。节点不得为已经落盘 / 上报的旧批次补加或修改时间。

状态字段为 `observed_at/state/listener_ready/applied_config_revision/applied_rules_revision/rules_disabled/xrayr_version/core_version/report_interval/pending_batches/pending_bytes/unsaved_bytes/oldest_pending_at/storage_bytes/last_error/traffic_error/storage_error`。`observed_at` 为 Unix 秒，`oldest_pending_at` 为可空 RFC3339 时间。错误字段使用受控分类，不接收任意错误正文；`report_interval` 为 1–86400 秒。状态记录的节点 ID 与接收时间由服务器设置，节点传入的身份字段不能改变归属。

管理员节点列表批量读取 `runtime/runtime_fresh/audit_runtime/listening`，不计算目标摘要。展开运行详情时调用 `GET /api/admin/nodes/:id/runtime`，返回相同节点视图并补充 `desired_config_revision/desired_users_revision/desired_rules_revision`；配置详情接口 `/nodes/:id` 也保留这些摘要。在线状态依据新鲜的监听上报，接口拉取时间单独保留。计量、备份、容量与故障语义见[可靠性说明](reliability.md)。

## 用户状态与在线统计扩展

`extensions.xrayr.users_status_version=1` 协商用户权限回执。状态正文包含 `users_status_version`、`applied_users_revision`（64 位十六进制用户 ETag，去除双引号）和 `users_error`（空、`users_fetch_failed` 或 `users_apply_failed`）。未声明能力时不发送这些字段。节点成功更新用户认证、限流和撤权栅栏后才更新已应用摘要；返回 304 会保留已应用状态。

节点的 `listening` 仅表示新鲜状态中的监听已启动；`online` 还要求节点业务准入可用。概览 `listening_nodes` / `online_nodes` 分别采用这两个定义，后者检查节点启用与流量配额；`enabled_users` 采用与准入相同的到期、配额和启用规则。

## 审计持久化与保留扩展

`extensions.xrayr.audit_status_version=1` 声明审计状态扩展。节点状态正文包含同名版本字段，以及 `audit_pending_events/audit_pending_hits/audit_storage_bytes/audit_buffered_events/audit_buffered_hits/audit_dropped_total/audit_oldest_pending_at/audit_last_success_at/audit_last_error/audit_storage_error`。未协商该能力时不发送这些字段。

`GET /api/admin/detection/status?node_id=...` 返回节点状态 `items`，附节点名称及 `fresh` 标记；节点详情另有 `audit_runtime/audit_runtime_fresh`。`GET/PUT /api/admin/detection/retention` 配置自动清理，详细字段与范围见[访问审计](detection.md)。自动任务由 `serve` 内置 worker 执行，默认关闭。

命中上报使用稳定事件 ID 和独立 `detection_receipts` 回执。入库批量查询引用数据，单批 200 条；相同 ID 的不同内容返回 409，无效引用返回 400，存储故障返回 503。手动或自动清理会为旧日志补建回执，回执不随命中日志过期。

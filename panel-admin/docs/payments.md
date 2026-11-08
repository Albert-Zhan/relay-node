# 邮件与在线支付

[部署](deployment.md) · [套餐业务](commerce.md) · [用户门户](portal.md)

支持支付宝当面付、Cryptomus 和 SMTP 邮件验证。商户凭据通过服务配置注入；后台 **业务管理 → 支付网关** 查看可用方式、交易记录与查单结果，接口不返回密钥。未配置的能力不会出现在可用支付方式中。

## 配置

环境变量与 `.env` 使用下表名称；YAML 使用去掉 `PANEL_` 的小写字段。例如 `smtp_address`、`alipay_private_key`。PEM 私钥可在 YAML 中使用 `|` 多行文本，在 `.env` 双引号内使用 `\n`。修改后重启服务；Compose 已透传这些变量。

| 配置                                          | 用途                                                             |
| --------------------------------------------- | ---------------------------------------------------------------- |
| `PANEL_SMTP_ADDRESS`                          | 邮件服务器 `host:port`，例如 `smtp.example.com:587`              |
| `PANEL_SMTP_USERNAME` / `PANEL_SMTP_PASSWORD` | SMTP 登录凭据                                                    |
| `PANEL_SMTP_FROM`                             | 发件邮箱，可含显示名称                                           |
| `PANEL_SMTP_TLS`                              | `starttls`（默认）或 `tls`（隐式 TLS，通常 465），不允许明文降级 |
| `PANEL_ALIPAY_APP_ID`                         | 已开通当面付的支付宝应用 ID                                      |
| `PANEL_ALIPAY_PRIVATE_KEY`                    | 应用 RSA2 私钥，PKCS#8 / PKCS#1 PEM 或 Base64 内容               |
| `PANEL_ALIPAY_PUBLIC_KEY`                     | 支付宝 RSA2 公钥，PKIX PEM 或 Base64 内容                        |
| `PANEL_ALIPAY_SELLER_ID`                      | 收款支付宝商户 PID，回调核对商户                                 |
| `PANEL_CRYPTOMUS_MERCHANT`                    | Cryptomus 商户 UUID                                              |
| `PANEL_CRYPTOMUS_KEY`                         | 商户 **Payment API key**，不是 Payout key                        |

支付宝四项必须一起配置，使用 RSA2 公钥模式，不使用证书模式。Cryptomus 两项必须一起配置。SMTP 启用后，新注册必须填写邮件验证码；已有账户仍可登录，在账户安全中补充验证。未配置 SMTP 时，找回页面提示联系管理员。

服务须能访问 SMTP、`https://openapi.alipay.com` 和 `https://api.cryptomus.com`；用户浏览器需要访问付款页面。生产 `PANEL_PUBLIC_URL` 配置为外部可达 HTTPS origin，反代须原样转发以下地址的请求体，关闭缓存与额外登录验证：

- 支付宝：`https://你的域名/api/payment/alipay/notify`
- Cryptomus：`https://你的域名/api/payment/cryptomus/notify`

应用会在每次预下单时传递回调地址。Cryptomus 的返回地址为 `/user#/orders`。返回页面、客户端提交的“已支付”参数和截图都不会触发开通。

## 付款与核对

订单金额冻结为 CNY 分整数，网关使用精确十进制字符串。Cryptomus 以 CNY 标价，用户在网关选择实际支付币种，兑换由网关完成；`accuracy_payment_percent=0`、费用由商户承担。支付宝生成本地二维码，Cryptomus 使用其托管付款页；不会把付款链接发送给第三方二维码服务。

同一订单同一网关只有一个付款单，超时重试沿用商户流水号，不创建重复付款单。付款单本地有效期 30 分钟；到期后取消旧订单再下新单。用户可主动查单，页面在可见状态下自动刷新；后台每 15 秒扫描小批待核对单，每单至少间隔 2 分钟，自动核对创建后 7 天内的未结单。超过此范围仍可在后台人工触发查单。

回调先验证签名及商户，再通过商户凭据主动查询网关；查单结果必须匹配付款单号、币种、金额及已绑定交易号。支付宝只接受 `TRADE_SUCCESS / TRADE_FINISHED`，Cryptomus 只接受已终结的 `paid / paid_over`。少付 `wrong_amount`、锁定或退款状态不会直接发放权益。

到账凭据、付款单、余额流水和订单权益在同一数据库事务中提交。重复 / 并发通知不能重复增加余额、消费库存或发放套餐。查单网络失败保留原订单，稍后重试。管理员仍可使用人工收款，但应避免在网关状态未确认时重复入账。

## 异常款项

**待核对** 保留商户交易号和原因，不自动退款或擅自再给一次余额，包括：

- 已取消、超时、售罄、附加包不再适用等订单后续到账；
- 已用余额、人工或另一网关支付后再次收到网关款项；
- 订单号、金额、币种或交易号不一致；
- 少付、风控、支付后退款或关闭等状态。

先在 **支付网关** 查单并与网关后台核对。对于已确认网关到账、仍可履约的待支付订单，在 **支付网关** 使用“重试交付”核对原收款；不要把原网关收款再次记为人工收款。取消订单或重复付款应在网关侧办理退款或通过现有余额调整并填写明确凭据。系统不调用自动退款接口。已交付权益不会因退款回调自动删除，需管理员核对后处理。Cryptomus 超付按本地订单金额交付，超付差额在网关侧核对处理，不按未知汇率自动入账。

## 邮箱安全

验证码为 8 位随机数字、10 分钟有效、最多尝试 5 次，数据库只存以主密钥作 HMAC 的摘要。验证码绑定用途、邮箱、账户及会话版本；消费与账户修改在同一事务中，不能重复使用或跨用途使用。请求按 IP、邮箱限流，每个邮箱 60 秒内只能请求一次，每小时最多 5 次。

换邮箱需要当前密码和新邮箱验证码；换邮箱及找回密码撤销全部旧会话。管理员修改邮箱清除验证标记。找回 / 注册发码统一返回受理提示，避免直接暴露账户是否存在。SMTP 失败不回显服务器凭据，不记录验证码。邮件由请求同步提交给 SMTP，不代表邮箱服务一定已投递，失败后可稍后重发。

## 部署验证

测试覆盖 RSA2 请求 / 回调 / 响应签名、Cryptomus 有序 PHP JSON 签名、篡改金额、币种 / 订单绑定、并发重复结算、少付、取消后到账，以及邮箱验证码用途、有效期、次数和会话撤销。协议测试使用模拟网关，不发起真实扣款。

生产商户密钥与 SMTP 凭据由部署环境配置。部署时使用自有商户的小额测试订单验证预下单、回调、查单、充值与直接购买，核对网关后台账单。参考：[支付宝官方 SDK](https://github.com/alipay/alipay-sdk-java-all)、[Cryptomus Merchant API](https://doc.cryptomus.com/merchant-api/payments/creating-invoice)、[Cryptomus 回调签名](https://doc.cryptomus.com/merchant-api/payments/webhook)。

组合支付、余额预付释放和原收款重试交付见 [运营与安全](operations.md)。

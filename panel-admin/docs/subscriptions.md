# 用户准入与客户端订阅

[项目首页](../README.md) · [接口规范](api.md) · [部署说明](deployment.md)

订阅读取 panel-admin 自己的用户、节点和分配关系，XrayR 负责同步配置与本地认证。格式入口参考 [SSPanel-UIM master 的订阅实现](https://github.com/Anankke/SSPanel-Uim/tree/c2ab3003cc4bf70237eb6ae82b3c65f31fb1f051/src/Services/Subscribe)，按本项目协议和当前客户端配置规范生成，不共享 PHP 数据库或令牌。

## 使用步骤

1. 创建并启用节点，设置连接地址、监听端口、对外端口和协议参数。
2. 创建用户，设置配额、有效期并分配节点。
3. 用户列表打开“订阅管理”，点击“创建订阅”。已有用户通过这个入口按需创建。
4. 选择自动识别或固定客户端格式，复制链接交给用户导入。
5. 修改节点后，客户端更新订阅获取新配置；XrayR 按同步周期应用服务端变更。

“客户端配置”可单独复制有效节点的 Xray 出站配置或分享链接。出站配置需要搭配客户端入站；分享链接需要支持相应协议和传输的客户端。

## 支持的格式

基础地址为 `https://panel.example.com/sub/{token}`。以下九个后缀与参考 PHP 面板的入口一致：

| 后缀         | 输出及适用范围                                                                                 |
| ------------ | ---------------------------------------------------------------------------------------------- |
| `/json`      | SSPanel 风格 version 4 元数据：用户、上传 / 下载、总配额、到期时间及其他格式链接；不含连接配置 |
| `/clash`     | 通用 Clash YAML，包含 VMess / Trojan / SS2022 的 TCP / WS / gRPC 节点                          |
| `/singbox`   | 完整 sing-box JSON，包含该客户端支持的协议组合                                                 |
| `/v2rayjson` | V2Fly 原生 JSON V5；包含 VMess / Trojan / SS2022，不能当作 Xray JSON 使用                      |
| `/sip008`    | Shadowsocks SIP008 JSON 服务器列表，使用本项目的 SS2022 参数                                   |
| `/sip002`    | SS2022 SIP002 分享链接列表                                                                     |
| `/ss`        | Shadowsocks 分享列表；当前只开放 SS2022，使用现代 SIP002 编码                                  |
| `/v2ray`     | VMess 分享链接列表，与参考 PHP 入口一样只包含 VMess                                            |
| `/trojan`    | Trojan 原始分享链接列表                                                                        |

另提供这些入口：

| 后缀             | 输出                                                                                         |
| ---------------- | -------------------------------------------------------------------------------------------- |
| 无后缀或 `/auto` | 按 User-Agent 识别 Clash、Mihomo / Clash.Meta、sing-box；其他客户端使用通用 Base64           |
| `/mihomo`        | 现代 Mihomo YAML，支持 VLESS / REALITY、HTTPUpgrade、VLESS XHTTP、Vision 和 VLESS Encryption |
| `/base64`        | VLESS / VMess / Trojan / SS2022 分享链接列表的整体 Base64 编码，适合 Shadowrocket 等客户端   |
| `/links`         | 上述分享链接的原始逐行文本                                                                   |
| `/xray`          | 本面板所有协议组合的完整 Xray 配置数组，每个节点一项                                         |

`/sing-box` 是 `/singbox` 的别名。自动识别也可用 `?format=singbox` 等指定固定格式；明确的路径后缀优先。格式不存在返回 400。客户端可能改写 User-Agent，遇到格式不符时使用固定后缀。

Clash 通用格式与 Mihomo 分开，便于适配不同核心。高级 VLESS 节点选择 `/mihomo`，不要将这份配置当作传统 Clash 配置导入。Mihomo 的 REALITY 导出包含与当前 Xray 核心匹配的混合密钥交换设置。

sing-box 不输出当前内核不兼容的 REALITY、XHTTP、VLESS Encryption 和本项目 Vision UDP443 变体；V2Fly 不输出本项目 VLESS / REALITY 和 XHTTP。VMess XHTTP 不输出为旧分享链接，使用 Xray JSON。Mihomo XHTTP 只输出 VLESS。节点会按格式筛选，后台显示兼容数量和每个未包含节点的原因，响应头提供筛选计数；`?strict=1` 可在存在不兼容节点时返回 422，避免接受部分结果。

原生握手测试确认：sing-box 1.14.4 的 REALITY 客户端会移除 `X25519MLKEM768`，当前 Xray 内核依赖的 REALITY 服务端要求该密钥份额，二者无法完成认证。切换指纹或关闭证书验证不能修复认证，因此 sing-box 订阅明确筛除此组合并显示原因；普通 VLESS / TLS / Vision 继续支持。REALITY 请使用已实测兼容的 Mihomo 或 Xray。后续上游行为改变时，须同时更新固定版本、原生握手测试和兼容规则，不能仅凭配置解析成功重新开放。实现依据见 [sing-box 1.14.4](https://github.com/SagerNet/sing-box/blob/v1.14.4/common/tls/reality_client.go) 和 [当前 REALITY 依赖](https://github.com/XTLS/REALITY/blob/83f621788ca8/tls.go)。

sing-box 的 TLS VMess 导出显式使用 `aes-128-gcm`：其 [1.14.4 客户端](https://github.com/SagerNet/sing-box/blob/v1.14.4/protocol/vmess/outbound.go)会将 `auto + TLS` 自动改为当前内核拒绝的 `zero`。实际联调覆盖 VMess 的 TCP、WS、gRPC、HTTPUpgrade 与 TLS 组合。

传统 SS 多端口仍未接入。SS2022 需要客户端支持对应加密算法；增加旧格式入口不会让只支持传统 SS 的客户端获得 SS2022 能力。AEAD-2022 的 SIP002 userinfo 使用百分号编码，密码为 `服务器密钥:用户密钥`。SIP008 对不限量账户省略 `bytes_remaining`。

Xray JSON 数组需要兼容客户端管理器。直接运行核心时提取单项对象保存为文件；单项默认 SOCKS 监听 `127.0.0.1:10808`。同时启动多项时自行修改端口。V2Fly JSON V5 是单个完整配置，使用 V2Fly 的 `jsonv5` 加载器。

## 流量、剩余配额与到期显示

订阅每次拉取都返回 `Subscription-Userinfo`：

```text
upload=3038689362; download=42949672960; total=139586437120; expire=0
```

数值使用字节；客户端可显示上传约 2.83 GiB、下载 40 GiB、总量 130 GiB。`expire` 为 Unix 时间戳，0 表示长期有效；`total=0` 表示不限量。各客户端摘要的单位和布局由客户端决定。

链接列表、Clash 和 Mihomo / sing-box 配置还默认带有三个信息条目：

- `剩余流量：87.17 GiB`
- `已用流量：42.83 GiB`
- `套餐到期：长期有效`

上例为 130 GiB − 2.83 GiB − 40 GiB。列表信息使用与面板配额相同的 1024 进制 KiB / MiB / GiB，并显示到小数点后两位；有限到期时间明确标注 UTC。不限量显示“不限量”，已超额的剩余量钳制为 0。客户端更新订阅后刷新这些信息，不是实时流量监控；计数以面板已经入账的流量为准。

信息条目复用首个有效节点，不创建新用户或使用虚假的不可达地址。Clash / Mihomo 的选择组和自动测试组、sing-box 的选择器都只包含实际节点；通用链接客户端若手动选择信息条目，等同于选择首个有效节点。没有兼容节点时不创建信息条目。Xray 配置集、V2Fly JSON、SIP008 不插入额外连接配置；`/json` 则直接返回用量、剩余量和到期字段。

后台可取消“在订阅列表显示流量与到期信息”，链接会带 `?info=0`；这只去除列表信息条目，保留标准流量响应头。默认 `?info=1`。`Profile-Update-Interval: 6` 建议每 6 小时刷新，实际调度由客户端决定。

## 重置与停用

**“重置订阅与连接凭据”会在一个事务中同时更换订阅令牌、UUID 和协议密码。**旧订阅地址对后续请求失效，已经下载的旧连接配置在 XrayR 下一轮同步后不能再新建连接，旧凭据建立的活动策略连接也会取消。VMess、VLESS、Trojan 的凭据和 SS2022 派生用户密钥都会变化，所有客户端需要重新导入新链接。

操作保留用户配额、已用流量、有效期、节点分配及订阅开关；处于禁用状态的订阅重置后仍禁用。写入凭据、令牌或操作审计失败时整个事务回滚。订阅授权与凭据读取使用同一数据库快照，重置期间的旧链接请求不会拿到新凭据。PHP 参考实现将“重置链接”和“重置 UUID / 密码”分开，本项目按此管理流程合并。

“禁用订阅”只阻止后续获取配置，重新启用仍使用当前链接。要停止用户准入，应停用用户；XrayR 在下一次成功同步后撤销准入并取消该用户的活动连接。用户列表单独的“重置凭据”只轮换连接凭据，仍允许通过现有订阅链接获取新配置。

## 准入、缓存与错误语义

节点用户下发、管理员客户端导出、后台 `access_state` 和订阅使用同一套规则：用户已启用、未删除、未到期、配额有余额；节点已启用、未删除、自身配额有余额，且分配关系启用。配额为 0 表示不限量，无有效期表示长期有效。在线心跳用于展示，不作为撤销授权的依据。

有效性在查询时计算，不改写管理员开关。清零、增加配额或延长有效期后，可重新满足准入条件。默认同步周期 60 秒，配额还存在上报延迟；不是精确到最后一个字节的实时断流。

- 未知 / 禁用令牌：404；用户停用 / 删除 / 到期 / 超额：403。
- 没有可用节点：链接列表和 Xray 配置集为空；完整客户端模板使用拒绝策略，避免自动转为直连。
- 格式错误或 `info` / `strict` 参数无效：400；严格模式发现不兼容节点：422。
- 每 IP 每分钟 120 次、每令牌每分钟 60 次；超限 429 并带 `Retry-After`。
- Redis 不可用：503；已下载配置的节点侧认证仍由 XrayR 管理。

响应带 `X-Subscription-Node-Count`、`X-Subscription-Skipped-Nodes` 和 `X-Subscription-Info-Nodes`，分别是有效节点数、按格式筛选数和信息条目数。还提供 `Profile-Title`、`Profile-Web-Page-Url`。支持 GET、HEAD、ETag / 304；每次先检查当前授权再处理条件请求，用量变化会更新 ETag。响应仅允许私有缓存并要求重新验证，自动识别时带 `Vary: User-Agent`。

MySQL 保存持久授权、令牌查询哈希、绑定用户 ID 的加密原值和长期订阅历史。长期历史默认保留 365 天，支持分页、日期和响应状态查询，不保存令牌、完整 URL、原始 User-Agent 或配置正文。Redis 不缓存连接凭据，仍保存限流及每用户最多 100 条的兼容缓存，连续 7 天无访问后过期。日志归属、保留期和故障边界见[用户日志与时段倍率](user-activity.md)。

部署无需增加启动参数。`PANEL_PUBLIC_URL` 使用用户可访问的 HTTPS 根地址；反代和 CDN 对 `/sub/` 绕过共享缓存，并关闭该路径日志或脱敏路径中的令牌。备份须同时保留 MySQL 与原主密钥。

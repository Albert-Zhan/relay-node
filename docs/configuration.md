# 配置参考

[文档目录](README.md) · [最小配置](../release/config/config.yml.example) · [完整参数示例](../release/config/config.full.yml.example) · [SSPanel 对接](sspanel.md)

主配置使用 YAML。字段拼写以本页和示例为准；未识别的主配置字段会报错。以下默认值指代码默认值，示例可以显式设置不同值。

日常使用不需要填写本页全部参数。运行 `XrayR init` 选择[场景模板](usage.md#生成配置)，先配置面板和必要的证书；限速、Redis、自定义路由等在需要时追加。旧版完整配置保持兼容。

## 配置的三个位置

| 位置 | 配置内容 |
| --- | --- |
| 本地 `config.yml` | 面板地址与认证、监听 IP、出站 IP、轮询、证书、限速及 Redis 策略 |
| 面板节点设置 / `custom_config` | 节点监听端口、协议、传输、路径、Host、服务器密钥等面板下发参数 |
| 面板的用户与订阅设置 | 用户凭据、套餐资格、到期、计费倍率、客户端连接地址与端口 |

本地 `ListenIP` 不是用户连接域名，`ApiHost` 不是节点域名，面板上的订阅端口也不一定等于后端实际监听端口。

## 顶层配置

| 字段 | 默认值 | 说明 |
| --- | --- | --- |
| `Log.Level` | `none` | 核心日志级别：`none`、`error`、`warning`、`info`、`debug`；示例为 `warning` |
| `Log.AccessPath` / `Log.ErrorPath` | 空 | 核心访问 / 错误日志文件；留空使用核心默认输出，不创建指定文件 |
| `DnsConfigPath` | 空 | Xray DNS JSON 文件；只需本地 DNS 时填写 |
| `RouteConfigPath` | 空 | Xray routing JSON 文件 |
| `InboundConfigPath` | 空 | 自定义入站 JSON 数组 |
| `OutboundConfigPath` | 空 | 自定义出站 JSON 数组 |
| `ConnectionConfig` | 见下表 | 连接超时和缓冲区 |
| `Nodes` | 必填 | 至少一个面板节点对象，可对接多个面板 |

文件型日志和外部 JSON 路径应使用绝对路径。显式填写的相对文件路径按进程工作目录读取；配置文件目录用于 Xray 的 GeoIP / GeoSite 资源及自动证书存储，不会自动重写所有相对路径。

| `ConnectionConfig` 字段 | 默认值 | 单位与含义 |
| --- | --- | --- |
| `Handshake` | `4` | 秒，握手超时 |
| `ConnIdle` | `30` | 秒，连接空闲超时 |
| `UplinkOnly` | `2` | 秒，只剩上行时的超时 |
| `DownlinkOnly` | `4` | 秒，只剩下行时的超时 |
| `BufferSize` | `64` | KiB，每连接核心缓冲配置 |

## 面板适配器

`Nodes[].PanelType` 可填 `SSpanel`、`NewV2board`、`V2board`、`PMpanel`、`Proxypanel`、`V2RaySocks`、`GoV2Panel`、`BunPanel`。`V2board` 与 `NewV2board` 使用相同适配器。

| 适配器 | 状态上报 | 在线 IP 上报 | 违规记录上报 |
| --- | --- | --- | --- |
| `SSpanel` | 仅旧版面板，版本低于 `2023.2` | 已实现 | 已实现 |
| `NewV2board` / `V2board` | 未实现远程请求 | 未实现远程请求 | 未实现远程请求 |
| `PMpanel` | 未实现远程请求 | 已实现 | 未实现远程请求 |
| `Proxypanel` | 已实现 | 已实现 | 已实现 |
| `V2RaySocks` | 已实现 | 已实现 | 已实现 |
| `GoV2Panel` | 未实现远程请求 | 未实现远程请求 | 未实现远程请求 |
| `BunPanel` | 未实现远程请求 | 已实现 | 未实现远程请求 |

“已实现”表示代码包含请求逻辑，不代表验证过每个面板分支、版本和协议组合。缺少远程上报方法不影响本地限速、设备准入和规则执行。协议与面板能力需要匹配，不能仅凭 `NodeType` 通过本地校验判断可用。

## 面板连接参数

以下字段位于 `Nodes[].ApiConfig`。

| 字段 | 默认值 / 要求 | 说明 |
| --- | --- | --- |
| `ApiHost` | 必填 HTTP(S) URL | 面板根地址，不填订阅地址或管理后台页面 |
| `ApiKey` | 必填 | 面板后端 API 密钥；SSPanel 使用 WebAPI 的 `muKey` |
| `NodeID` | 必填正整数 | 面板后台的节点 ID |
| `NodeType` | 必填 | `V2ray`、`Vmess`、`Vless`、`Trojan`、`Shadowsocks`、`Shadowsocks-Plugin`；适配器需支持该值 |
| `Timeout` | `0`，适配器通常使用 5 秒 | 单次面板请求超时，单位秒，不能为负 |
| `EnableVless` | `false` | 兼容以 `V2ray` 类型接入 VLESS 的面板 |
| `VlessFlow` | 空 | 部分适配器的本地 flow；现代 SSPanel 使用面板 `custom_config.flow` |
| `SpeedLimit` | `0` | Mbps，大于零才覆盖面板限速；SSPanel 同时用于节点与用户速率 |
| `DeviceLimit` | `0` | 大于零才覆盖支持该字段的面板限制；实际按不同来源 IP 计数 |
| `RuleListPath` | 空 | 本地目标匹配规则文件，每行一个 Go 正则，空行和 `#` 注释跳过 |
| `DisableCustomConfig` | `false` | SSPanel 使用旧 `server` 字符串解析路径；不是关闭 TLS 或自定义出站 |

`SpeedLimit: 0` 不会清除面板下发的速率。`DeviceLimit: 0` 同样不强制清除面板限制；NewV2board 当前只使用本地设备限制，因为其用户适配器没有读取远程设备数。SSPanel 某些版本不返回 `node_iplimit`，这类部署如需节点本地限制，应显式配置 `DeviceLimit`。

## 节点控制器

以下字段位于 `Nodes[].ControllerConfig`。

| 字段 | 默认值 | 说明 |
| --- | --- | --- |
| `ListenIP` | `0.0.0.0` | 节点监听地址，实际端口由面板下发 |
| `SendIP` | `0.0.0.0` | 本节点默认出站源 IP；多网卡主机填写实际本地地址 |
| `AllowPrivateIP` | `false` | 允许自动生成的 Freedom 出站访问私网 / 回环目标 |
| `UpdatePeriodic` | `60` | 节点同步及上报轮询间隔，单位秒，必须大于零；证书检查使用同一数值但单位分钟 |
| `EnableDNS` | `false` | 为本节点默认 Freedom 出站启用指定 DNS 策略 |
| `DNSType` | `AsIs` | 传给核心的域名策略，例如 `UseIP`、`UseIPv4`、`UseIPv6` |
| `DisableUploadTraffic` | `false` | 不上传流量，并清空该轮待上传量；不是暂停后补发 |
| `DisableGetRule` | `false` | 跳过规则获取与安装，包括经适配器合并的本地规则 |
| `DisableSniffing` | `false` | 关闭受控入站的流量嗅探 |
| `EnableProxyProtocol` | `false` | 接收可信前置服务发送的 PROXY protocol；前后端应同时配置 |
| `EnableFallback` | `false` | 启用 VLESS / Trojan 回落，需提供 `FallBackConfigs` |
| `DisableIVCheck` | `false` | 历史兼容字段；Shadowsocks 不再接受 `true` |
| `CertConfig` | 空 | TLS 证书配置，见下节 |
| `AutoSpeedLimitConfig` | 空 | 自动限速，见下节 |
| `GlobalDeviceLimitConfig` | 空 | Redis 全局 IP 限制，见下节 |
| `DisableLocalREALITYConfig` | `false` | 为 `true` 时使用面板下发的 REALITY 参数 |
| `EnableREALITY` | `false` | 选择本地 REALITY 配置时启用它 |
| `REALITYConfigs` | 空 | 本地 REALITY 参数，见 [SSPanel 示例](sspanel.md#vless--reality) |

`AllowPrivateIP` 不会移除自定义 routing 的拦截规则，也不会修改自定义出站的 `finalRules`。采用自定义默认出站时，应在该出站自身配置相应策略。内部 Shadowsocks-Plugin 转发只放行所需回环目标。

`FallBackConfigs` 为数组，字段包括 `SNI`、`Alpn`、`Path`、必填的字符串 `Dest` 和 `ProxyProtocolVer`。例如目标端口写为 `Dest: "80"`。按使用的协议和固定核心确认回落匹配及前置服务行为。

## TLS 证书

字段位于 `ControllerConfig.CertConfig`。

| 字段 | 说明 |
| --- | --- |
| `CertMode` | `file`、`dns`、`http`、`tls`、`none` |
| `CertDomain` | 自动签发域名，需与客户端验证的名称匹配 |
| `CertFile` / `KeyFile` | `file` 模式的 PEM 证书链与私钥路径 |
| `Provider` | `dns` 模式的 Lego 服务商名称 |
| `Email` | 自动签发的 ACME 账户邮箱 |
| `DNSEnv` | DNS 服务商凭据映射，名称按服务商文档填写 |
| `RejectUnknownSni` | 默认 `false`，是否拒绝不能匹配证书的 SNI |

优先使用已有证书时：

```yaml
CertConfig:
  CertMode: file
  CertFile: /etc/XrayR/cert/node.crt
  KeyFile: /etc/XrayR/cert/node.key
```

需要 DNS 自动签发时：

```yaml
CertConfig:
  CertMode: dns
  CertDomain: node.example.com
  Provider: cloudflare
  Email: admin@example.com
  DNSEnv:
    CLOUDFLARE_DNS_API_TOKEN: CHANGE_ME
```

凭据名称需与[对应 Lego 服务商](https://go-acme.github.io/lego/dns/)一致。自动证书与账户保存在主配置目录的 `cert/` 中；`file` 模式使用显式路径，程序不替外部证书工具续期。

`http` 使用 HTTP-01，`tls` 使用 TLS-ALPN-01，端口要求见[部署说明](deployment.md#数据与端口)。`none` 会关闭受控节点的 TLS，即使面板要求 TLS；仅在明确由其他组件终止 TLS 且客户端配置一致时使用。REALITY 不需要普通 TLS 证书。

证书检查间隔为 `UpdatePeriodic` 分钟。文件内容发生变化时重建节点，已有连接会中断。受控 TLS 使用不可变证书快照，核心后台 OCSP 更新关闭；自定义 TLS 入站应显式配置 `oneTimeLoading: true`，轮换后重载。

## 自动限速

```yaml
AutoSpeedLimitConfig:
  Limit: 100
  WarnTimes: 2
  LimitSpeed: 10
  LimitDuration: 15
```

`Limit` 是 Mbps 阈值，零或负值关闭功能；上行或下行任一方向超过阈值即记一次。平均速率按两次采样的实际时间计算。连续 `WarnTimes + 1` 次超限后，将用户速率设为 `LimitSpeed` Mbps，持续 `LimitDuration` 分钟；正常样本会清除连续警告。开启时后两项必须大于零，`WarnTimes` 不能为负。

节点速率由全部用户共享；同一用户的所有上下行连接共享其用户速率。零有效速率表示不限，IP 数限制不等于物理设备数限制。

## Redis 全局 IP 限制

```yaml
GlobalDeviceLimitConfig:
  Enable: true
  Namespace: my-sspanel
  RedisNetwork: tcp
  RedisAddr: 127.0.0.1:6379
  RedisUsername: ""
  RedisPassword: CHANGE_ME
  RedisDB: 0
  Timeout: 2
  Expiry: 60
  FailClosed: false
  LeaseLossPolicy: allow
  LeaseLossGrace: 0
```

| 字段 | 语义 |
| --- | --- |
| `Enable` | 默认关闭；开启后还需用户的有效 `DeviceLimit` 大于零 |
| `Namespace` | 空时使用 `ApiHost`；同一面板各节点保持一致，不同面板分开 |
| `RedisNetwork` | `tcp` 或 `unix`，后者的地址填写套接字路径 |
| `RedisAddr` / `RedisUsername` / `RedisPassword` / `RedisDB` | Redis 连接信息；认证按实际部署填写 |
| `Timeout` | 必须大于零，单位秒；调用方截止时间更早时使用更早值 |
| `Expiry` | 至少 3 秒，IP 租约秒数；活跃连接约每 `Expiry / 3` 秒续租 |
| `FailClosed` | 默认 `false`：Redis 出错时允许新连接；`true` 拒绝无法验证的新连接 |
| `LeaseLossPolicy` | 默认 `allow`：明确拒绝续租时告警并保留连接；`disconnect` 中断对应 IP 的连接 |
| `LeaseLossGrace` | 非负秒数，明确拒绝续租后的宽限期；后续续租检查时执行，成功续租重置计时 |

Redis 的原子 Lua 操作清理过期租约并检查准入名额。连接关闭后租约最多保留 `Expiry` 秒；Redis 请求失败不等于明确拒绝续租，不会据此中断已有连接。网络分区、租约恢复或面板自身 IP 限制仍可能使实际行为存在短暂差异，不能视为严格物理设备配额。

## 自定义 DNS、路由和出入站

这些 JSON 文件沿用固定版本 Xray-core 的格式。DNS / routing 文件为对应配置对象，自定义出入站文件为数组。未填写路径时不会读取仓库的演示文件。

引用 `geoip:` / `geosite:` 时，将匹配版本的 `geoip.dat` / `geosite.dat` 放在主配置目录。JSON 文件使用的出站 tag 必须存在；仓库演示配置中的 WARP、IPv4 / IPv6 出站不应不加修改地用于生产。

本程序保留官方路由 Dispatcher，在出站管理层为受控节点的用户连接执行限速、IP 准入和规则。自定义入站没有自动获得面板用户同步或这些策略。

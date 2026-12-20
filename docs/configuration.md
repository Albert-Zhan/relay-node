# 配置参考

[文档目录](README.md) · [面板对接](relaypanel.md)

主配置使用 `.yml` 或 `.yaml`，接入 RelayPanel 节点 API v1；未知字段会报错。协议和端口由面板下发，本地填写连接信息及可选的进程设置。

## 机器模式

在面板的「节点管理 → 机器管理」创建机器并分配节点。单节点、静态 `Nodes`、机器模式三选一。机器模式使用以下配置，令牌请替换为面板生成的 64 位十六进制字符串。

```yaml
ApiHost: https://node.example.com
MachineID: 7
MachineToken: "REPLACE_WITH_MACHINE_TOKEN"
```

单机最多分配 256 个节点。每个节点使用独立的监听地址和端口组合。面板的 `GET /api/node/v1/machine` 返回可用的节点 ID 和限制，后续访问每个节点仍须通过归属和来源 IP 校验。支持空分配。首次启动需要成功获取分配列表，运行中遇到网络故障会保留原列表，明确撤权则关闭对应监听。新增节点失败会单独重试。`--check` 仅校验本地配置，`--preflight` 检查面板与已分配节点的配置。

机器模式按每批最多 4 个节点并行获取新增配置，按分配顺序安装监听。撤销多个节点或退出时先关闭该批监听，再将待报流量和审计记录写入本地队列。最后一轮网络上报并发最多 8 路，共用 10 秒超时。超时不清空未确认的批次。迁移到另一台机器前请先停止引入新流量，确认旧机器已完成上报。未确认数据保存在原机，重新分配不会搬迁队列。

## 本机就绪检查

`relay-node version` 输出 `readiness=v1` 表示支持就绪文件。部署模板用 systemd 设置 `RELAY_NODE_READY_DIR=/run/relay-node`。进程每 2 秒原子替换目录中的 `ready` 文件，按顺序写入 PID、已就绪监听数量、期望数量。手动部署可省略此环境变量。目录应由运行用户独占且可写。

面板授权的空分配为 `0 0`，撤权或切换期间为 `0 -1`。分配中有节点启动失败、暂停或等待证书和路由时，就绪数会小于期望数。此状态只反映本机监听情况，业务可用性还需从客户端验证。

## 推送与连接限制

机器模式默认每个进程建立一条 WebSocket，静态模式默认关闭，开启后每个节点独立订阅。顶层 `WebSocket: false` 强制使用 REST。反向代理需转发 `/api/node/v1/events` 的 WebSocket 升级请求和 `Sec-WebSocket-Protocol`。双方协商 `relay.control.v1` 后使用双向通信。旧面板只发送 `refresh` 提示，节点仍通过 REST 获取数据。断线会自动重连。

| 数据 | 双向连接正常时 | 回退方式 |
| --- | --- | --- |
| 机器分配、节点配置、用户 | 首次通过 REST 获取。收到通知或到达同步周期后，通过 WebSocket 检查版本。节点配置按顶层字段更新，用户按 ID 新增、替换或删除 | 缺少基线、版本冲突或合并后的摘要不匹配时，通过 REST 获取完整数据 |
| 审计规则、路由 | 按资源版本检查，仅在变化时传回新快照 | 大消息、超时或断线时走 REST |
| 运行状态、在线 IP | 等待对应请求的确认。在线 IP 每批最多 1,000 条，确认后才移动游标 | 无法确认时用剩余时间走 REST，失败留待下一轮 |
| 证书、Geo、探测任务、流量计费、审计记录 | 继续使用 REST | 流量批次 ID 和持久化队列保持不变 |

每个资源距上次 REST 校验达到 5 分钟时，在下次同步用 REST 校验。未改变的版本可以返回 304。WebSocket 单条消息和增量基线各限 256 KiB，更大的用户列表继续走 REST。每条连接同时等待确认的请求最多 8 个，超出后走 REST。等待确认最多 2 秒，且不超过请求超时和剩余上报时间各自的一半。确认超时后该连接暂停发送请求 15 秒，期间使用 REST。明确撤权直接生效。

`UpdatePeriodic` 默认 60 秒。机器发现和节点配置各自合并短时间内的推送，并分别错开最多 500 毫秒发起查询。同一任务两次刷新开始时间至少间隔 1 秒或轮询周期的一半，取较小值。查询期间收到的变更会触发下一轮刷新。流量上报仍按原周期执行。

机器模式在面板配置限额。单节点或静态 `Nodes` 可在 YAML 顶层配置，以下示例开启推送，各项限制均关闭。

```yaml
WebSocket: true
ConnectionLimits:
  MaxConnections: 0
  MaxNodeConnections: 0
  MaxUserConnections: 0
  MaxUserRate: 0
  MaxUDPSessions: 0
```

各项依次为进程并发、每节点并发、同一面板同一用户跨节点并发、该用户每秒新建数、进程 UDP 会话数。取值 0 到 10000000。限制针对已认证的逻辑转发连接，复用流独立计数，UDP 按转发会话计数。降低限额仅限制新连接。计数仅在本进程共享，不包含未认证的套接字，也不替代跨机器来源 IP 限制。

## 最小配置

```yaml
ApiHost: https://panel.example.com
ApiKey: CHANGE_ME
NodeID: 1
```

| 字段      | 要求                                                                                     |
| --------- | ---------------------------------------------------------------------------------------- |
| `ApiHost` | 必填 HTTPS 根地址，本机回环允许 HTTP；允许端口和尾部 `/`，不接受路径、查询参数、URL 用户名密码或 fragment |
| `ApiKey`  | 必填，RelayPanel 节点独立接入密钥                           |
| `NodeID`  | 必填正整数，面板后台节点 ID                                                              |

用户密码、UUID、SS2022 用户密钥及限制由用户接口提供。面板字段见[面板对接](relaypanel.md)。

RelayPanel 中转线路可通过 `extensions.relay_node.listen_ip_version=1` 与 `listen_ip` 下发该节点的私网 IPv4 监听地址。该地址优先于本地 `Backend.ListenIP`，只覆盖相应节点入站，不改变 WAN 出站来源。接口和回程由独立的 [RelayForward](https://github.com/Albert-Zhan/relay-forward) Agent 管理；隧道地址未就绪时节点会等待/重试。移除线路后恢复本地监听设置。

## 多节点

用 `Nodes` 列表替代顶部三个字段，两种写法不能混用。同一面板和节点 ID 不允许重复：

```yaml
Nodes:
  - ApiHost: https://panel.example.com
    ApiKey: CHANGE_ME
    NodeID: 1
  - ApiHost: https://panel.example.com
    ApiKey: CHANGE_ME
    NodeID: 2
Backend:
  UpdatePeriodic: 60
```

`Backend` 是进程级设置，对所有节点生效。同一地址、端口和网络（TCP 或 UDP）不能重复占用，通配监听会覆盖对应端口的具体地址。不同隧道 IP 可以复用端口。SS2022 默认同时占用 TCP 和 UDP，HY2 只占用 UDP。每个普通 TLS 节点独立绑定面板证书。

内部入站和默认出站标签按面板地址与 NodeID 生成，协议、监听地址、端口和密钥变更不会改变标签。升级前若本地路由使用了旧的“协议_IP_端口”标签，请先调整。新标签为 `relay-node-` 加上 `ApiHost|NodeID` 的 SHA-256 前 16 字节的小写十六进制，ApiHost 不含末尾斜杠。面板托管分流自动使用新标签，无需调整。

## 后端参数

以下参数都可省略，需要时在 `Backend` 中填写。

| 参数                                 | 默认值 / 用途                                                                                 |
| ------------------------------------ | --------------------------------------------------------------------------------------------- |
| `ListenIP`                           | `0.0.0.0`，节点监听地址                                                                       |
| `SendIP`                             | `0.0.0.0`，默认出站源地址                                                                     |
| `RequestTimeout`                     | `5` 秒，单次面板请求超时                                                                      |
| `UpdatePeriodic` | 面板同步、上报与托管证书版本检查间隔，单位为秒。省略或 0 时使用 60，范围 1–86400 |
| `AllowPrivateIP`                     | `false`，是否允许默认出站访问私网和回环；本地演示需显式开启                                   |
| `DNSType`                            | `AsIs`，默认出站 DNS 策略；可选 `UseIP`、`UseIPv4`、`UseIPv6` 等核心支持的策略                |
| `DisableSniffing`                    | `false`，关闭核心嗅探                                                                         |
| `EnableProxyProtocol`                | `false`，需要前置服务配合                                                                     |
| `RuleListPath`                       | 空；逐行 Go 正则；空行与 `#` 注释忽略，本地规则不上传为面板违规记录                           |
| `DisableGetRule`                     | `false`；开启后同时跳过面板和本地规则安装                                                     |
| `DisableUploadTraffic`               | `false`；开启后丢弃待报流量，不是暂停后补报                                                   |
| `RejectUnknownSni` | 默认 `false`，开启后拒绝未知 SNI |
| `GlobalDeviceLimitConfig`            | 可选 Redis 跨节点来源 IP 限制                                                                 |
| `EnableFallback` / `FallBackConfigs` | 可选 VLESS / Trojan 回落，需要匹配传输与核心限制                                              |

`Log`、`ConnectionConfig` 和核心 JSON 文件路径放在顶层：

```yaml
ApiHost: https://panel.example.com
ApiKey: CHANGE_ME
NodeID: 1
Log:
  Level: warning
# 使用面板托管分流时无需填写以下路径。
# DnsConfigPath: dns.json
# RouteConfigPath: route.json
# OutboundConfigPath: custom_outbound.json
```

核心日志默认 `warning`；`AccessPath` / `ErrorPath` 默认空。`ConnectionConfig` 默认 `Handshake: 4`、`ConnIdle: 30`、`UplinkOnly: 2`、`DownlinkOnly: 4`（秒），`BufferSize: 64`（KiB）。未填写的字段使用默认值，明确填写的 `0` 原样传给核心。`InboundConfigPath` / `OutboundConfigPath` 可读取 Xray 入站 / 出站数组，它们由运维者管理，不是面板节点的覆盖配置。

## TLS 证书

普通 TLS 节点必须在 RelayPanel 绑定覆盖 SNI 的证书。旧配置中的 `Backend.CertConfig` 会被拒绝。证书下载、缓存和更新见[证书管理](certificates.md)。

## 面板限速与来源 IP 限制

节点总带宽和用户带宽上限由面板分别下发，单位为 Mbps。节点总带宽由该节点的用户共享，同一用户在该节点的连接共享用户上限。某一项为 0 表示该项不限速。流量采集和上报不会改变这些上限。

AnyTLS 的每条 TCP 逻辑流和每个 UDP 目标都经过 Xray 调度器的准入、路由和计量。同一用户在不同节点使用的带宽分别计算，`MaxUserConnections` 只限制并发数。来源 IP 以调度器收到的地址为准。本地在线上报包含活跃 IP 和最近两分钟的历史 IP，最后一个连接关闭且没有待准入连接时即释放本地名额。跨节点 Redis 租约在停止续约后按 `Expiry` 过期。

升级前请删除旧配置中的 `Backend.AutoSpeedLimitConfig` 整段，再运行 `relay-node -c config.yml --check`。保留旧字段会导致配置校验失败。仅使用面板限速的节点无需改动。

跨节点限制来源 IP 数时，各节点需使用同一 Redis 和命名空间。

```yaml
Backend:
  GlobalDeviceLimitConfig:
    Enable: true
    Namespace: panel-example
    RedisAddr: 127.0.0.1:6379
    Timeout: 2
    Expiry: 60
    FailClosed: false
    LeaseLossPolicy: allow
    LeaseLossGrace: 0
```

Redis 的 `Timeout` 为秒且必须 >0，`Expiry` 至少 3 秒。还可设置 `RedisNetwork`（默认 tcp）、`RedisUsername`、`RedisPassword`、`RedisDB`。命名空间为空时使用面板根地址。`FailClosed` 控制 Redis 出错时的新连接；`LeaseLossPolicy: disconnect` 只在明确拒绝续租后中断相应 IP 的连接，`LeaseLossGrace` 为宽限秒数。

## 文件路径

相对 DNS、路由、自定义出入站、日志及本地规则路径以主配置目录为基准。自定义 Xray 路由显式引用 `geoip:` 或 `geosite:` 时需自行提供对应文件。面板托管分流按需下载固定版本，详见[托管 Geo 资源](geodata.md)。

文件更新与重载见[使用说明](usage.md#配置更新)。

## 流量状态目录

`StateDir` 默认使用配置目录的 `data/`（可由 `RELAY_NODE_STATE_DIR` 环境变量提供默认路径）；`TrafficQueueLimitMiB` 默认 256，范围 16–4096。相对目录相对于主配置文件，运行账户需有写权限。详见[计量与运行状态](reliability.md)。

`AuditQueueLimitMiB` 默认 64，范围 16–1024，独立限制审计事件正文容量；与流量队列共用 `StateDir`，详见[访问审计](https://github.com/Albert-Zhan/relay-panel/blob/main/docs/detection.md)。


## 面板托管出站与分流

RelayPanel 可以独立下发出站和网站分流策略，无需新增本地连接参数。启用时不能同时配置本地 `RouteConfigPath`、`OutboundConfigPath` 或 `InboundConfigPath`。规则资源保存在配置目录的 `egress-assets/`，需允许节点写入。配置失败保留进程内有效版本，操作与检测范围见[托管出站与分流](egress.md)。

托管 Geo 版本、下载路径、缓存清理及 `--preflight` 在线预检查见 [托管 Geo 资源](geodata.md)。

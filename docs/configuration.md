# 配置参考

[文档目录](README.md) · [面板对接](sspanel.md)

主配置使用 `.yml` 或 `.yaml`，接入 RelayPanel 或 SSPanel-UIM WebAPI；未知字段会报错。协议和端口由面板下发，本地填写连接信息及可选的进程设置。

## 最小配置

```yaml
ApiHost: https://panel.example.com
ApiKey: CHANGE_ME
NodeID: 1
```

| 字段      | 要求                                                                                     |
| --------- | ---------------------------------------------------------------------------------------- |
| `ApiHost` | 必填 HTTP(S) 根地址；允许端口和尾部 `/`，不接受路径、查询参数、URL 用户名密码或 fragment |
| `ApiKey`  | 必填，RelayPanel 节点独立接入密钥或 SSPanel WebAPI 的 `muKey`                           |
| `NodeID`  | 必填正整数，面板后台节点 ID                                                              |

用户密码、UUID、SS2022 用户密钥及限制由用户接口提供。面板字段见[面板对接](sspanel.md)。

RelayPanel 中转线路可通过 `extensions.relay_node.listen_ip_version=1` 与 `listen_ip` 下发该节点的私网 IPv4 监听地址。该地址优先于本地 `Backend.ListenIP`，只覆盖相应节点入站，不改变 WAN 出站来源。接口和回程由独立的 [RelayForward](https://github.com/Albert-Zhan/relay-forward) Agent 管理；隧道地址未就绪时节点会等待/重试。移除线路后恢复本地监听设置，普通 SSPanel 节点不受影响。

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

`Backend` 是进程级设置，对所有节点生效。同一地址、端口和网络（TCP 或 UDP）不能重复占用，通配监听会覆盖对应端口的具体地址。不同隧道 IP 可以复用端口。SS2022 默认同时占用 TCP 和 UDP，HY2 只占用 UDP。默认文件证书按各自 NodeID 分目录。

内部入站和默认出站标签按面板地址与 NodeID 生成，协议、监听地址、端口和密钥变更不会改变标签。升级前若本地路由使用了旧的“协议_IP_端口”标签，请先调整。新标签为 `relay-node-` 加上 `ApiHost|NodeID` 的 SHA-256 前 16 字节的小写十六进制，ApiHost 不含末尾斜杠。面板托管分流自动使用新标签，无需调整。

## 后端参数

以下参数都可省略，需要时在 `Backend` 中填写。

| 参数                                 | 默认值 / 用途                                                                                 |
| ------------------------------------ | --------------------------------------------------------------------------------------------- |
| `ListenIP`                           | `0.0.0.0`，节点监听地址                                                                       |
| `SendIP`                             | `0.0.0.0`，默认出站源地址                                                                     |
| `RequestTimeout`                     | `5` 秒，单次面板请求超时                                                                      |
| `UpdatePeriodic`                     | `60`；面板同步、上报与托管证书版本检查按秒，本地证书检查按分钟；省略或 `0` 用默认值，范围 1–86400，负数无效 |
| `AllowPrivateIP`                     | `false`，是否允许默认出站访问私网和回环；本地演示需显式开启                                   |
| `DNSType`                            | `AsIs`，默认出站 DNS 策略；可选 `UseIP`、`UseIPv4`、`UseIPv6` 等核心支持的策略                |
| `DisableSniffing`                    | `false`，关闭核心嗅探                                                                         |
| `EnableProxyProtocol`                | `false`，需要前置服务配合                                                                     |
| `RuleListPath`                       | 空；逐行 Go 正则；空行与 `#` 注释忽略，本地规则不上传为面板违规记录                           |
| `DisableGetRule`                     | `false`；开启后同时跳过面板和本地规则安装                                                     |
| `DisableUploadTraffic`               | `false`；开启后丢弃待报流量，不是暂停后补报                                                   |
| `CertConfig`                         | 证书策略，见下文                                                                              |
| `GlobalDeviceLimitConfig`            | 可选 Redis 跨节点来源 IP 限制                                                                 |
| `AutoSpeedLimitConfig`               | 可选流量阈值自动限速                                                                          |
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

RelayPanel 托管证书优先于 `Backend.CertConfig`，绑定与更新见[证书管理](certificates.md)。以下为本地证书参数。

未下发证书扩展的 TLS 节点默认读取主配置旁：

- `certs/<NodeID>/fullchain.pem`
- `certs/<NodeID>/privkey.pem`

例如 `/etc/relay-node/config.yml` 的节点 `1` 使用 `/etc/relay-node/certs/1/`。证书与私钥需有效、配对且可由运行账户读取。

自定义位置：

```yaml
Backend:
  CertConfig:
    CertMode: file
    CertFile: certs/custom/fullchain.pem
    KeyFile: certs/custom/privkey.pem
```

Backend 片段需与连接字段合并。显式 `CertConfig` 对所有节点生效；独立证书使用默认分目录约定。

支持 `dns`、`http`、`tls` 三种 ACME 验证模式。例如 DNS-01：

```yaml
Backend:
  CertConfig:
    CertMode: dns
    CertDomain: node.example.com
    Provider: cloudflare
    Email: admin@example.com
    DNSEnv:
      CLOUDFLARE_DNS_API_TOKEN: CHANGE_ME
```

DNS 验证仅支持阿里云 `alidns`、Cloudflare `cloudflare`、DNSPod `dnspod`，凭据按 Lego 服务商要求填写。自动签发要求域名和验证条件可用；HTTP-01 使用 TCP 80，TLS-ALPN-01 使用 TCP 443，已有监听可能冲突。ACME 账户和产物保留在配置目录下的 `cert/`。`RejectUnknownSni` 默认 false。仅当 TLS 确实由前置代理终止、后端接收明文时，才显式配置 `CertMode: none`。

## Redis 与自动限速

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
  AutoSpeedLimitConfig:
    Limit: 100
    WarnTimes: 2
    LimitSpeed: 10
    LimitDuration: 15
```

Redis 的 `Timeout` 为秒且必须 >0，`Expiry` 至少 3 秒。还可设置 `RedisNetwork`（默认 tcp）、`RedisUsername`、`RedisPassword`、`RedisDB`。命名空间为空时使用面板根地址；跨节点应一致。`FailClosed` 控制 Redis 出错时的新连接；`LeaseLossPolicy: disconnect` 只在明确拒绝续租后中断相应 IP 的连接，`LeaseLossGrace` 为宽限秒数。

限制依赖接口实际返回的用户 IP 上限；SSPanel-UIM 会在面板侧筛选用户，后端不能凭空恢复被省略的字段。自动限速 `Limit` / `LimitSpeed` 为 Mbps，`LimitDuration` 为分钟；连续 `WarnTimes + 1` 次超过阈值后生效，`Limit <= 0` 关闭。

## 文件路径

显式的相对 DNS、路由、自定义出入站、日志、本地规则及文件证书路径都相对于主配置目录，不依赖启动工作目录。默认文件证书也遵循该规则。ACME 存储使用配置目录的 `cert/`。核心 GeoIP / GeoSite 资源也从主配置目录读取；路由引用 `geoip:` / `geosite:` 时，将匹配规则的 `geoip.dat` / `geosite.dat` 放在这里，Docker 部署对应宿主机挂载的配置目录。

文件更新与重载见[使用说明](usage.md#配置更新)。

## 流量状态目录

`StateDir` 默认使用配置目录的 `data/`（可由 `RELAY_NODE_STATE_DIR` 环境变量提供默认路径）；`TrafficQueueLimitMiB` 默认 256，范围 16–4096。相对目录相对于主配置文件，运行账户需有写权限。详见[计量与运行状态](reliability.md)。

`AuditQueueLimitMiB` 默认 64，范围 16–1024，独立限制审计事件正文容量；与流量队列共用 `StateDir`，详见[访问审计](https://github.com/Albert-Zhan/relay-panel/blob/main/docs/detection.md)。


## 面板托管出站与分流

RelayPanel 可以独立下发出站和网站分流策略，无需新增本地连接参数。启用时不能同时配置本地 `RouteConfigPath`、`OutboundConfigPath` 或 `InboundConfigPath`。规则资源保存在配置目录的 `egress-assets/`，需允许节点写入。配置失败保留进程内有效版本，操作与检测范围见[托管出站与分流](egress.md)。

托管 Geo 版本、下载路径、缓存清理及 `--preflight` 在线预检查见 [托管 Geo 资源](geodata.md)。

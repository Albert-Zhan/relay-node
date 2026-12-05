# 面板对接

[文档目录](README.md) · [配置参考](configuration.md)

[RelayPanel](https://github.com/Albert-Zhan/relay-panel) 提供配套管理表单和订阅；SSPanel-UIM 通过 WebAPI 接入。

| 面板        | 接入方式                                                | 能力范围                                                              |
| ----------- | ------------------------------------------------------- | --------------------------------------------------------------------- |
| RelayPanel | 创建节点，复制 `ApiHost` / 节点独立 `ApiKey` / `NodeID` | 支持本项目协议表单、订阅、托管证书、幂等计量、时段倍率及状态确认      |
| SSPanel-UIM | 开启 WebAPI，填写面板根地址、`muKey` 和节点 ID          | 支持下述 `/mod_mu` 接口；自定义协议扩展需面板下发字段与客户端配置匹配 |

节点按面板明确声明的能力选择扩展，不以面板名称判断。

SSPanel-UIM 适配以 [Anankke/SSPanel-UIM master](https://github.com/Anankke/SSPanel-UIM/tree/master) 的 [`c2ab3003`](https://github.com/Anankke/SSPanel-UIM/commit/c2ab3003cc4bf70237eb6ae82b3c65f31fb1f051) 为验证基线，接口依据 [NodeController](https://github.com/Anankke/SSPanel-UIM/blob/c2ab3003cc4bf70237eb6ae82b3c65f31fb1f051/src/Controllers/WebAPI/NodeController.php)、[UserController](https://github.com/Anankke/SSPanel-UIM/blob/c2ab3003cc4bf70237eb6ae82b3c65f31fb1f051/src/Controllers/WebAPI/UserController.php) 与 [NodeToken](https://github.com/Anankke/SSPanel-UIM/blob/c2ab3003cc4bf70237eb6ae82b3c65f31fb1f051/src/Middleware/NodeToken.php)。支持范围以该基线和下述字段为准。

## SSPanel-UIM WebAPI

在 SSPanel `config/.config.php` 启用 `webAPI`，设置 `webAPIUrl` 为实际 HTTPS 接口根地址，设置随机 `muKey`。开启 `checkNodeIp` 时，节点实际出口 IP 必须符合面板检查。面板自身还可能启用访问频率限制。

接入字段见[配置参考](configuration.md#最小配置)；SSPanel-UIM 的 `ApiKey` 对应 `muKey`。

| 请求                                        | 用途                             |
| ------------------------------------------- | -------------------------------- |
| `GET /mod_mu/nodes/<id>/info`               | 读取 `sort` 和 `custom_config`   |
| `GET /mod_mu/users?node_id=<id>`            | 读取用户，兼作 master 的节点心跳 |
| `GET /mod_mu/func/detect_rules`             | 获取规则                         |
| `POST /mod_mu/users/traffic?node_id=<id>`   | 上报原始上传 / 下载字节          |
| `POST /mod_mu/users/aliveip?node_id=<id>`   | 上报在线用户 IP                  |
| `POST /mod_mu/users/detectlog?node_id=<id>` | 上报违规规则结果                 |

RelayPanel 的审计 v2 支持 `protocol: bittorrent` 组合规则（BT 协议或公共 Tracker），命中原因随事件上报。节点仅在面板声明 `extensions.relay_node.audit_rules_version=2` 后请求 v2；旧面板沿用 v1。版本兼容、嗅探要求和清单来源见 [BitTorrent 说明](bittorrent.md)。

请求通过查询参数 `key` 认证。流量倍率由面板入账时计算，后端不重复乘倍率。节点心跳通过用户接口请求更新，不使用系统负载上报接口。

## 协议范围

| sort | 协议                            | 支持范围                                       |
| ---- | ------------------------------- | ---------------------------------------------- |
| 1    | SS2022                          | AES-128 / AES-256 多用户 TCP / UDP             |
| 11   | VMess                           | 自动识别 TCP、WS、gRPC、HTTPUpgrade 和普通 TLS |
| 14   | Trojan                          | 自动识别 TCP、WS、gRPC，使用 TLS               |
| 15   | Hysteria2                       | QUIC / UDP + TLS，用户 UUID 认证               |
| 18   | AnyTLS（扩展）                  | 可选 `with_anytls` 构建，TCP/RAW + TLS、UoT    |
| 0    | 传统 SS                         | 不支持，拒绝启动                               |
| 2    | TUIC                            | 不支持，拒绝启动                               |
| 其他 | 包括模型中的 WireGuard 占位类型 | 不支持，明确报错                               |

协议只由 `sort` 识别，`type` 是面板应用名称。下面的 JSON 均填写在面板节点的 `custom_config` 中。`offset_port_node` 必须填写实际监听端口；`offset_port_user` 用于订阅，可与其不同，中转需要自行配置。

AnyTLS 的 `sort=18` 是额外适配，不属于上述 SSPanel master 基线。面板必须下发匹配字段并生成 AnyTLS 订阅；RelayPanel 的表单、证书绑定及订阅见[配套改动 #15](https://github.com/Albert-Zhan/relay-panel/pull/15)，需同时升级对应面板版本。构建和字段见 [AnyTLS](anytls.md)。

## VMess

不使用 TLS 的 TCP 节点：

```json
{
  "offset_port_node": 10086,
  "network": "tcp",
  "security": "none"
}
```

WebSocket + TLS：

```json
{
  "offset_port_user": 443,
  "offset_port_node": 8443,
  "network": "ws",
  "security": "tls",
  "host": "node.example.com",
  "ws-opts": {
    "path": "/ray",
    "headers": { "Host": "node.example.com" }
  }
}
```

`host` 保留作 TLS / 订阅域名；`ws-opts.headers.Host` 是 WebSocket Host，二者可以不同。WS 支持 `ws-opts` / `ws_opts`，gRPC 支持 `grpc-opts` / `grpc_opts`，同一组选项不能同时使用两个别名。

## Trojan

```json
{
  "offset_port_user": 443,
  "offset_port_node": 8443,
  "network": "grpc",
  "host": "node.example.com",
  "grpc-opts": { "grpc-service-name": "trojan-grpc" }
}
```

TCP 节点将 `network` 改为 `tcp` 并移除 gRPC 选项。Trojan 始终按 TLS 节点准备证书；用户凭据使用 master 返回的 UUID。

## Shadowsocks2022

```json
{
  "offset_port_user": 443,
  "offset_port_node": 8443,
  "method": "2022-blake3-aes-128-gcm",
  "server_key": "REPLACE_WITH_BASE64_KEY",
  "udp": true
}
```

用 `openssl rand -base64 16` 生成 AES-128 服务器密钥；AES-256 使用 `2022-blake3-aes-256-gcm` 和 32 字节密钥。面板已按方法生成用户 PSK，后端直接使用返回值，不再次派生。SS2022 不需要普通 TLS 证书，也不叠加 WS / gRPC。`udp: false` 关闭此入站的 UDP。

## Hysteria2

沿用 [SSPanel-UIM 的 Hysteria2 格式](https://docs.sspanel.io/docs/configuration/nodes/#hysteria2-节点配置)。节点类型为 `sort=15`，用户接口返回的 `uuid` 即连接密码。

```json
{
  "offset_port_node": "8443",
  "offset_port_user": "443",
  "host": "node.example.com",
  "allow_insecure": false,
  "hysteria2": {
    "version": 2,
    "udpIdleTimeout": 60,
    "masquerade": { "type": "404" },
    "finalmask": { "udp": [], "quicParams": { "congestion": "bbr" } },
    "portHopping": { "enabled": false }
  }
}
```

在防火墙、容器和端口映射上放行实际监听的 UDP 端口。证书可使用节点本地配置，RelayPanel 也可通过 `extensions.relay_node.certificate` 下发托管证书。证书应覆盖客户端使用的 SNI。

托管入站支持单 UDP 端口、2–600 秒 UDP 空闲超时、BBR / Reno、404 响应和可选 Salamander。启用混淆时在 `finalmask.udp` 中写入 `{"type":"salamander","settings":{"password":"混淆密码"}}`，客户端使用同一密码。端口跳跃、其他混淆及 HTTP 文件/代理伪装属于当前托管范围之外。

## 传输与自定义扩展

`h2` / `http` 和 `security: xtls` 不支持。XHTTP 不是 H2 的字段别名，面板订阅和客户端须使用匹配的 XHTTP 配置。

XHTTP 使用 `network: xhttp`（也接受 `splithttp`）、`path`、`host`。VLESS 可在 sort=11 使用 `enable_vless: true`，REALITY 另需 `enable_reality: true` 和 `reality-opts`（`dest`、`server_names`、`private_key`、`short_ids` 等）。这些是兼容扩展，官方 master 文档未列为独立节点类型；部署前必须确认所用面板能输出匹配的客户端订阅。

需要 REALITY 时使用 `relay-node x25519` 生成密钥，将私钥和服务端参数放在面板；公钥与 Short ID 用于订阅。后端使用面板下发的 REALITY 参数。常规的客户端 `allow_insecure`、`mux` 等订阅选项不被当作服务器证书或后端进程设置。

## RelayPanel 的 VLESS 扩展

RelayPanel 提供 VLESS 表单、REALITY 密钥生成和客户端导出。面板与客户端均需支持所选组合。

- sort=11 + `enable_vless: true` 表示 VLESS，`flow` 支持空或 `xtls-rprx-vision`。
- `security: reality` + `reality-opts` 提供目标、允许的 SNI、X25519 私钥与 Short ID；客户端仅使用派生公钥。
- `network: xhttp` + `xhttp-opts: {"mode":"auto"}`；模式还可选 packet-up、stream-up、stream-one。下划线别名 xhttp_opts 也接受，但不能同时出现两种写法。
- `vless_decryption` 默认为 none，可使用当前核心支持的 VLESS Encryption 格式；敏感配置校验错误不会输出原始密钥。启用 Encryption 时不能同时启用后端 fallback。
- 未启用 Encryption 时，Vision 需要 TCP/RAW + TLS 或 REALITY；启用 Encryption 后可在 WS、gRPC、HTTPUpgrade、XHTTP 上使用 Vision。
- REALITY 支持 TCP/RAW、gRPC、XHTTP；WS / HTTPUpgrade 使用普通 TLS 或受信链路，不支持 REALITY。

这些字段属于本项目扩展，使用 SSPanel-UIM 时需配套客户端订阅实现。

证书扩展、来源选择与续期见[证书管理](certificates.md)。

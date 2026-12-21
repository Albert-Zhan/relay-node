# 面板对接

[文档目录](README.md) · [配置参考](configuration.md)

在 [RelayPanel](https://github.com/Albert-Zhan/relay-panel) 创建节点并分配给机器，填写[连接参数](configuration.md#最小配置)。`ApiHost` 为节点 API 的 HTTPS 根地址，例如 `https://node.fastrelay.app`。本机调试可用回环 HTTP。机器使用 `Authorization: Bearer <MachineToken>` 与 `X-Relay-Machine: <MachineID>`，节点请求还需带上 `X-Relay-Node: <NodeID>`，节点不会把密钥放进 URL，也不会跟随重定向。

## 节点 API v1

所有路径均以 `/api/node/v1` 开头。反代需保留 Authorization、机器与节点标识及条件请求头，覆盖 `X-Forwarded-Proto`，并在面板配置信任的直连代理。

| 请求 | 用途 |
| --- | --- |
| `GET /machine` | 获取分配列表、机器限额和状态上报能力 |
| `GET /events` | 建立进程共享的 [WebSocket 控制通道](configuration.md#推送与连接限制) |
| `POST /machine/status` | 上报[机器状态](reliability.md#机器状态与故障隔离验证)，与逐节点 `POST /status` 分开 |
| `GET /nodes/<id>/info` | 协议、端口、限制和托管证书引用 |
| `GET /users?node_id=<id>` | 授权用户、限速与来源 IP 上限，更新心跳 |
| `GET /rules?node_id=<id>&audit_version=2` | 结构化规则，版本按面板声明选择 1 或 2 |
| `POST /traffic` | 上报原始字节，按 `batch_id` 去重，倍率由面板计算 |
| `POST /online?node_id=<id>` | 刷新在线用户与来源 IP |
| `POST /audit?node_id=<id>` | 按 `event_id` 去重的审计事件 |
| `POST /status` | 运行状态、已应用版本和队列情况 |
| `GET /certificate`、`POST /certificate/status` | 下载当前绑定的证书并确认实际应用版本 |

配置、用户与规则支持 ETag / 304。面板通过 `403` 和 `code=node_unavailable` 明确通知节点暂停。节点配置或用户查询收到 401 也会暂停该节点，重新授权后自动恢复。明确的 `machine_unavailable` 会停止整台机器的监听。超时和 5xx 保留已生效的配置。审计 v2 的协议规则见 [BitTorrent 说明](bittorrent.md)，其他字段和托管分流见[面板 API](https://github.com/Albert-Zhan/relay-panel/blob/main/docs/api.md#节点-api-v1)。

## 协议范围

| sort | 协议                            | 支持范围                                       |
| ---- | ------------------------------- | ---------------------------------------------- |
| 1    | SS2022                          | AES-128 / AES-256 多用户 TCP / UDP             |
| 11   | VMess / VLESS | TCP/RAW、WS、gRPC、HTTPUpgrade、XHTTP，VLESS 可选 REALITY |
| 14   | Trojan | TCP/RAW、WS、gRPC、HTTPUpgrade、XHTTP，强制 TLS |
| 15   | Hysteria2                       | QUIC / UDP + TLS，用户 UUID 认证               |
| 18   | AnyTLS（扩展）                  | TCP/RAW + TLS、UoT    |
| 0    | 传统 SS                         | 不支持，拒绝启动                               |
| 2    | TUIC                            | 不支持，拒绝启动                               |
| 其他 | 包括模型中的 WireGuard 占位类型 | 不支持，明确报错                               |

面板通过 `sort` 和 `custom_config` 描述协议。以下 JSON 是接口下发示例，后台使用对应的协议表单。`offset_port_node` 是实际监听端口，`offset_port_user` 是订阅端口，两者可因中转而不同。

AnyTLS 的部署条件与字段见 [AnyTLS](anytls.md)。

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

TCP 节点将 `network` 改为 `tcp` 并移除 gRPC 选项。Trojan 始终按 TLS 节点准备证书；用户凭据使用 面板返回的 UUID。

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

节点类型为 `sort=15`，用户接口返回的 `uuid` 即连接密码。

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

在防火墙、容器和端口映射上放行实际监听的 UDP 端口。RelayPanel 通过 `extensions.relay_node.certificate` 下发托管证书。证书应覆盖客户端使用的 SNI。

托管入站支持单 UDP 端口、2–600 秒 UDP 空闲超时、BBR / Reno、404 响应和可选 Salamander。启用混淆时在 `finalmask.udp` 中写入 `{"type":"salamander","settings":{"password":"混淆密码"}}`，客户端使用同一密码。端口跳跃、其他混淆及 HTTP 文件/代理伪装属于当前托管范围之外。

## 传输与自定义扩展

`h2` / `http` 和 `security: xtls` 不支持。XHTTP 不是 H2 的字段别名，面板订阅和客户端须使用匹配的 XHTTP 配置。

XHTTP 使用 `network: xhttp`（也接受 `splithttp`）、`path`、`host`。VLESS 可在 sort=11 使用 `enable_vless: true`，REALITY 另需 `enable_reality: true` 和 `reality-opts`（`dest`、`server_names`、`private_key`、`short_ids` 等）。部署前确认客户端支持所选传输组合。

需要 REALITY 时使用 `relay-node x25519` 生成密钥，将私钥和服务端参数放在面板；公钥与 Short ID 用于订阅。后端使用面板下发的 REALITY 参数。常规的客户端 `allow_insecure`、`mux` 等订阅选项不被当作服务器证书或后端进程设置。

## RelayPanel 的 VLESS 扩展

RelayPanel 提供 VLESS 表单、REALITY 密钥生成和客户端导出。面板与客户端均需支持所选组合。

- sort=11 + `enable_vless: true` 表示 VLESS，`flow` 支持空或 `xtls-rprx-vision`。
- `security: reality` + `reality-opts` 提供目标、允许的 SNI、X25519 私钥与 Short ID；客户端仅使用派生公钥。
- `network: xhttp` + `xhttp-opts: {"mode":"auto"}`；模式还可选 packet-up、stream-up、stream-one。下划线别名 xhttp_opts 也接受，但不能同时出现两种写法。
- `vless_decryption` 默认为 none，可使用当前核心支持的 VLESS Encryption 格式；敏感配置校验错误不会输出原始密钥。启用 Encryption 时不能同时启用后端 fallback。
- 未启用 Encryption 时，Vision 需要 TCP/RAW + TLS 或 REALITY；启用 Encryption 后可在 WS、gRPC、HTTPUpgrade、XHTTP 上使用 Vision。
- REALITY 支持 TCP/RAW、gRPC、XHTTP；WS / HTTPUpgrade 使用普通 TLS 或受信链路，不支持 REALITY。

普通 TLS 的证书绑定与续期见[证书管理](certificates.md)。

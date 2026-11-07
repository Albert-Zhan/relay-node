# SSPanel 对接

[文档目录](README.md) · [配置参考](configuration.md)

适配基线为 [Anankke/SSPanel-UIM master](https://github.com/Anankke/SSPanel-UIM/tree/master)。本次核对提交为 [`c2ab3003`](https://github.com/Anankke/SSPanel-UIM/commit/c2ab3003cc4bf70237eb6ae82b3c65f31fb1f051)，接口依据 [NodeController](https://github.com/Anankke/SSPanel-UIM/blob/c2ab3003cc4bf70237eb6ae82b3c65f31fb1f051/src/Controllers/WebAPI/NodeController.php)、[UserController](https://github.com/Anankke/SSPanel-UIM/blob/c2ab3003cc4bf70237eb6ae82b3c65f31fb1f051/src/Controllers/WebAPI/UserController.php) 与 [NodeToken](https://github.com/Anankke/SSPanel-UIM/blob/c2ab3003cc4bf70237eb6ae82b3c65f31fb1f051/src/Middleware/NodeToken.php)。后续 master 变化仍需回归验证，不能等同于自动兼容所有未来字段。

## 开启面板接口

在 SSPanel `config/.config.php` 启用 `webAPI`，设置 `webAPIUrl` 为实际 HTTPS 接口根地址，设置随机 `muKey`。开启 `checkNodeIp` 时，节点实际出口 IP 必须符合面板检查。面板自身还可能启用访问频率限制。

本地配置只填 `ApiHost`、`ApiKey`（对应 `muKey`）、`NodeID`。不要使用用户订阅 token 或管理后台 URL，也不要将面板节点的独立密码当成当前 WebAPI 的 muKey。

| 请求 | 用途 |
| --- | --- |
| `GET /mod_mu/nodes/<id>/info` | 读取 `sort` 和 `custom_config` |
| `GET /mod_mu/users?node_id=<id>` | 读取用户，兼作 master 的节点心跳 |
| `GET /mod_mu/func/detect_rules` | 获取规则 |
| `POST /mod_mu/users/traffic?node_id=<id>` | 上报原始上传 / 下载字节 |
| `POST /mod_mu/users/aliveip?node_id=<id>` | 上报在线用户 IP |
| `POST /mod_mu/users/detectlog?node_id=<id>` | 上报违规规则结果 |

请求通过查询参数 `key` 认证。流量倍率由面板入账时计算，后端不重复乘倍率。master 不需要旧版的系统负载上报接口。

## 协议范围

| sort | 协议 | 本版 |
| --- | --- | --- |
| 1 | SS2022 | AES-128 / AES-256 多用户 TCP / UDP |
| 11 | VMess | 自动识别 TCP、WS、gRPC、HTTPUpgrade 和普通 TLS |
| 14 | Trojan | 自动识别 TCP、WS、gRPC，使用 TLS |
| 0 | 传统 SS | 多端口模型后续考虑，当前拒绝启动 |
| 2 | TUIC | 后续考虑，当前拒绝启动 |
| 其他 | 包括模型中的 WireGuard 占位类型 | 不支持，明确报错 |

协议只由 `sort` 识别，`type` 是面板应用名称。下面的 JSON 均填写在面板节点的 `custom_config` 中。`offset_port_node` 必须填写实际监听端口；`offset_port_user` 用于订阅，可与其不同，中转需要自行配置。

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
    "headers": {"Host": "node.example.com"}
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
  "grpc-opts": {"grpc-service-name": "trojan-grpc"}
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

## 旧传输和扩展能力

`h2` / `http` 是当前核心已移除的旧传输，启动日志会明确提示迁移，并拒绝使用它们。XHTTP 与旧 H2 不兼容，必须同时调整面板订阅和客户端，不能仅修改后端名称。旧 `security: xtls` 也会报错。

XHTTP 使用 `network: xhttp`（也接受 `splithttp`）、`path`、`host`。VLESS 可在 sort=11 使用 `enable_vless: true`，REALITY 另需 `enable_reality: true` 和 `reality-opts`（`dest`、`server_names`、`private_key`、`short_ids` 等）。这些是兼容扩展，官方 master 文档未列为独立节点类型；部署前必须确认所用面板能输出匹配的客户端订阅。

需要 REALITY 时使用 `XrayR x25519` 生成密钥，将私钥和服务端参数放在面板；公钥与 Short ID 用于订阅。后端不再单独生成或覆盖一组 REALITY 参数。常规的客户端 `allow_insecure`、`mux` 等订阅选项不被当作服务器证书或后端进程设置。

## 上线验证

1. 创建受支持的面板节点，填写明确的实际监听端口与传输。
2. 用三个字段连接节点；普通 TLS 节点选择 Panel Admin 托管证书或准备 `certs/<NodeID>/` 下的配对证书。
3. 先执行本地 `--check`，再前台启动；校验失败不会建立受控监听。
4. 用实际订阅客户端完成 TCP / UDP 转发，核对轮询后的流量和在线列表。
5. 测试面板更新和用户撤销。面板明确停用、移除或判定节点流量耗尽时，后端停止该节点并继续轮询；网络故障保留正在运行的节点。

## Panel Admin 的 VLESS 扩展

仓库内 `panel-admin` 已提供 VLESS 管理表单、REALITY 自动密钥和客户端导出。节点仍只配置 ApiHost / ApiKey / NodeID。需将面板和 XrayR 一起升级，不能让旧后端忽略新增的 VLESS Encryption 字段。

- sort=11 + `enable_vless: true` 表示 VLESS，`flow` 支持空或 `xtls-rprx-vision`。
- `security: reality` + `reality-opts` 提供目标、允许的 SNI、X25519 私钥与 Short ID；客户端仅使用派生公钥。
- `network: xhttp` + `xhttp-opts: {"mode":"auto"}`；模式还可选 packet-up、stream-up、stream-one。下划线别名 xhttp_opts 也接受，但不能同时出现两种写法。
- `vless_decryption` 默认为 none，可使用当前核心支持的 VLESS Encryption 格式；敏感配置校验错误不会输出原始密钥。启用 Encryption 时不能同时启用后端 fallback。
- 未启用 Encryption 时，Vision 需要 TCP/RAW + TLS 或 REALITY；启用 Encryption 后可在 WS、gRPC、HTTPUpgrade、XHTTP 上使用 Vision。
- REALITY 支持 TCP/RAW、gRPC、XHTTP；WS / HTTPUpgrade 使用普通 TLS 或受信链路，不支持 REALITY。

设置与部署详见 [Panel Admin 文档](https://github.com/Albert-Zhan/xrayR/tree/dev/panel-admin)。这些字段是本项目的兼容扩展，不代表官方 SSPanel master 原生支持全部 VLESS 订阅配置。

Panel Admin 还支持独立的 `data.extensions.xrayr.version=1` 证书扩展。普通 SSPanel 未返回该扩展时沿用本地文件；不会调用托管证书接口。字段和续期行为见[证书管理](certificates.md)。

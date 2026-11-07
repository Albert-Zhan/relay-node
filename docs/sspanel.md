# SSPanel 对接

[文档目录](README.md) · [部署说明](deployment.md) · [完整字段](configuration.md)

本页面向 SSPanel-UIM WebAPI `/mod_mu` 兼容接口。参考 [SSPanel 节点文档](https://docs.sspanel.io/docs/configuration/nodes/)与 [SSPanel-UIM 源码](https://github.com/Anankke/SSPanel-UIM)。不同面板分支和订阅生成器可能有差异，以下说明以本后端实际读取的字段为准。

## 先配置面板后台

1. 启用面板 WebAPI，记录其 `muKey` 和面板根地址。面板的节点后台密码、用户密码、订阅 token 不应与 `muKey` 混用。
2. 创建或选定节点，记录节点 ID，填写协议及 `custom_config`。面板的地址用于客户端连接，`offset_port_node` 用于后端监听。
3. 核对用户等级、分组、套餐、流量和到期状态，使测试用户能出现在节点用户接口中。
4. 面板如启用 `checkNodeIp`，登记节点请求面板时实际使用的出口 IP；有反向代理时还要核对面板如何判断来源地址。
5. 生成订阅后核对协议、域名、端口、路径、flow 和安全设置，与后端监听保持一致。

本后端不负责安装 SSPanel、创建套餐或生成用户订阅。它读取面板已经筛选的用户列表并上传原始字节数；计费倍率由面板处理。

## 本地连接面板

先生成与协议匹配的模板：

```bash
XrayR init --profile sspanel-tls
```

SS2022 使用 `sspanel-ss2022`，VLESS TCP REALITY 使用 `sspanel-reality`。后者会自动生成本地密钥，并显示应填到客户端订阅的公钥和 Short ID。已有文件时用 `--output` 另存。通常只需编辑面板连接信息和必要的证书路径，其他选项可保留默认值。

需要手动配置时，一个节点可以写成：

```yaml
Nodes:
  - PanelType: SSpanel
    ApiConfig:
      ApiHost: https://panel.example.com
      ApiKey: CHANGE_ME
      NodeID: 1
      NodeType: Vless
    ControllerConfig:
      CertConfig:
        CertMode: file
        CertFile: /etc/XrayR/cert/node.crt
        KeyFile: /etc/XrayR/cert/node.key
```

替换实际值并准备证书；该 YAML 用于下方 VLESS + TLS 示例。API 地址不追加 `/mod_mu`。`NodeType` 使用区分拼写的枚举值；旧版面板也可使用 `NodeType: V2ray` 配合 `EnableVless: true`。

现代 `custom_config` 中的 `flow` 会直接用于 VLESS 用户；修改本地 `ApiConfig.VlessFlow` 不会覆盖该字段。WS / gRPC 示例使用空 flow，TCP REALITY 示例才使用 Vision。

## 面板 JSON 示例

下面 JSON 填到面板节点的 `custom_config`，不是本地 `config.yml`。本后端要求 `offset_port_node` 为 1–65535 的整数或十进制整数字符串。

### VLESS + WebSocket + TLS

```json
{
  "offset_port_node": 8443,
  "offset_port_user": 443,
  "network": "ws",
  "security": "tls",
  "enable_vless": true,
  "flow": "",
  "host": "node.example.com",
  "allow_insecure": false,
  "ws-opts": {
    "path": "/proxy",
    "headers": {"Host": "node.example.com"}
  }
}
```

本后端监听 8443，客户端订阅使用 443 时，需要自己配置 443 到 8443 的转发。若没有转发，两处端口填写相同值。示例由后端终止 TLS；若前置组件终止 TLS，需要同时调整客户端到前置、前置到后端的传输与加密设置。

`ws-opts` 和 `ws_opts` 二选一。嵌套 `path` 优先于平铺 `path`；没有嵌套值时保留旧平铺值。嵌套 headers 的值使用字符串，会传给 WebSocket，Host 不会覆盖顶层 host 字段。

### VLESS + gRPC + TLS

```json
{
  "offset_port_node": 8443,
  "offset_port_user": 8443,
  "network": "grpc",
  "security": "tls",
  "enable_vless": true,
  "flow": "",
  "host": "node.example.com",
  "grpc-opts": {
    "grpc-service-name": "proxy-grpc",
    "authority": "node.example.com"
  }
}
```

`grpc-opts` 与 `grpc_opts` 二选一；嵌套服务名优先于旧平铺的 `servicename`。客户端和前置代理需要使用相同服务名，前置服务还需支持相应 HTTP/2 转发。

### VLESS + REALITY

面板下发基本传输和用户 flow：

```json
{
  "offset_port_node": 8443,
  "offset_port_user": 8443,
  "network": "tcp",
  "security": "none",
  "enable_vless": true,
  "flow": "xtls-rprx-vision"
}
```

使用本地 REALITY 参数时，在该节点的 `ControllerConfig` 中配置：

```yaml
DisableLocalREALITYConfig: false
EnableREALITY: true
REALITYConfigs:
  Show: false
  Dest: www.microsoft.com:443
  ProxyProtocolVer: 0
  ServerNames:
    - www.microsoft.com
  PrivateKey: REPLACE_WITH_YOUR_PRIVATE_KEY
  ShortIds:
    - "0123456789abcdef"
  MinClientVer: ""
  MaxClientVer: ""
  MaxTimeDiff: 0
```

执行 `XrayR x25519` 生成密钥对，将私钥放在本地，公钥同步到面板的客户端订阅参数。`Dest` 应由部署方选择并验证可达性；`ServerNames`、公钥、Short ID 和 flow 要与客户端一致。`ProxyProtocolVer` 默认零，客户端版本限制留空为未设置，`MaxTimeDiff` 的单位为毫秒、零为不限制。Short ID 使用带引号的十六进制字符串。使用本地 REALITY 时，示例 JSON 的 `security: none` 不会关闭显式启用的本地 REALITY。无需普通 TLS 证书。

如需让面板同时下发服务端 REALITY 参数，设置 `DisableLocalREALITYConfig: true`，并在面板 JSON 中提供 `enable_reality: true` 和 `reality-opts`（或 `reality_opts`）。此对象字段为 `dest`、`proxy_protocol_ver`、`server_names`、`private_key`、`short_ids`，以及可选 `min_client_ver`、`max_client_ver`、`max_time_diff`。面板只生成订阅公钥而不下发私钥时，仍应使用本地配置方式。

### Shadowsocks 2022

本地改为 `ApiConfig.NodeType: Shadowsocks`。面板的 `custom_config` 例如：

```json
{
  "offset_port_node": 8443,
  "offset_port_user": 8443,
  "method": "2022-blake3-aes-256-gcm",
  "server_key": "REPLACE_WITH_BASE64_SERVER_KEY"
}
```

生成服务器密钥：

```bash
openssl rand -base64 32
```

AES-128 方法为 `2022-blake3-aes-128-gcm`，对应 16 字节密钥，使用 `openssl rand -base64 16`。用户密钥由 SSPanel 生成并经用户接口下发，服务器共享密钥不代替用户密钥。客户端订阅需包含面板对应格式的两部分密钥。

当前多用户模式支持 AES-128 / AES-256，不接受 SS2022 ChaCha20。普通 SS 的 `none/plain` 和 `DisableIVCheck: true` 也不再接受。SSPanel 的传统每用户独立端口模式不能直接视为本后端已支持的单端口多用户模式。

## 字段与版本兼容

| 参数 | 本后端行为 |
| --- | --- |
| `offset_port_node` | 必填，实际监听端口；数字和字符串均可 |
| `offset_port_user` | 本后端不据此监听；由面板用于订阅 |
| `enable_vless` | 支持旧字符串标志、布尔值、数字 `0/1` |
| `allow_insecure` | 接受上述格式；是订阅侧字段，不关闭后端证书校验 |
| `path` / `servicename` | 保留旧平铺格式；嵌套对应值存在时使用嵌套值 |
| `ws-opts` / `ws_opts` 等别名 | 每组选一种，同时出现会报错 |
| `udp` / `mux` / `uot` 等订阅字段 | 不保证逐项映射到后端；不能仅凭面板 JSON 判断已启用 |

面板版本低于 `2021.11`，或本地 `DisableCustomConfig: true`，会走旧 `server` 字符串解析路径。只有确需旧版兼容时才启用此开关。SSPanel 文档中的旧 H2/HTTP 或 TUIC 等设置不等于本项目当前可用的传输或协议，应以核心和适配器支持范围为准。

## 实际调用的接口

| 请求 | 用途 |
| --- | --- |
| `GET /mod_mu/nodes/{id}/info` | 节点配置、版本及 ETag |
| `GET /mod_mu/users?node_id={id}` | 节点有资格使用的用户及 ETag |
| `POST /mod_mu/users/traffic?node_id={id}` | 原始上下行流量，正文为 `{"data":[...]}` |
| `POST /mod_mu/users/aliveip?node_id={id}` | 在线用户 IP |
| `GET /mod_mu/func/detect_rules` | 面板正则规则及 ETag |
| `POST /mod_mu/users/detectlog?node_id={id}` | 面板规则违规记录 |

适配器同时附带 `key`、`muKey` 查询参数。旧版状态上传使用 `POST /mod_mu/nodes/{id}/info`；版本不低于 `2023.2` 时不再发送此状态请求。面板在线判断不应依赖一个已不再使用的 CPU / 内存上报接口。

## 逐步核对

1. 用实际 WebAPI 认证确认节点和用户接口能返回 `ret: 1`，核对面板版本、节点 ID 和 `custom_config`。
2. 执行 `XrayR -c /etc/XrayR/config.yml --check`，再正常启动查看日志和实际监听端口。
3. 检查订阅中的客户端端口、协议、TLS / REALITY、path / serviceName 和密钥是否一致。
4. 测试用户产生少量真实代理流量，等待轮询，核对面板入账。

面板暂时不可用时保留上次可用状态；合法空用户列表会撤销用户。上报失败保留内存队列，不代表面板一定没有入账。动态倍率下的延迟补报和幂等语义见[计量说明](usage.md#流量与日志)。

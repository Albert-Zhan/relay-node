# RelayNode

[English](README-en.md)

RelayNode 授权版基于 Xray-core，与 [RelayPanel](https://github.com/Albert-Zhan/relay-panel) 配套，使用节点 API v1。节点填写授权码、面板地址、API 密钥和节点 ID，协议、端口、用户及限制由面板下发。

RelayNode 负责代理转发、用户策略、流量与在线 IP 上报；搭配 RelayPanel 可使用托管证书、访问审计、幂等计量和运行状态确认。

## 协议支持

| 协议 | 传输与安全 |
| --- | --- |
| VLESS | TCP/RAW、WebSocket、gRPC、HTTPUpgrade、XHTTP；TLS / REALITY、Vision、VLESS Encryption |
| VMess | TCP/RAW、WebSocket、gRPC、HTTPUpgrade、XHTTP；可选 TLS |
| Trojan | TCP/RAW、WebSocket、gRPC、HTTPUpgrade、XHTTP；TLS |
| Hysteria2 | QUIC / UDP + TLS，多用户认证，可选 Salamander |
| AnyTLS（可选构建） | TCP/RAW + TLS，多用户认证、连接复用、UDP-over-TCP；需 `with_anytls` |
| SS2022 | AES-128 / AES-256，多用户 TCP / UDP |

REALITY 支持 TCP/RAW、gRPC 和 XHTTP。传统 SS 多端口、TUIC、`h2/http` 传输和 `security: xtls` 不支持。具体组合与面板字段见[面板对接](docs/relaypanel.md)，HY2 的已知上游竞态见[部署前验收](docs/deployment.md#hy2-已知限制)。

## 快速开始

构建需要 Go 1.27，工具链版本以 [go.mod](https://github.com/Albert-Zhan/relay-node/blob/licensed/go.mod) 为准。运行节点无需安装 Go。先按[授权服务说明](https://github.com/Albert-Zhan/license-server)启动授权服务并获取 `$PUBLIC_KEY`。

```bash
git clone https://github.com/Albert-Zhan/relay-node.git
cd relay-node
git switch licensed
RELAY_NODE_LICENSE_URL=https://license.example.com \
RELAY_NODE_LICENSE_PUBLIC_KEY="$PUBLIC_KEY" \
bash scripts/build.sh
./dist/relay-node init
```

在面板创建节点，编辑生成的 `config.yml`：

```yaml
LicenseCode: ""
ApiHost: https://panel.example.com
ApiKey: CHANGE_ME
NodeID: 1
```

`LicenseCode` 填写授权服务签发的授权码。`ApiKey` 使用 RelayPanel 为该节点生成的独立接入密钥。普通 TLS 节点需先在面板[绑定证书](docs/certificates.md)。从旧版本迁移时，请先核对[配套升级步骤](docs/deployment.md#升级到节点-api-v1)。校验并启动节点。

```bash
./dist/relay-node -c config.yml --check
./dist/relay-node -c config.yml
```

`--check` 仅校验本地配置。在线预检与真实转发验证见[部署前验收](docs/deployment.md#部署前检查与验收)；正常启动需要授权服务和面板均可访问。多节点与可选后端参数见[配置参考](docs/configuration.md)。

## 文档

与 RelayPanel、RelayForward 一起部署时，参见[节点部署](https://github.com/Albert-Zhan/relay-infrastructure/blob/main/docs/deployment.md#4-部署-relaynode)和[中转网络](https://github.com/Albert-Zhan/relay-infrastructure/blob/main/docs/forward.md)。

| 文档 | 内容 |
| --- | --- |
| [部署说明](docs/deployment.md) | systemd、Docker、目录与备份 |
| [配置参考](docs/configuration.md) | 接入字段、多节点、进程参数、DNS 与路由 |
| [面板对接](docs/relaypanel.md) | RelayPanel 接口、协议与传输 |
| [使用说明](docs/usage.md) | 命令、配置同步、重载与停止 |
| [证书管理](docs/certificates.md) | 面板绑定、轮换与节点缓存 |
| [托管出站与分流](docs/egress.md) | 出站、网站分流、发布确认与 HTTPS 检测 |
| [Geo 资源](docs/geodata.md) | 数据来源、固定版本下载与缓存清理 |
| [部署前验收](docs/deployment.md#部署前检查与验收) | 配套能力、在线预检与已知限制 |
| [计量与运行状态](docs/reliability.md) | SQLite 队列、重试、状态确认与故障边界 |
| [故障排查](docs/troubleshooting.md) | 连接、监听、证书与计量问题 |

## 开发

```bash
bash scripts/test.sh
bash scripts/security.sh
```

代码结构、验证和发布见[贡献指南](https://github.com/Albert-Zhan/relay-node/blob/licensed/CONTRIBUTING.md)，本地调试见[模拟面板](https://github.com/Albert-Zhan/relay-node/blob/licensed/dev/README.md)。

本项目采用 [MPL-2.0](LICENSE)。感谢 XrayR、Xray-core、SSPanel-UIM 及相关依赖的维护者。

AnyTLS 使用 GPL-3.0-or-later 的 sing-anytls / sing，仅在显式启用时链接。构建、面板字段和该构建的分发说明见 [AnyTLS](docs/anytls.md)。

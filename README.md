# RelayNode

[English](README-en.md) · [快速开始](#快速开始) · [协议支持](#协议支持) · [部署与运维](#部署与运维) · [文档目录](docs/README.md) · [普通版](https://github.com/Albert-Zhan/relay-node/blob/main/README.md)

RelayNode 在一台主机上用一个进程运行一个或多个节点。[RelayPanel](https://github.com/Albert-Zhan/relay-panel) 分配节点并下发协议、端口、用户和路由。Xray-core 统一执行转发、限速、审计和计量，[AnyTLS](docs/anytls.md) 由 sing-box 接入。节点向面板上报流量、在线 IP 和运行状态。

**授权版（`licensed`）** 每个进程使用一组[机器凭据](docs/configuration.md#最小配置)和一个 [LicenseCode](docs/licensing.md)。

## 快速开始

在 [RelayPanel 创建节点并分配给机器](https://github.com/Albert-Zhan/relay-panel/blob/main/README.md#节点接入)。Trojan、Hysteria2、AnyTLS 以及开启普通 TLS 的 VMess / VLESS 需要在面板[绑定证书](docs/certificates.md)。REALITY 和 SS2022 无需绑定。

### 1. 准备 Linux 二进制文件

**已有发行包时**，选择授权版对应的架构，amd64 使用 `relay-node-linux-64.zip`，arm64 使用 `relay-node-linux-arm64-v8a.zip`。校验文件摘要后解压，进入包含 `relay-node` 和 `config.yml` 的目录，直接前往第 2 步。

**从源码构建时**，需要 Git、Bash 和 [Go 1.27](https://github.com/Albert-Zhan/relay-node/blob/licensed/go.mod)。按[授权构建说明](docs/licensing.md#构建)准备公钥 `PUBLIC_KEY` 和授权服务地址。

```bash
git clone --branch licensed https://github.com/Albert-Zhan/relay-node.git
cd relay-node
export RELAY_NODE_LICENSE_URL=https://license.example.com
export RELAY_NODE_LICENSE_PUBLIC_KEY="$PUBLIC_KEY"
bash scripts/build.sh
cd dist
./relay-node init
```

`init` 在当前目录生成最小配置，已有文件不会被覆盖。后续命令均在二进制文件所在目录执行。

### 2. 填写接入配置

运行 `./relay-node version` 核对版本。编辑 `config.yml`，用实际接入信息替换示例值。

```yaml
LicenseCode: "REPLACE_WITH_LICENSE_CODE"
ApiHost: https://node.example.com
MachineID: 1
MachineToken: "REPLACE_WITH_MACHINE_TOKEN"
```

- `ApiHost` 填面板节点 API 的 HTTPS 根地址，不附加 `/api/node/v1`。仅本机回环地址允许使用 HTTP。
- 请面板所有者从「节点管理 → 机器管理」复制接入配置。令牌只显示一次，请保存到加密 Vault，并确认运行账户拥有配置文件及 `0600` 权限。

### 3. 校验、预检并启动

按顺序执行，每一步成功后再继续。**在线预检前，先停止使用同一 `StateDir` 的实例。** 使用实际运行账户和持久目录执行预检。

```bash
./relay-node -c config.yml --check &&
  ./relay-node -c config.yml --preflight &&
  ./relay-node -c config.yml
```

| 阶段 | 检查内容 |
| --- | --- |
| `--check` | 离线校验配置，仅检查授权码格式，无需联网 |
| `--preflight` | 检查进程授权、面板鉴权、下发配置、证书、规则、Geo 资源和 SQLite 队列。会写入本地目录，不监听业务端口 |
| 前台运行 | 在面板核对监听状态和已应用的用户权限。用有权限的客户端实际连接，再核对流量入账和待报批次 |

## 协议支持

| 协议 | 传输 | 安全与功能 |
| --- | --- | --- |
| VLESS | TCP/RAW、WebSocket、gRPC、HTTPUpgrade、XHTTP | TLS、REALITY、Vision、VLESS Encryption，具体组合见[配置说明](docs/relaypanel.md#relaypanel-的-vless-扩展) |
| VMess | TCP/RAW、WebSocket、gRPC、HTTPUpgrade、XHTTP | 可选 TLS |
| Trojan | TCP/RAW、WebSocket、gRPC、HTTPUpgrade、XHTTP | 必须使用 TLS |
| Hysteria2 | QUIC / UDP | TLS、多用户认证、可选 Salamander |
| AnyTLS | TCP/RAW | TLS、连接复用、UDP-over-TCP |
| SS2022 | TCP / UDP | AES-128 或 AES-256，多用户 |

REALITY 仅支持 TCP/RAW、gRPC 和 XHTTP。当前不支持传统多端口 Shadowsocks、TUIC、`h2/http` 传输和 `security: xtls`。使用 Hysteria2 前请查看[上游 UDP 并发关闭的已知问题](docs/deployment.md#hy2-已知限制)。

## 部署与运维

- **长期运行**可选 [systemd](docs/deployment.md#systemd) 或 [Docker Compose](docs/deployment.md#docker-compose)。持久保存[队列、证书和 Geo 缓存](docs/deployment.md#持久化与备份)。默认队列目录为配置文件旁的 `data/`。
- **升级或迁移**时按[升级与回退](docs/deployment.md#升级与回退)核对接入凭据、队列和恢复条件。
- **排查连接问题**时，先核对[运行状态与应用确认](docs/reliability.md#状态与应用确认)，再按[故障排查](docs/troubleshooting.md)检查面板连接、证书和监听。搭配中转入口时参见 [RelayForward 部署](https://github.com/Albert-Zhan/relay-infrastructure/blob/main/docs/forward.md)。

## 开发与许可

在源码根目录运行 `bash scripts/test.sh` 和 `bash scripts/security.sh`。参见[贡献指南](https://github.com/Albert-Zhan/relay-node/blob/licensed/CONTRIBUTING.md)和[模拟面板](https://github.com/Albert-Zhan/relay-node/blob/licensed/dev/README.md)。

项目采用 [MPL-2.0](LICENSE)。感谢 XrayR、Xray-core 和 SSPanel-UIM 的维护者。节点程序默认链接 GPL-3.0-or-later 的 sing-box、sing-anytls 和 sing，发布前请查看[依赖许可](licenses/README.md)和[分发说明](docs/anytls.md#依赖与分发)。

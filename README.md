# RelayNode

[English](README-en.md) · [快速开始](#快速开始) · [协议支持](#协议支持) · [部署与运维](#部署与运维) · [文档目录](docs/README.md) · [授权版](https://github.com/Albert-Zhan/relay-node/blob/licensed/README.md)

RelayNode 是 [RelayPanel](https://github.com/Albert-Zhan/relay-panel) 的节点服务。它通过节点 API v1 获取协议、端口、用户权限与路由规则，使用 Xray-core 统一转发，可通过 sing-box 接入 AnyTLS，执行限速和访问审计，并向面板上报流量、在线 IP 和实际运行状态。

**普通版（`main`）** 可填写面板地址、节点密钥和节点 ID，也可使用[机器模式](docs/configuration.md#机器模式)自动同步多个节点。配置中请省略 `LicenseCode`。两种版本均提供可选的 [AnyTLS 构建](docs/anytls.md)。

## 快速开始

在 [RelayPanel 创建节点](https://github.com/Albert-Zhan/relay-panel/blob/main/README.md#节点接入)。Trojan、Hysteria2、AnyTLS 以及开启普通 TLS 的 VMess / VLESS 需要在面板[绑定证书](docs/certificates.md)。REALITY 和 SS2022 无需绑定。

### 1. 准备 Linux 二进制文件

**已有发行包时**，选择普通版对应的架构，amd64 使用 `relay-node-linux-64.zip`，arm64 使用 `relay-node-linux-arm64-v8a.zip`。AnyTLS 包以 `-anytls.zip` 结尾。校验文件摘要后解压，进入包含 `relay-node` 和 `config.yml` 的目录，直接前往第 2 步。

**从源码构建时**，需要 Git、Bash 和 [Go 1.27](https://github.com/Albert-Zhan/relay-node/blob/main/go.mod)。运行已编译的节点无需安装 Go。要启用 AnyTLS，将构建命令换成 `BUILD_TAGS=with_anytls bash scripts/build.sh`。

```bash
git clone --branch main https://github.com/Albert-Zhan/relay-node.git
cd relay-node
bash scripts/build.sh
cd dist
./relay-node init
```

`init` 在当前目录生成最小配置，已有文件不会被覆盖。后续命令均在二进制文件所在目录执行。

### 2. 填写接入配置

运行 `./relay-node version` 核对版本。部署 AnyTLS 时，确认输出包含 `anytls=true`。编辑 `config.yml`，用实际接入信息替换示例值。

```yaml
ApiHost: https://node.example.com
ApiKey: CHANGE_ME
NodeID: 1
```

- `ApiHost` 填面板节点 API 的 HTTPS 根地址，不附加 `/api/node/v1`。仅本机回环地址允许使用 HTTP。
- `ApiKey` 和 `NodeID` 从面板同一条节点记录复制。请用 `chmod 600 config.yml` 限制文件读取权限，确保运行账户是文件所有者。接入多个节点时使用 [`Nodes` 列表](docs/configuration.md#多节点)。

### 3. 校验、预检并启动

按顺序执行，每一步成功后再继续。**在线预检前，先停止使用同一 `StateDir` 的实例。** 使用实际运行账户和持久目录执行预检。

```bash
./relay-node -c config.yml --check &&
  ./relay-node -c config.yml --preflight &&
  ./relay-node -c config.yml
```

| 阶段 | 检查内容 |
| --- | --- |
| `--check` | 离线校验配置，无需连接外部服务 |
| `--preflight` | 检查面板鉴权、下发配置、证书、规则、Geo 资源和 SQLite 队列。会写入本地目录，不监听业务端口 |
| 前台运行 | 在面板核对监听状态和已应用的用户权限。用有权限的客户端实际连接，再核对流量入账和待报批次 |

## 协议支持

| 协议 | 传输 | 安全与功能 |
| --- | --- | --- |
| VLESS | TCP/RAW、WebSocket、gRPC、HTTPUpgrade、XHTTP | TLS、REALITY、Vision、VLESS Encryption，具体组合见[配置说明](docs/relaypanel.md#relaypanel-的-vless-扩展) |
| VMess | TCP/RAW、WebSocket、gRPC、HTTPUpgrade、XHTTP | 可选 TLS |
| Trojan | TCP/RAW、WebSocket、gRPC、HTTPUpgrade、XHTTP | 必须使用 TLS |
| Hysteria2 | QUIC / UDP | TLS、多用户认证、可选 Salamander |
| AnyTLS | TCP/RAW | TLS、连接复用、UDP-over-TCP，需 `with_anytls` 构建 |
| SS2022 | TCP / UDP | AES-128 或 AES-256，多用户 |

REALITY 仅支持 TCP/RAW、gRPC 和 XHTTP。当前不支持传统多端口 Shadowsocks、TUIC、`h2/http` 传输和 `security: xtls`。使用 Hysteria2 前请查看[上游 UDP 并发关闭的已知问题](docs/deployment.md#hy2-已知限制)。

## 部署与运维

- **长期运行**可选 [systemd](docs/deployment.md#systemd) 或 [Docker Compose](docs/deployment.md#docker-compose)。持久保存[队列、证书和 Geo 缓存](docs/deployment.md#持久化与备份)。默认队列目录为配置文件旁的 `data/`。
- **升级旧节点**前，先确认待报流量和审计已清空，保留配置与 SQLite 状态。旧版 `/mod_mu` 和本地 `Backend.CertConfig` 已移除，按[节点 API v1 升级步骤](docs/deployment.md#升级到节点-api-v1)同步更新面板与节点。
- **排查连接问题**时，先核对[运行状态与应用确认](docs/reliability.md#状态与应用确认)，再按[故障排查](docs/troubleshooting.md)检查面板连接、证书和监听。搭配中转入口时参见 [RelayForward 部署](https://github.com/Albert-Zhan/relay-infrastructure/blob/main/docs/forward.md)。

## 开发与许可

在源码根目录运行 `bash scripts/test.sh` 和 `bash scripts/security.sh`。参见[贡献指南](https://github.com/Albert-Zhan/relay-node/blob/main/CONTRIBUTING.md)和[模拟面板](https://github.com/Albert-Zhan/relay-node/blob/main/dev/README.md)。

项目采用 [MPL-2.0](LICENSE)。感谢 XrayR、Xray-core 和 SSPanel-UIM 的维护者。启用 AnyTLS 时会链接 GPL-3.0-or-later 的 sing-box、sing-anytls 和 sing，发布前请查看[依赖许可](licenses/README.md)和[分发说明](docs/anytls.md#依赖与分发)。

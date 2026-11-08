# RelayNode

[English](README-en.md)

基于 Xray-core 的节点后端。节点只需填写面板地址、API 密钥和节点 ID；协议、监听端口、传输、用户和限制由面板下发，后端负责运行代理服务并上报流量与在线 IP。

项目处于开发阶段，尚未正式发布。推荐搭配 [RelayPanel](https://github.com/Albert-Zhan/relay-panel/blob/main/README.md)，统一管理节点、用户、套餐、订阅、支付和证书；也适配 **SSPanel-UIM WebAPI**。两者使用相同的三字段接入配置，具体差异见 [面板对接](docs/sspanel.md)。

配合 RelayPanel 可使用幂等流量计费、时段倍率、运行与权限应用确认、托管证书和访问审计。配置同步、网络上报与本地持久化独立运行，详见[可靠性说明](docs/reliability.md)。

## 协议支持

| 协议       | 传输与安全                                                                                 |
| ---------- | ------------------------------------------------------------------------------------------ |
| SS2022     | AES-128 / AES-256，多用户 TCP / UDP                                                        |
| VMess      | TCP/RAW、WebSocket、gRPC、HTTPUpgrade、XHTTP；可选 TLS                                     |
| Trojan     | TCP/RAW、WebSocket、gRPC、HTTPUpgrade、XHTTP；TLS                                          |
| VLESS 扩展 | TCP/RAW、WebSocket、gRPC、HTTPUpgrade、XHTTP；TLS / REALITY、Vision、可选 VLESS Encryption |

REALITY 支持 TCP/RAW、gRPC 和 XHTTP。普通 Vision 使用 TCP/RAW + TLS/REALITY；启用 VLESS Encryption 后也可用于其他已支持传输。VLESS 客户端导出支持 XUDP 和 Vision UDP443 变体。

VLESS / REALITY、XHTTP 模式和 VLESS Encryption 使用本项目的自定义面板扩展。RelayPanel 提供对应配置表单、客户端导出与[订阅](https://github.com/Albert-Zhan/relay-panel/blob/main/docs/subscriptions.md)；使用 SSPanel-UIM 时需核对面板下发字段和客户端配置，见[面板对接](docs/sspanel.md)。

不支持传统 SS 多端口、TUIC、`h2/http` 传输和 `security: xtls`。

## 构建与运行

构建环境使用 [go.mod](https://github.com/Albert-Zhan/relay-node/blob/main/go.mod) 指定的 Go 工具链，运行节点无需安装 Go。

Go 模块为 `github.com/Albert-Zhan/relay-node`。构建产物与运行命令使用 `relay-node`，下文命令对应源码构建的 `dist/relay-node`。

本地 ACME DNS 验证支持阿里云、Cloudflare 和 DNSPod，详见[部署说明](docs/deployment.md)。

```bash
git clone https://github.com/Albert-Zhan/relay-node.git
cd relay-node
bash scripts/build.sh
./dist/relay-node init
```

编辑生成的 `config.yml`：

```yaml
ApiHost: https://panel.example.com
ApiKey: CHANGE_ME
NodeID: 1
```

| 字段      | 说明                                                            |
| --------- | --------------------------------------------------------------- |
| `ApiHost` | 面板根地址，必须是 HTTP(S) URL，不填写订阅或后台页面地址        |
| `ApiKey`  | SSPanel 的 WebAPI `muKey`；RelayPanel 使用该节点的独立接入密钥 |
| `NodeID`  | 面板中的节点 ID，必须是正整数                                   |

在面板中设置协议、监听端口和传输，再运行：

```bash
./dist/relay-node -c config.yml --check
./dist/relay-node -c config.yml
```

`--check` 检查本地配置和基础核心设置，不访问面板、不启动监听。正常启动时再读取并校验面板配置、用户和证书。

普通 TLS 节点默认读取配置文件旁的 `certs/<NodeID>/fullchain.pem` 和 `privkey.pem`。使用 RelayPanel 时，可在面板绑定托管证书，由面板签发、续期，节点自动下载并缓存；未下发证书扩展时继续使用本地文件。REALITY、SS2022 和未启用 TLS 的节点不需要这组证书。详见[证书管理](docs/certificates.md)。

多个节点使用 `Nodes` 列表；可选后端设置可通过 `relay-node init --full --output backend.yml` 查看。已有配置文件不会被初始化命令覆盖，详见[配置参考](docs/configuration.md)。

## 部署与配置

源码目录也可使用 Docker Compose：

```bash
mkdir -p node
docker compose build
docker compose run --rm relay-node init
# 编辑 node/config.yml；普通 TLS 选择面板托管或放入本地证书
docker compose run --rm relay-node --check
docker compose up -d --no-build
```

Compose 使用 Linux host 网络，配置与证书保存在 `node/`；详细权限、持久化和面板部署见[部署说明](docs/deployment.md)。

| 文档                                | 内容                                               |
| ----------------------------------- | -------------------------------------------------- |
| [部署说明](docs/deployment.md)      | 源码构建、systemd、Docker、数据与备份              |
| [配置参考](docs/configuration.md)   | 多节点、Backend、证书、DNS、路由和相对路径         |
| [面板对接](docs/sspanel.md)         | RelayPanel 与 SSPanel-UIM、WebAPI、协议参数与扩展 |
| [使用说明](docs/usage.md)           | 命令、重载、停用恢复、计量与重试                   |
| [故障排查](docs/troubleshooting.md) | 接口、证书、监听和流量诊断                         |
| [证书管理](docs/certificates.md)    | 面板托管、本地文件与续期                           |

首次启动需要面板可访问。流量批次默认持久化到本机 SQLite，RelayPanel 支持幂等计量和运行状态确认；重载和入站重建会中断现有连接，详见[可靠性说明](docs/reliability.md)。

## 开发与维护

```bash
bash scripts/test.sh
bash scripts/security.sh
```

[维护指南](https://github.com/Albert-Zhan/relay-node/blob/main/CONTRIBUTING.md)介绍代码结构、测试和发布流程；[本地模拟面板](https://github.com/Albert-Zhan/relay-node/blob/main/dev/README.md)用于交互调试；[安全基线](security/README.md)记录依赖扫描及已知风险的处理方式。

[RelayPanel](https://github.com/Albert-Zhan/relay-panel) 在独立仓库维护，包含自己的 Go module、前端依赖、部署与验证流程。

本项目采用 [MPL-2.0](LICENSE)。感谢 XrayR、Xray-core、SSPanel-UIM 及相关依赖的维护者。

# XrayR

[English](README-en.md)

基于 Xray-core 的 SSPanel 节点后端。节点只需填写面板地址、API 密钥和节点 ID；协议、监听端口、传输、用户和限制由面板下发，后端负责运行代理服务并上报流量与在线 IP。

对接 SSPanel 官方 master WebAPI，也可使用仓库内独立开发的 [Panel Admin](https://github.com/Albert-Zhan/xrayR/tree/dev/panel-admin)。

访问规则支持 panel-admin 下发的域名、IP/CIDR、正则与拦截/仅记录动作，持久保存并上报聚合命中日志，支持积压/省略状态与面板保留策略。配置与边界见[访问审计](panel-admin/docs/detection.md)。

配置同步、上报和审计落盘独立运行；Panel Admin 可查看用户权限应用状态。停用用户、到期、流量耗尽或轮换凭据，在节点成功同步后取消旧凭据的活动连接，详见[可靠性说明](docs/reliability.md)。

## 协议支持

| 协议 | 传输与安全 |
| --- | --- |
| SS2022 | AES-128 / AES-256，多用户 TCP / UDP |
| VMess | TCP/RAW、WebSocket、gRPC、HTTPUpgrade、XHTTP；可选 TLS |
| Trojan | TCP/RAW、WebSocket、gRPC、HTTPUpgrade、XHTTP；TLS |
| VLESS 扩展 | TCP/RAW、WebSocket、gRPC、HTTPUpgrade、XHTTP；TLS / REALITY、Vision、可选 VLESS Encryption |

REALITY 支持 TCP/RAW、gRPC 和 XHTTP。普通 Vision 使用 TCP/RAW + TLS/REALITY；启用 VLESS Encryption 后也可用于其他已支持传输。VLESS 客户端导出支持 XUDP 和 Vision UDP443 变体。

VLESS / REALITY、XHTTP 模式和 VLESS Encryption 使用本项目的自定义面板扩展，面板、后端和客户端配置需匹配，见 [SSPanel 对接](docs/sspanel.md)。Panel Admin 已提供相应表单、客户端导出与[令牌授权订阅](panel-admin/docs/subscriptions.md)，并包含[官网与用户门户](panel-admin/docs/portal.md)，支持注册、独立用户登录和个人订阅管理。

传统 SS 多端口、TUIC 暂未支持。旧 `h2/http` 传输和 `security: xtls` 不支持，启动时会提示调整配置。

## 构建与运行

构建环境使用 [go.mod](https://github.com/Albert-Zhan/xrayR/blob/dev/go.mod) 指定的 Go 工具链，运行节点无需安装 Go。

```bash
git clone --branch dev https://github.com/Albert-Zhan/xrayR.git
cd xrayR
bash scripts/build.sh
./dist/XrayR init
```

编辑生成的 `config.yml`：

```yaml
ApiHost: https://panel.example.com
ApiKey: CHANGE_ME
NodeID: 1
```

| 字段 | 说明 |
| --- | --- |
| `ApiHost` | 面板根地址，必须是 HTTP(S) URL，不填写订阅或后台页面地址 |
| `ApiKey` | SSPanel 的 WebAPI `muKey`；Panel Admin 使用该节点的独立接入密钥 |
| `NodeID` | 面板中的节点 ID，必须是正整数 |

在面板中设置协议、监听端口和传输，再运行：

```bash
./dist/XrayR -c config.yml --check
./dist/XrayR -c config.yml
```

`--check` 检查本地配置和基础核心设置，不访问面板、不启动监听。正常启动时再读取并校验面板配置、用户和证书。

普通 TLS 节点默认读取配置文件旁的 `certs/<NodeID>/fullchain.pem` 和 `privkey.pem`。使用 Panel Admin 时，可在面板绑定托管证书，由面板签发、续期，节点自动下载并缓存；未下发证书扩展时继续使用本地文件。REALITY、SS2022 和未启用 TLS 的节点不需要这组证书。详见[证书管理](docs/certificates.md)。

多个节点使用 `Nodes` 列表；可选后端设置可通过 `XrayR init --full --output backend.yml` 查看。已有配置文件不会被初始化命令覆盖，详见[配置参考](docs/configuration.md)。

## 部署与配置

源码目录也可使用 Docker Compose：

```bash
mkdir -p node
docker compose build
docker compose run --rm xrayr init
# 编辑 node/config.yml；普通 TLS 选择面板托管或放入本地证书
docker compose run --rm xrayr --check
docker compose up -d --no-build
```

Compose 使用 Linux host 网络，配置与证书保存在 `node/`；详细权限、镜像更新和面板部署见[部署说明](docs/deployment.md)。

| 文档 | 内容 |
| --- | --- |
| [部署说明](docs/deployment.md) | 发行包、源码构建、systemd、Docker、更新与回退 |
| [配置参考](docs/configuration.md) | 多节点、Backend、证书、DNS、路由和相对路径 |
| [SSPanel 对接](docs/sspanel.md) | WebAPI、节点类型、协议参数与自定义扩展 |
| [使用说明](docs/usage.md) | 命令、重载、停用恢复、计量与重试 |
| [故障排查](docs/troubleshooting.md) | 接口、证书、监听和流量诊断 |
| [配置迁移](docs/migration.md) | 从旧配置升级的步骤 |

首次启动需要面板可访问。流量批次默认持久化到本机 SQLite，panel-admin 支持幂等计量和运行状态确认；重载和入站重建会中断现有连接，详见[可靠性说明](docs/reliability.md)。

## 开发与维护

```bash
bash scripts/test.sh
go test -tags=dns_light -timeout 3m ./...
bash scripts/security.sh
```

[维护指南](https://github.com/Albert-Zhan/xrayR/blob/dev/CONTRIBUTING.md)介绍代码结构、测试和发布流程；[本地模拟面板](https://github.com/Albert-Zhan/xrayR/blob/dev/dev/README.md)用于交互调试；[安全基线](security/README.md)记录依赖扫描及已知风险的处理方式。

`panel-admin/` 使用独立的 Go module、前端依赖和部署流程，其验证命令见 [Panel Admin README](https://github.com/Albert-Zhan/xrayR/blob/dev/panel-admin/README.md)。

本项目采用 [MPL-2.0](LICENSE)。感谢 XrayR、Xray-core、SSPanel-UIM 及相关依赖的维护者。

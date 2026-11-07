# XrayR for SSPanel

[English](README-en.md) · [文档目录](docs/README.md)

[Panel Admin 管理后台](https://github.com/Albert-Zhan/xrayR/tree/dev/panel-admin)：独立的 Go / React 管理面板，可管理节点、用户和限制，并通过兼容接口对接本后端。部署与配置见其 README。

基于 Xray-core 的 SSPanel 节点后端。填写面板地址、WebAPI 密钥和节点 ID，程序从面板读取协议、监听端口、传输、用户与限速，并回报流量和在线 IP。

本分支仅支持 SSPanel，按官方 `master` WebAPI 实现。这次重构使用新的配置格式，旧配置请按[迁移说明](docs/migration.md)调整。

| SSPanel 节点类型 | 本版支持情况 |
| --- | --- |
| SS2022，`sort=1` | AES-128 / AES-256，多用户 TCP / UDP |
| VMess，`sort=11` | TCP、WebSocket、gRPC、HTTPUpgrade；按面板选择 TLS |
| VLESS 扩展，`sort=11` | TCP/RAW、WS、gRPC、HTTPUpgrade、XHTTP；TLS / REALITY、Vision、可选 VLESS Encryption |
| Trojan，`sort=14` | TCP、WebSocket、gRPC，TLS |
| 传统 SS，`sort=0` | 多端口支持暂缓，启动时明确报错 |
| TUIC，`sort=2` | 暂缓，启动时明确报错 |

旧 `h2/http` 传输会给出迁移提示并拒绝启动。VLESS / REALITY、XHTTP 是额外兼容能力，需要面板订阅端也支持，见[SSPanel 对接](docs/sspanel.md)。

## 快速运行

使用 [go.mod](https://github.com/Albert-Zhan/xrayR/blob/dev/go.mod) 声明的工具链构建：

```bash
git clone --branch dev https://github.com/Albert-Zhan/xrayR.git
cd xrayR
bash scripts/build.sh
./dist/XrayR init
```

编辑生成的 `config.yml`，只需填写：

```yaml
ApiHost: https://panel.example.com
ApiKey: CHANGE_ME
NodeID: 1
```

SSPanel 中配置节点协议、实际监听端口和传输。TLS 节点默认从配置文件旁的 `certs/<NodeID>/fullchain.pem` 与 `privkey.pem` 读取证书；SS2022 和普通非 TLS VMess 不需要这些文件。

```bash
./dist/XrayR -c config.yml --check
./dist/XrayR -c config.yml
```

`--check` 仅检查本地配置和基础核心设置，不访问面板。正常启动才校验面板下发的节点、用户、协议和证书。

## 使用与维护

| 文档 | 内容 |
| --- | --- |
| [部署说明](docs/deployment.md) | 源码、发行包、systemd、Docker、更新与回退 |
| [配置参考](docs/configuration.md) | 三字段配置、多节点、可选 Backend、证书与相对路径 |
| [SSPanel 对接](docs/sspanel.md) | WebAPI 开启方式、协议 JSON、支持边界 |
| [使用说明](docs/usage.md) | 命令、重载、上报、连接与节点停用 |
| [旧版迁移](docs/migration.md) | 新旧配置对应关系和升级顺序 |
| [故障排查](docs/troubleshooting.md) | 接口、证书、监听和计量诊断 |

开发测试见[维护指南](https://github.com/Albert-Zhan/xrayR/blob/dev/CONTRIBUTING.md)和[本地模拟面板](https://github.com/Albert-Zhan/xrayR/blob/dev/dev/README.md)。[安全基线](security/README.md)记录已知依赖风险。

首次启动需要面板可访问；流量重试队列在内存中。配置重载和节点重建会中断连接。上线前应完成真实客户端转发与面板计量验证。

本项目使用 [MPL-2.0](LICENSE)。感谢 XrayR、Xray-core、SSPanel-UIM 及相关依赖的维护者。

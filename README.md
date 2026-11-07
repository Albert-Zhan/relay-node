# XrayR

[![CI](https://github.com/Albert-Zhan/xrayR/actions/workflows/ci.yml/badge.svg)](https://github.com/Albert-Zhan/xrayR/actions/workflows/ci.yml)
[English](README-en.md) · [文档目录](docs/README.md)

基于 [XrayR-project/XrayR](https://github.com/XrayR-project/XrayR) 的独立维护版本，通过 Xray-core 对接面板和代理节点。一个进程可以管理多个节点，提供用户同步、流量上报、节点与用户限速、在线 IP 限制、规则拦截和证书管理。

本仓库的维护改动在 `dev` 分支验证。部署时应使用与所读文档相同的分支或发行版本；上游的一键脚本安装的是上游版本。

## 从哪里开始

| 任务 | 文档 |
| --- | --- |
| 第一次运行、查看命令、更新配置 | [使用说明](docs/usage.md) |
| 源码构建、发行包、systemd、Docker、升级与备份 | [部署说明](docs/deployment.md) |
| 主配置、面板连接、节点、证书、限速、Redis | [配置参考](docs/configuration.md) |
| SSPanel 后台与节点配置、WS / gRPC / REALITY / SS2022 | [SSPanel 对接](docs/sspanel.md) |
| 节点离线、用户无法连接、证书和上报错误 | [故障排查](docs/troubleshooting.md) |
| 开发环境、测试和发布流程 | [维护指南（源码仓库）](https://github.com/Albert-Zhan/xrayR/blob/dev/CONTRIBUTING.md) |
| 漏洞扫描与已有匹配 | [安全检查说明](security/README.md) |

## 快速运行

安装 [go.mod 声明的 Go 工具链](https://github.com/Albert-Zhan/xrayR/blob/dev/go.mod)，从仓库根目录运行：

```bash
git clone --branch dev https://github.com/Albert-Zhan/xrayR.git
cd xrayR
bash scripts/build.sh
./dist/XrayR init
```

编辑 `config.yml`，填写实际面板地址、API 密钥、节点 ID 和协议。TLS 节点还需准备证书配置；SSPanel 的监听端口和传输参数在面板的 `custom_config` 中填写。

默认只生成 SSPanel + TLS 的必要字段，监听 IP、超时、限速和 Redis 等高级项可省略。也可以按场景生成：

```bash
./dist/XrayR init --profile sspanel-ss2022 --output ss.yml
./dist/XrayR init --profile sspanel-reality --output reality.yml
```

REALITY 配置会自动生成私钥和 Short ID，并显示供面板订阅使用的公钥。命令不会覆盖已有配置。完整参数保留在 [config.full.yml.example](release/config/config.full.yml.example)，初始化步骤见[使用说明](docs/usage.md#生成配置)。

```bash
./dist/XrayR -c ./config.yml --check
./dist/XrayR -c ./config.yml
```

`--check` 只校验本地配置及已引用的核心配置文件，不访问面板、不申请受控节点证书、不打开节点监听端口。面板数据、受控节点的证书配对和端口可用性仍在启动时验证。

无需真实面板的本地调试见 [开发环境（源码仓库）](https://github.com/Albert-Zhan/xrayR/blob/dev/dev/README.md)。

## 支持范围

- 面板适配器：`SSpanel`、`NewV2board` / `V2board`、`PMpanel`、`Proxypanel`、`V2RaySocks`、`GoV2Panel`、`BunPanel`。
- 代理协议：VMess、VLESS、Trojan、Shadowsocks，包括 SS2022 AES-128/256 多用户模式；保留 `Shadowsocks-Plugin` 兼容路径。
- 传输入口：TCP、WebSocket、gRPC、HTTPUpgrade、XHTTP / SplitHTTP；具体参数取决于适配器和固定核心。
- 部署与持续构建重点：Linux amd64、arm64。发行工作流还列有其他交叉编译目标，详见实际发行产物。

面板提供某种协议或统计接口，并不表示本后端实现了全部对应功能。各适配器的上报差异见[配置参考](docs/configuration.md#面板适配器)。

## 运行前需要了解

本地 `SpeedLimit: 0` / `DeviceLimit: 0` 表示不覆盖面板限制；最终有效限制为零时才表示不限。默认 Freedom 出站阻断私网、回环目标，确需访问内网时按[配置说明](docs/configuration.md#节点控制器)显式放行。

配置重载和节点重建会中断已有连接。未确认流量保存在内存，崩溃可能丢失，模糊的 HTTP 投递结果也可能造成重复计费。证书更新、Redis 故障策略和计量边界详见[使用说明](docs/usage.md)。

## 来源与许可证

感谢 XrayR-project、Project X、V2Fly 及相关面板项目。项目采用 [Mozilla Public License 2.0](LICENSE)，保留原始来源和贡献记录。

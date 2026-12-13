# RelayNode 授权版文档

[项目首页](../README.md) · [English](../README-en.md) · [协议支持](../README.md#协议支持) · [部署前验收](deployment.md#部署前检查与验收)

## 首次部署

1. 在 RelayPanel [创建节点](https://github.com/Albert-Zhan/relay-panel/blob/main/README.md#节点接入)，核对[协议与传输](relaypanel.md#协议范围)并按需[绑定证书](certificates.md)。向[授权服务](https://github.com/Albert-Zhan/license-server)登记面板 IP，取得授权码。
2. 按[快速开始](../README.md#快速开始)准备程序并填写[最小配置](../release/config/config.yml.example)。使用 [AnyTLS](anytls.md) 时，先确认 `relay-node version` 包含 `anytls=true`。
3. 完成[离线检查与在线预检](deployment.md#部署前检查与验收)，前台运行并用真实客户端验证连接和计量。切换到 [systemd](deployment.md#systemd) 或 [Docker Compose](deployment.md#docker-compose) 前先停止前台实例。

## 配置与维护

| 任务 | 操作指南 |
| --- | --- |
| 调整本地配置 | [配置参考](configuration.md) · [完整示例](../release/config/config.full.yml.example) · [单进程多节点](configuration.md#多节点) · [状态目录](configuration.md#流量状态目录) |
| 对接面板 | [节点 API v1](relaypanel.md#节点-api-v1) · [限速与来源 IP](configuration.md#面板限速与来源-ip-限制) · [同步与重载](usage.md#配置更新) |
| 管理线路和规则 | [托管出站与分流](egress.md) · [Geo 资源与缓存](geodata.md) · [BitTorrent 与 Tracker 审计](bittorrent.md) |
| 检查用量和在线设备 | [本地队列](reliability.md#本地队列) · [面板计量](reliability.md#面板计量) · [在线记录](reliability.md#在线记录) · [设备租约](reliability.md#配置切换与设备租约) |
| 升级或迁移 | [命令与日志](usage.md) · [持久化与备份](deployment.md#持久化与备份) · [旧版 API 迁移](deployment.md#升级到节点-api-v1) · [配套部署](https://github.com/Albert-Zhan/relay-infrastructure/blob/main/docs/deployment.md#4-部署-relaynode) |

## 故障排查

| 现象 | 优先检查 |
| --- | --- |
| 离线校验通过，在线授权失败 | [授权码、签名公钥与面板 IP 绑定](configuration.md#面板地址与授权) · [启动错误](troubleshooting.md#配置与启动) |
| 无法启动或连不上面板 | [配置与端口](troubleshooting.md#配置与启动) · [面板鉴权和返回码](troubleshooting.md#面板连接) |
| 已同步但客户端无法连接 | [实际应用状态](reliability.md#状态与应用确认) · [证书轮换与缓存](certificates.md#更新与失败) · [客户端连接](troubleshooting.md#客户端连接) |
| 流量迟迟没有入账 | [待报批次与重试](reliability.md#故障与数据保留) · [限速与计量排查](troubleshooting.md#限速来源-ip-与计量) |
| Hysteria2 并发关闭异常 | [HY2 已知限制](deployment.md#hy2-已知限制) |

分享日志前请移除授权码、节点密钥、用户凭据和私钥。更多问题见[故障排查](troubleshooting.md)。

## 开发与发布

[贡献指南](https://github.com/Albert-Zhan/relay-node/blob/licensed/CONTRIBUTING.md) · [本地模拟面板](https://github.com/Albert-Zhan/relay-node/blob/licensed/dev/README.md) · [漏洞检查](../security/README.md) · [AnyTLS 依赖与分发](anytls.md#依赖与分发)

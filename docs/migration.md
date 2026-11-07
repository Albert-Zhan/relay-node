# 旧版迁移

[文档目录](README.md) · [配置参考](configuration.md)

本次为 SSPanel 专用配置重构，旧格式不能直接加载。先备份旧配置、二进制、证书和服务文件，再生成新配置；初始化命令不会覆盖已有文件。

```bash
XrayR init --output config.new.yml
```

| 旧配置 / 用法 | 新版处理 |
| --- | --- |
| `PanelType` | 删除；只支持 SSPanel，其他面板适配已移除 |
| `Nodes[].ApiConfig.ApiHost/ApiKey/NodeID` | 单节点移到顶层；多节点直接放在各 `Nodes[]` 项中 |
| `NodeType`、`EnableVless`、`VlessFlow` | 不再在本地选择；根据面板 `sort` 和 `custom_config` 识别 |
| `ControllerConfig` | 必要的机器设置移到顶层 `Backend`，默认值不必复制 |
| `ApiConfig.Timeout` | `Backend.RequestTimeout` |
| `ApiConfig.RuleListPath` | `Backend.RuleListPath` |
| 本地 `SpeedLimit` / `DeviceLimit` 覆盖 | 移除，使用面板实际返回的限制；已有自动限速和 Redis 后端设置仍可使用 |
| 本地 REALITY 开关、私钥和参数 | 移到支持相应订阅的面板 `custom_config`；本地不再提供独立覆盖 |
| `DisableCustomConfig` 与旧 server 字符串 | 不再支持；按 master 的 `sort/custom_config` 填写 |
| `init --profile ...` | 改为 `init`，高级参考用 `init --full` |
| 传统 SS / TUIC | 本版暂缓，明确报错，不把它们当成其他协议启动 |
| 旧 `h2/http` | 明确提示迁移；同步调整面板、订阅和客户端 |
| 相对文件路径 | 相对于主配置目录，需核对原先依赖工作目录的配置 |

最小示例：

```yaml
ApiHost: https://panel.example.com
ApiKey: CHANGE_ME
NodeID: 1
```

TLS 默认改为读取配置旁 `certs/1/fullchain.pem` 和 `certs/1/privkey.pem`。可以复制已有证书到该位置，或在 `Backend.CertConfig` 显式保留旧路径。ACME 的旧 `cert/` 账户和产物需要继续保留。

升级顺序：

1. 备份并记录旧版本，核对所用面板的 master WebAPI 与[支持范围](sspanel.md)。
2. 将连接信息填入新配置，迁移必要后端设置和证书；不要复制整份旧默认字段。
3. 使用新二进制 `--check`，再在维护窗口停止旧服务、切换配置和二进制。
4. 前台验证真实转发、计量、用户变化及节点停用，再恢复服务托管。

本版与旧配置应成套回退。主配置重载会中断连接；从内存队列版本升级前应让旧进程完成最终上报；新版本应同时备份 SQLite 状态目录和面板数据库，不要在存在未确认批次时直接降级。

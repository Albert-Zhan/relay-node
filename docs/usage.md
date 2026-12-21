# 使用说明

[文档目录](README.md) · [部署说明](deployment.md) · [配置参考](configuration.md)

## 命令

以下命令使用已安装的 `relay-node`；源码构建时使用 `./dist/relay-node`。

```bash
relay-node --help
relay-node version
relay-node init
relay-node init --full --output backend.yml
relay-node -c /etc/relay-node/config.yml --check
relay-node -c /etc/relay-node/config.yml
relay-node x25519
```

`-c` / `--config` 默认 `config.yml`。`version` 显示版本、提交和构建时间；`x25519` 生成 REALITY 密钥，会输出需妥善保管的私钥。

`init` 生成[最小配置](configuration.md#最小配置)，`--full` 添加可选后端参数。输出默认采用 `--config`，也可用 `--output` 指定。父目录必须存在，文件权限为 `0600`，已有文件不会被覆盖。

`--check` 离线检查 YAML、连接字段、已启用的本地规则文件和基础核心设置。停服后可用 `--preflight` 检查面板下发内容和节点间的监听地址、端口和网络冲突，具体步骤见[部署前检查](deployment.md#部署前检查与验收)。只有正常启动才会实际绑定端口。

## 面板同步

先在面板创建用户并将节点分配给机器，准备普通 TLS 所需的[证书](certificates.md)，再校验并前台运行。使用实际客户端确认转发和计量后，可交给 systemd 或 Docker 管理。

[控制通道](configuration.md#推送与连接限制)按变更范围触发刷新，周期同步由 `Backend.UpdatePeriodic` 控制。用户停用、删除、到期、超额、取消分配或凭据轮换，在下一次成功同步后撤销准入，并取消受影响凭据的活动连接。限速和来源 IP 数调整直接更新策略。

面板明确返回节点不存在、已停用或流量耗尽时，该节点停止监听并继续轮询；恢复后重新启动。网络故障保留正在运行的节点。用户接口的合法空数组撤销全部用户；缺失、`null` 或解析错误保留上次有效状态。

## 配置更新

保存主配置后，节点合并约 300ms 内的文件事件。未配置外部 DNS、路由、自定义出入站及本地规则文件时，重复保存、切换 `WebSocket` 和调整两类队列容量均保留现有连接，无需重新拉取整机节点。

其他改动会准备新实例。新配置包含监听冲突、托管证书尚未就绪或分流校验失败时，节点拒绝重载并保留原有连接。请修复后再次保存主配置。切换期间若监听绑定或分流安装失败，节点尝试从旧快照恢复，此时已有连接可能中断。成功切换整个实例也会中断现有连接。

仍在分配列表中但暂停或等待恢复的节点会保留监听地址和端口的占用记录。移出分配列表后释放对应记录。面板变更端口后，如果新地址与其他节点的监听冲突，节点会在后续轮询时重试。手写路由使用的内部标签和监听冲突判定规则见[配置参考](configuration.md)。

DNS、路由、自定义出入站和本地规则文件不单独监听，修改后需保存主配置或重启。证书更新行为见[证书管理](certificates.md)。

## 停止与日志

前台使用 Ctrl+C；服务部署使用对应命令，Compose 命令从部署目录执行：

```bash
sudo systemctl stop relay-node
sudo journalctl -u relay-node -f

docker compose stop --timeout 90 relay-node
docker compose logs --tail 100 -f relay-node
```

SIGINT / SIGTERM 停止轮询与受控连接，采集计量并尝试最终上报。多节点的最终上报可能延长停止时间。持久队列、重试与数据边界见[计量与运行状态](reliability.md)。

来源 IP 数不等于物理设备数；Node 采样保留近期来源 IP，面板展示最近 180 秒收到的记录，详见[在线记录](reliability.md#在线记录)。访问审计匹配连接目标，规则和日志在 [RelayPanel](https://github.com/Albert-Zhan/relay-panel/blob/main/docs/detection.md) 管理。普通日志不记录面板正文、API 密钥和用户凭据，`Log.Level: debug` 也不启用 HTTP 抓包。

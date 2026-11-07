# 使用说明

[文档目录](README.md) · [部署说明](deployment.md) · [配置参考](configuration.md)

## 命令

以下 `XrayR` 可替换为源码构建路径 `./dist/XrayR`。

```bash
XrayR --help
XrayR version
XrayR init
XrayR init --full --output backend.yml
XrayR -c /etc/XrayR/config.yml --check
XrayR -c /etc/XrayR/config.yml
XrayR x25519
```

`-c` / `--config` 默认 `config.yml`。`version` 显示版本、提交和构建时间。`x25519` 生成 REALITY 密钥，扩展场景才需要；它会显示私钥，注意保存和保密。

## 生成配置

`XrayR init` 生成三个字段：`ApiHost`、`ApiKey`、`NodeID`。不再区分协议 profile；普通 TLS、SS2022 等均由面板下发决定。`--full` 增加可选 Backend 参考，日常使用无需复制这些默认值。

默认输出到全局 `--config` 指定的文件，未指定时为 `config.yml`；`--output` 优先。父目录必须存在，Unix 权限为 `0600`，已有文件不会被覆盖。发行包已经附带 `config.yml`，可直接编辑，或指定另一文件名。手动复制 `.example` 时要另存为 `.yml` / `.yaml`，读取器不直接接受 `.example` 后缀。

初始化不访问面板、不申请证书、不监听端口。原有 `--profile` 已移除，见[迁移说明](migration.md)。

## 第一次启动

1. 在 SSPanel 开启 WebAPI，设置正确的协议类型和 `custom_config.offset_port_node`。
2. 生成配置，填写三个连接字段；普通 TLS 节点选择 Panel Admin 托管或准备本地配对证书（默认 `certs/<NodeID>/`）。
3. 执行 `--check`。它只验证本地格式、连接字段和基础核心设置，不联系面板，也不检查受控节点的协议和证书。
4. 前台正常启动。程序先获取节点、用户、规则，并验证协议与证书，之后才启动受控监听。托管证书首次未就绪的节点保持等待并轮询，不影响其他可用节点。
5. 用真实订阅客户端产生少量流量，核对面板计量，再交给 systemd / Docker 管理。

未知 `sort`、暂缓的传统 SS / TUIC、旧 `h2/http`、不合法的监听端口和 SS2022 密钥都有明确启动提示。当前没有 `doctor`、内置状态 HTTP 服务或独立核心下载切换命令；模拟面板的 `/healthz` 不属于 XrayR。

## 配置、面板更新与停用

主配置保存后合并约 300ms 内的文件事件，再准备新实例。准备失败保留旧实例；切换监听失败尝试从已验证快照恢复。成功重载会重建实例、中断旧连接。

面板节点、用户和规则按 `Backend.UpdatePeriodic` 的秒数轮询。合法空用户数组撤销全部用户，缺失、`null` 或解析错误保留上次可用状态。用户删除 / 替换阻止后续对应账户准入，已有连接不保证立即中断。

当前 master 明确返回 `Node not found.`、`Node is not enabled.` 或 `Node out of bandwidth.` 时，后端停止该节点的监听与连接，保留进程和轮询；再次取得完整有效的节点、用户后恢复。网络中断、HTTP 故障或不认识的业务错误不被当作停用通知。暂停期间清理失败也不会重新安装缓存节点。

DNS、路由、自定义出入站和本地规则文件不单独监听。修改后需保存主配置或重启。文件证书另按证书周期检查，验证配对成功后重建节点。配置重载和节点重建都会中断连接。

## 停止和计量

前台使用 Ctrl+C，服务部署使用对应管理命令：

```bash
sudo systemctl stop XrayR
docker stop --time 90 xrayr
```

SIGINT / SIGTERM 取消轮询、关闭受控连接、采集计量并尝试最终上报。连接收尾和上报有各自超时，多节点停止时间会累计，ACME 操作也可能延迟停止。

计数器原子采集后暂存内存，写入本机 SQLite 不可变批次，按最多 500 行、每方向最多 1 TiB 分批上报，单个用户的超额积压也会拆分。每批成功后只移除该批已确认量。失败保留重试，期间新增流量进入下一轮。配置重载按面板地址、节点 ID 转移待报量；移除节点的已落盘记录保留在数据目录，同一身份重新加入后继续处理。

已落盘批次可跨进程恢复；未采集或未落盘的数据仍可能在崩溃时丢失。panel-admin 扩展通过固定批次 ID 防止重试重复计费；PHP SSPanel 旧接口仍存在模糊投递的重复计费风险。上报原始字节，倍率由面板处理。详见[可靠性说明](reliability.md)。

## 限制、规则与日志

IP 限制计算不同来源 IP，在线列表包含最近两分钟有活动的 IP。共享 NAT 的多个设备可能共用一个 IP，同一设备也可能拥有多个 IP。Redis `LeaseLossPolicy: disconnect` 针对明确拒绝续租的 IP，不是通用删除用户踢线开关。

规则以连接目标为输入，不是完整载荷审计。日志只输出受控错误分类和请求元数据，不打印面板正文、API 密钥和用户凭据。`Log.Level: debug` 不启用完整 HTTP 抓包。

使用 panel-admin 时，可在后台的“访问审计”管理域名、IP/CIDR 和正则规则，设置拦截或仅记录，查看节点上报的命中日志。规则错误保留上一版有效配置；事件 ID 用于审计重试去重；流量优先使用 panel-admin 声明的幂等扩展，旧面板保留 legacy 语义。详见[访问审计说明](../panel-admin/docs/detection.md)。

```bash
sudo journalctl -u XrayR -f
docker logs --tail 100 -f xrayr
```

## 证书维护

Panel Admin 托管证书在节点同步时检查版本，签发和续期由面板执行；没有证书扩展时沿用本地策略，见[证书管理](certificates.md)。

`Backend.UpdatePeriodic` 按分钟控制本地证书检查，默认 60 分钟。`file` 模式读取外部工具更新的证书，`dns/http/tls` 模式负责相应 ACME 续期。更新通过配对检查后重建节点，已有连接会中断。

受控节点使用不可变证书快照，未启用核心后台 OCSP 刷新。自定义 TLS 入站需自行设置 `oneTimeLoading: true`，更新后重载主配置或重启。迁移时保留证书、私钥及 `cert/` 中的 ACME 账户。

使用 panel-admin 时，可在后台的“访问审计”管理域名、IP/CIDR 和正则规则，设置拦截或仅记录，查看节点上报的命中日志。规则错误保留上一版有效配置；事件 ID 用于审计重试去重；流量优先使用 panel-admin 声明的幂等扩展，旧面板保留 legacy 语义。详见[访问审计说明](../panel-admin/docs/detection.md)。

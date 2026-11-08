# 故障排查

[文档目录](README.md) · [使用说明](usage.md) · [SSPanel 对接](sspanel.md)

先记录 `relay-node version`、部署方式和面板版本。分享日志、配置或订阅前移除 API 密钥、UUID、用户密码、REALITY 私钥及 DNS 凭据。

## 本地配置校验失败

```bash
relay-node -c /etc/relay-node/config.yml --check
```

- `decode configuration`：核对 YAML 缩进、字段拼写，主配置不接受任意未知字段。字段结构以[配置参考](configuration.md)及初始化模板为准。
- 文件读取失败：用绝对路径，确认运行用户权限；Docker 中检查容器内路径。
- 未知出站 / 路由构建失败：检查 JSON 格式和 tag，演示 WARP 配置需要配套出站。

校验不会连接面板或打开受控节点端口。校验成功后仍需要实际启动。

## 面板认证失败或节点离线

| 现象                      | 检查项                                                                                             |
| ------------------------- | -------------------------------------------------------------------------------------------------- |
| HTTP 401 / 403            | `ApiHost`、API 密钥、面板 WebAPI 开关、实际出口 IP 白名单、前置代理 Host 配置                      |
| HTTP 404                  | 是否启用了 SSPanel master WebAPI；`ApiHost` 只填根地址                                             |
| `invalid panel data`      | 面板版本与返回 JSON 格式、用户资格和错误日志；原始响应正文不会写入普通诊断日志                     |
| `invalid JSON field type` | 数字、字符串、布尔字段类型是否与所用后端版本匹配                                                   |
| 面板显示离线但代理仍可用  | 查看节点同步请求、面板心跳机制；SSPanel-UIM 通过用户接口拉取更新心跳；RelayPanel 另有运行状态确认 |

核对服务器时间、节点到面板的 HTTPS 证书和 DNS。接口故障时保留的旧状态不表示面板变更已经应用。首次启动仍需获取节点与用户；托管证书的磁盘缓存不提供节点配置的离线恢复。

## 节点启动或恢复失败

```bash
sudo journalctl -u relay-node -n 100 --no-pager
ss -lntup
```

检查端口是否被旧进程、Docker、Nginx 或其他节点占用；`Backend.ListenIP` / `SendIP` 是否存在于机器上；绑定低端口时运行用户是否有权限。

传统 SS 多端口、TUIC 和 `h2/http` 不支持，不会建立相应监听。面板与客户端需采用[协议范围](sspanel.md#协议范围)内的配置。面板更新失败会尝试恢复旧节点，底层端口冲突或删除操作持续失败时仍需解除原因。不要仅凭进程存活判断所有节点正在正常监听。

## 客户端连接失败

- 核对客户端连接域名 / 端口与 `offset_port_node`，有端口偏移时确认转发服务。
- 核对 UUID / 密码、SS2022 服务器和用户密钥、WS 路径 / Host、gRPC 服务名、TLS 域名。
- REALITY 核对公私钥是否成对、Short ID、serverName、flow 和目标可达性。
- 访问私网失败时同时检查 `Backend.AllowPrivateIP`、自定义 routing 与出站 `finalRules`。
- 开启 PROXY protocol 后，前置服务必须按对应协议发送信息；直接客户端流量可能无法握手。
- 面板支持某协议不表示本后端已支持，协议和传输组合需核对[支持范围](sspanel.md)。

## 证书问题

RelayPanel 托管模式先查看“证书管理”的签发状态、期望版本与各节点实际版本。首次等待时节点不会开放 TLS 监听；检查面板 DNS 权限、HTTPS、受信反代的 X-Forwarded-Proto、节点白名单、缓存可写权限和 SNI。上传证书需自行更新；测试 CA / 私有 CA 需客户端另外信任。详见[证书管理](certificates.md)。

以下针对未启用面板证书扩展的节点：

检查证书和私钥路径、读取权限、PEM 格式、配对及有效期。自动签发核对域名解析、DNS 凭据和 ACME 验证端口；TLS-ALPN 续期要考虑已有 443 监听冲突。

默认文件证书位于配置旁 `certs/<NodeID>/`。文件证书更新按 `Backend.UpdatePeriodic` 分钟检测。受控节点换证会重建监听并中断连接；自定义 TLS 入站应设置 `oneTimeLoading: true`，更新后重载主配置。服务目录中的 `cert/accounts` 是续期账户资料，备份时要一起保留。

## 限速或设备数不符合预期

本地不提供 SpeedLimit / DeviceLimit 覆盖；检查面板实际返回的节点和用户限制。master 可能在面板侧筛选用户并省略字段，后端不会推测未返回的限制。自动限速按实际采样时长计算，`WarnTimes: 0` 在首次超限时触发。

设备数实际按来源 IP 计算；NAT、IPv4/IPv6 和移动网络会影响结果。在线快照包含最近两分钟记录，连接断开后 Redis 租约也可能保留到过期。面板自身的 IP 限制与本地 / Redis 限制可能同时生效。

Redis 失败时，`FailClosed` 控制新连接准入；`LeaseLossPolicy` 控制明确拒绝续租后的旧连接。只有设置 `disconnect` 才会在宽限期结束后的检查中中断对应连接。

## 流量上报与重载

先确认 `Backend.DisableUploadTraffic` 未开启、面板接口支持该协议和节点，等待至少一个实际轮询周期。SSPanel 接收原始字节并自行应用倍率，不能在节点再乘一次。

已落盘的流量批次会保留重试；RelayPanel 扩展去重，SSPanel 的 `/mod_mu/users/traffic` 不保证幂等。检查状态目录权限、磁盘容量和后台积压；未落盘数据仍可能在进程崩溃时丢失，见[可靠性说明](reliability.md)。配置成功重载会中断连接；主配置中字段错误则拒绝切换。单独修改 DNS / 路由文件不会自动触发主配置重载。

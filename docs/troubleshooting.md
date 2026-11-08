# 故障排查

[文档目录](README.md) · [使用说明](usage.md) · [面板对接](sspanel.md)

排查时记录 `relay-node version`、面板版本、部署方式和相关错误。分享配置或日志前移除 API 密钥、用户凭据、REALITY 私钥及 DNS 凭据。

## 配置与启动

```bash
relay-node -c /etc/relay-node/config.yml --check
sudo journalctl -u relay-node -n 100 --no-pager
ss -lntup
```

- `decode configuration`：核对 YAML 缩进、字段拼写和[配置参考](configuration.md)。
- 文件读取失败：确认绝对路径和运行账户权限；Docker 中使用容器内路径。
- 核心配置失败：检查 JSON、出站 tag 与路由引用。
- 监听失败：检查端口占用、`Backend.ListenIP` / `SendIP` 和低端口绑定权限。

`--check` 成功只表示本地校验通过；实际协议、用户和证书在启动时从面板获取。

## 面板连接

| 现象 | 检查项 |
| --- | --- |
| HTTP 401 / 403 | `ApiHost`、API 密钥、WebAPI 开关、出口 IP 白名单与反向代理 |
| HTTP 404 | 接口路径与 WebAPI 是否启用；`ApiHost` 应为面板根地址 |
| `invalid panel data` | 返回格式、用户资格及面板错误日志 |
| `invalid JSON field type` | 数字、字符串、布尔值是否符合接口定义 |
| 面板显示离线 | 节点同步请求、心跳与运行状态上报 |

检查服务器时间、DNS、HTTPS 信任链和节点到面板的网络。接口故障期间保留的运行状态不表示面板变更已应用，见[状态确认](reliability.md#状态与应用确认)。

## 客户端连接

核对监听端口与对外端口、用户凭据、SS2022 密钥、WS 路径 / Host、gRPC 服务名及 TLS 域名。REALITY 还需核对密钥、Short ID、serverName、flow 和目标连通性。协议组合见[面板对接](sspanel.md#协议范围)。

访问私网失败时检查 `Backend.AllowPrivateIP`、routing 和出站规则。开启 PROXY protocol 时，前置服务需发送匹配的协议信息。

## 证书

面板托管模式查看签发状态、绑定、SNI、期望与实际版本；检查 HTTPS、节点鉴权、反向代理和缓存写权限。本地模式检查 PEM 配对、有效期、文件路径与权限。ACME 检查 DNS 凭据、域名解析和验证端口。

文件证书按 `Backend.UpdatePeriodic` 分钟检测。自定义 TLS 入站使用 `oneTimeLoading: true`，换证后重载主配置。详细配置及失败行为见[证书管理](certificates.md)。

## 限速、来源 IP 与计量

核对面板实际返回的节点和用户限制。自动限速以实际采样时长计算，`WarnTimes: 0` 在首次超限时触发。来源 IP 数受 NAT、IPv4/IPv6 和移动网络影响；在线记录与 Redis 租约会保留到过期。

Redis 故障时，`FailClosed` 控制新连接准入，`LeaseLossPolicy: disconnect` 在续租被明确拒绝且宽限期结束后取消相应连接。字段说明见[配置参考](configuration.md#redis-与自动限速)。

流量异常时检查 `Backend.DisableUploadTraffic`、磁盘空间、目录权限和队列积压，至少等待一个同步周期。倍率由面板计算；重试和数据保留行为见[计量说明](reliability.md)。

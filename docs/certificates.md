# TLS 证书管理

[文档目录](README.md) · [配置参考](configuration.md#tls-证书) · [RelayPanel 证书设置](https://github.com/Albert-Zhan/relay-panel/blob/main/docs/certificates.md)

普通 TLS 节点按面板声明选择证书来源。REALITY、SS2022 及未启用 TLS 的节点无需普通 TLS 证书。

| 来源 | 节点行为 | 续期 |
| --- | --- | --- |
| RelayPanel 托管 | `extensions.relay_node.version=1`、`certificate.source=panel`；下载绑定的证书并缓存 | 面板自动签发任务，或管理员更新上传证书 |
| 本地 | 默认读取配置旁 `certs/<NodeID>/fullchain.pem`、`privkey.pem`，可设置 `Backend.CertConfig` | 外部工具，或节点本地 ACME |

## 面板托管

在 RelayPanel 创建自动签发或上传证书，编辑 TLS 节点并绑定。证书需覆盖节点 SNI；未设置 SNI 时覆盖连接地址。节点按同步周期检查证书版本，面板展示期望版本与实际应用版本。

私钥通过 HTTPS 和节点独立 Bearer 密钥下载，接口不跟随重定向。本机回环 HTTP 仅用于开发；反向代理配置见[面板部署文档](https://github.com/Albert-Zhan/relay-panel/blob/main/docs/deployment.md)。

缓存位于配置目录的 `cert/managed/<面板地址摘要>/<NodeID>/`，目录权限 `0700`、文件 `0600`，需可写并持久保存。节点只下载自身绑定证书，不接收 DNS API 凭据。

## 本地证书

默认按 NodeID 分目录；自定义路径和 `dns/http/tls` ACME 参数见[配置参考](configuration.md#tls-证书)。文件更新按 `Backend.UpdatePeriodic` 分钟检查。ACME 账户与产物位于配置目录的 `cert/`，应随配置备份。

## 更新与失败

证书通过配对、有效期、用途、SNI、链顺序、指纹与版本校验后才使用。自签名或私有 CA 需客户端信任。

首次托管证书未就绪时，该节点等待并轮询，其他节点继续运行；更新失败时可继续使用同一绑定下已验证、未过期的缓存。缓存不能代替节点配置与用户信息。

安装成功后才上报实际应用版本，回执失败会重试。换证通过重建受影响监听完成，会中断现有连接；失败时尝试恢复有效快照。面板托管与本地 ACME 应选择一种方式管理同一节点的证书。

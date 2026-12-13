# TLS 证书管理

[文档目录](README.md) · [配置参考](configuration.md#tls-证书) · [RelayPanel 证书设置](https://github.com/Albert-Zhan/relay-panel/blob/main/docs/certificates.md)

普通 TLS 节点只使用 RelayPanel 下发的证书，包括 Trojan、Hysteria2、AnyTLS 及开启 TLS 的 VMess / VLESS。REALITY、SS2022 和明文节点无需绑定。

## 面板托管

在 RelayPanel 创建自动签发或上传证书，编辑 TLS 节点并绑定。证书需覆盖节点 SNI；未设置 SNI 时覆盖连接地址。节点按同步周期检查证书版本，面板展示期望版本与实际应用版本。

私钥通过 HTTPS 和节点独立 Bearer 密钥下载，接口不跟随重定向。本机回环 HTTP 仅用于开发；反向代理配置见[面板部署文档](https://github.com/Albert-Zhan/relay-panel/blob/main/docs/deployment.md)。

缓存位于配置目录的 `cert/managed/<面板地址摘要>/<NodeID>/`，目录权限 `0700`、文件 `0600`，需可写并持久保存。节点只下载自身绑定证书，不接收 DNS API 凭据。

## 更新与失败

证书通过配对、有效期、用途、SNI、链顺序、指纹与版本校验后才使用。自签名或私有 CA 需客户端信任。

首次托管证书未就绪时，该节点等待并轮询，其他节点继续运行；更新失败时可继续使用同一绑定下已验证、未过期的缓存。缓存不能代替节点配置与用户信息。

安装成功后才上报实际应用版本，回执失败会重试。换证通过重建受影响监听完成，会中断现有连接；失败时尝试恢复有效快照。

节点每轮同步都会检查当前证书的有效期，面板不可达或返回 304 时也会检查。到期前七天内记录一次预警，到期后撤下对应监听，取得有效证书后恢复。新缓存写入成功后，仅保留当前版本和最近一份旧版本。清理范围限于该节点托管目录下的证书与私钥。

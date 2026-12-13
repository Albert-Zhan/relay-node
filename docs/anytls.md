# AnyTLS

[文档目录](README.md) · [面板对接](relaypanel.md) · [证书](certificates.md)

AnyTLS 是独立代理协议。节点通过本地 Xray 入站适配复用 `github.com/anytls/sing-anytls v0.0.13` 的会话、协议协商和 padding 实现，逻辑流继续进入现有的路由、用户限速、设备限制、规则审计和流量计量。无需修改 Xray-core，也不需要 CGO。

依赖固定在 [third_party/sing-anytls](https://github.com/Albert-Zhan/relay-node/tree/licensed/third_party/sing-anytls)，通过 `replace` 使用保留上游许可证的本地副本；其中包含连接关闭状态、连接池回调及版本协商的同步修复，避免上游 v0.0.13 在并发读写和关闭时的数据竞态。升级时保留回归测试并重新执行 race 检查。

## 可选构建

Linux 发行包分标准版和 AnyTLS 版。标准版不包含 AnyTLS。amd64 使用 `relay-node-linux-64-anytls.zip`，arm64 使用 `relay-node-linux-arm64-v8a-anytls.zip`。镜像使用对应版本的 `-anytls` 标签。用同一版本的 `SHA256SUMS` 校验下载包，解压后用 `relay-node version` 确认 `anytls=true`。

从 `licensed` 分支构建时，先按[快速开始](../README.md#快速开始)获取授权服务的公钥，并设置两个构建变量。

```bash
export RELAY_NODE_LICENSE_URL=https://license.example.com
export RELAY_NODE_LICENSE_PUBLIC_KEY="$PUBLIC_KEY"
BUILD_TAGS=with_anytls bash scripts/build.sh
BUILD_TAGS=with_anytls bash scripts/package.sh
BUILD_TAGS=with_anytls bash scripts/test.sh
```

其他标签可一起传入，例如 `BUILD_TAGS='windowsdev with_anytls'`。普通构建收到 AnyTLS 节点时会明确提示重新构建，不会回退成其他协议。标签隔离的是编译依赖；`go mod download` 和 `go mod tidy` 仍可能下载可选依赖。

Docker 构建：

```bash
docker build --build-arg BUILD_TAGS=with_anytls \
  --build-arg IMAGE_LICENSES='MPL-2.0 AND GPL-3.0-or-later' \
  --build-arg LICENSE_URL="$RELAY_NODE_LICENSE_URL" \
  --build-arg LICENSE_PUBLIC_KEY="$RELAY_NODE_LICENSE_PUBLIC_KEY" \
  -t relay-node:anytls .
```

## 面板与认证

RelayPanel 在节点 API v1 中使用 `sort=18`，提供 AnyTLS 表单、托管证书与 Mihomo / sing-box 订阅。面板无需额外构建标签。官方客户端的平台与运行时限制见 [RelayPanel 能力协商](https://github.com/Albert-Zhan/relay-panel/blob/main/docs/client-auth.md#anytls-能力协商)。

节点 `custom_config` 示例：

```json
{
  "offset_port_node": 8443,
  "network": "tcp",
  "security": "tls",
  "host": "node.example.com",
  "udp": true
}
```

`network` 支持 `tcp` / `raw`，`security` 省略时仍强制 TLS。必须在 RelayPanel 绑定托管证书。不支持 REALITY、WS、gRPC、XHTTP、额外传输头或 fallback。PROXY protocol 沿用 TCP 接收器设置。

用户接口中的 `uuid` 原文作为 AnyTLS `password`，与 Trojan 的凭据来源一致；不使用 `passwd`，也不转换 UUID 字节。空密码或不同用户使用相同密码会被拒绝。删除或轮换用户凭据会关闭该用户已认证的 TLS 会话，旧会话不能继续创建逻辑流。不同用户不共享认证会话。

可选的服务端 padding 通过 `custom_config.anytls.padding_scheme` 传入字符串数组，例如 `{"padding_scheme":["stop=8","0=30-30"]}`。省略时采用上游默认方案。客户端空闲会话池参数由客户端配置，节点不下发这些客户端参数。

## 客户端与 UDP

客户端可使用支持 AnyTLS 的 sing-box / Mihomo。sing-box 出站示例：

```json
{
  "type": "anytls",
  "tag": "node",
  "server": "node.example.com",
  "server_port": 8443,
  "password": "面板返回的用户 uuid",
  "tls": { "enabled": true, "server_name": "node.example.com" }
}
```

UDP 使用 sing 的 UoT v2（兼容 v1）封装在 TLS/TCP 会话内，节点只需开放 TCP 监听端口。`udp: false` 拒绝 UoT；每个 UDP 目标独立进入路由和策略，不能通过同一 UoT 流的后续数据包绕过目标规则。

当前固定 Xray-core 的 UDP 接收缓冲为 8192 字节，因此本适配支持不超过 8192 字节的 UDP 报文，超出的请求在转发前拒绝。每条 UoT 流最多保留 64 个目标路由，空闲时按照用户的连接空闲策略结束。TCP 不受此报文大小限制。

## 依赖与分发

项目自有文件保持 MPL-2.0。启用 `with_anytls` 会链接 GPL-3.0-or-later 的 sing-anytls 和 sing；分发该组合二进制时需按其 GPL 条款提供许可证及对应源码，不能仅按 MPL-2.0 标注。授权版也不能因为使用 build tag 就免除已链接依赖的条款。

发布工作流同时提供对应提交的 `relay-node-source.tar.gz`，包含构建脚本及 `go mod vendor` 导出的源码。依赖声明及 GPL 全文位于 [licenses/](../licenses/README.md)，发行归档和容器会附带这些文件。对外提供二进制时，应一并提供匹配构建提交的完整源码和依赖获取方式。默认构建不会链接这两个协议依赖，项目未自动修改现有发行版的许可证。

## 验证

CI 同时覆盖普通构建和 `with_anytls` 构建。AnyTLS 用例使用本地可信 TLS 证书及上游客户端，验证大块 TCP 数据、会话复用、UoT 多目标、规则、计量、即时撤权、重载和暂停恢复。上线前仍需使用面板实际输出与目标客户端完成联调。

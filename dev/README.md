# 本地调试

[项目首页](../README.md) · [贡献指南](../CONTRIBUTING.md)

模拟面板提供 RelayPanel 节点 API v1 的调试子集，用于本机调试。以下命令从源码根目录执行。

## 启动

终端一运行面板：

```bash
go run ./tools/mockpanel
```

按[授权服务说明](https://github.com/Albert-Zhan/license-server)在 `127.0.0.1:8090` 启动服务，为面板 IP `127.0.0.1` 签发一个测试授权码，并填入 `dev/config.yml`。使用服务生成的公钥构建并运行节点：

```bash
RELAY_NODE_LICENSE_URL=http://127.0.0.1:8090 \
RELAY_NODE_LICENSE_PUBLIC_KEY="$PUBLIC_KEY" bash scripts/build.sh
./dist/relay-node -c ./dev/config.yml --check
./dist/relay-node -c ./dev/config.yml
```

| 项目 | 默认值 |
| --- | --- |
| 面板 | `127.0.0.1:9897` |
| 代理 | `127.0.0.1:10086`，VMess TCP，无 TLS |
| API key | `dev-token` |
| 客户端 UUID | `11111111-1111-4111-8111-111111111111` |
| alterId | `0` |

这些是公开测试凭据。`-listen`、`-node-id`、`-token` 改变连接信息时，同步修改 `dev/config.yml`。

## 其他协议与接口

`go run ./tools/mockpanel -protocol ss2022` 使用 AES-128：服务器 key 为 16 个零字节的 base64，用户 key 为测试 UUID 前 16 字节的 base64。`-protocol trojan` 仅支持回环 IP，模拟面板每次启动都为 `localhost` 生成临时自签名证书，通过托管接口下发。测试客户端需信任本次证书，用户凭据仍为该 UUID。

`-port` 设置代理监听端口，`-network` 支持 TCP、WS、gRPC、HTTPUpgrade；WS 路径为 `/dev`，gRPC 服务名为 `dev`。SS2022 使用原生 TCP / UDP。

```bash
curl http://127.0.0.1:9897/healthz
curl -H 'Authorization: Bearer dev-token' 'http://127.0.0.1:9897/api/node/v1/nodes/1/info'
curl -H 'Authorization: Bearer dev-token' 'http://127.0.0.1:9897/api/node/v1/users?node_id=1'
```

`/healthz` 检查模拟面板；日志只记录请求路径和上报行数。调试已构建的节点时，可使用 `dlv exec ./dist/relay-node -- -c ./dev/config.yml`。

自动回归见[贡献指南](../CONTRIBUTING.md#验证)，测试会自行创建隔离服务，无需手动启动模拟器。

## 本地规则示例

`examples/` 仅用于开发，不进入发行包。示例入站数组为空，不开放额外端口。示例路由与出站文件需要配套使用，只阻断保留域名 `blocked.example`。本地规则文件中的示例默认已注释。使用面板托管分流时，请留空本地入站、出站和路由路径。

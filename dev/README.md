# 本地调试

[项目首页](../README.md) · [贡献指南](../CONTRIBUTING.md)

模拟面板提供 RelayPanel 节点 API v1 的调试子集，用于本机调试。以下命令从源码根目录执行。

## 启动

终端一运行面板：

```bash
go run ./tools/mockpanel
```

终端二生成临时测试密钥并运行本机授权服务。将输出的公钥复制到终端三的 `RELAY_NODE_LICENSE_PUBLIC_KEY`。

```bash
dir=$(mktemp -d)
go run ./tools/mocklicense -keygen -key-file "$dir/key"
go run ./tools/mocklicense -key-file "$dir/key"
```

终端三设置公钥后运行节点。

```bash
export RELAY_NODE_LICENSE_PUBLIC_KEY="REPLACE_WITH_TERMINAL_2_PUBLIC_KEY"
export RELAY_NODE_LICENSE_URL=http://127.0.0.1:19896
bash scripts/build.sh
./dist/relay-node -c ./dev/config.yml --check
./dist/relay-node -c ./dev/config.yml
```

| 项目 | 默认值 |
| --- | --- |
| 面板 | `127.0.0.1:9897` |
| 代理 | `127.0.0.1:10086`，VMess TCP，无 TLS |
| MachineID | `1` |
| MachineToken | 64 个小写 a |
| 客户端 UUID | `11111111-1111-4111-8111-111111111111` |
| alterId | `0` |

这些是公开测试凭据。`-listen`、`-token` 改变连接信息时，同步修改 `dev/config.yml`。

## 其他协议与接口

`go run ./tools/mockpanel -protocol ss2022` 使用 AES-128：服务器 key 为 16 个零字节的 base64，用户 key 为测试 UUID 前 16 字节的 base64。`-protocol trojan` 仅支持回环 IP，模拟面板每次启动都为 `localhost` 生成临时自签名证书，通过托管接口下发。测试客户端需信任本次证书，用户凭据仍为该 UUID。

`-port` 设置代理监听端口，`-network` 支持 TCP、WS、gRPC、HTTPUpgrade；WS 路径为 `/dev`，gRPC 服务名为 `dev`。SS2022 使用原生 TCP / UDP。

```bash
curl http://127.0.0.1:9897/healthz
curl -H 'Authorization: Bearer aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa' -H 'X-Relay-Machine: 1' -H 'X-Relay-Node: 1' 'http://127.0.0.1:9897/api/node/v1/nodes/1/info'
curl -H 'Authorization: Bearer aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa' -H 'X-Relay-Machine: 1' -H 'X-Relay-Node: 1' 'http://127.0.0.1:9897/api/node/v1/users?node_id=1'
```

`/healthz` 检查模拟面板；日志只记录请求路径和上报行数。GoLand 调试根包时传入 `-c ./dev/config.yml`，Delve 使用 `dlv debug . -- -c ./dev/config.yml`。

自动回归见[贡献指南](../CONTRIBUTING.md#验证)，测试会自行创建隔离服务，无需手动启动模拟器。

## 本地规则示例

`examples/` 仅用于开发，不进入发行包。示例入站数组为空，不开放额外端口。示例路由与出站文件需要配套使用，只阻断保留域名 `blocked.example`。本地规则文件中的示例默认已注释。使用面板托管分流时，请留空本地入站、出站和路由路径。

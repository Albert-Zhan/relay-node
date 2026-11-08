# 本地开发环境

[项目首页](../README.md) · [维护指南](../CONTRIBUTING.md)

模拟面板使用 SSPanel master 的 `/mod_mu` 接口，不需要安装真实面板。以下命令从仓库根目录运行。

## 启动

终端一：

```bash
go run ./tools/mockpanel
```

终端二：

```bash
go run . -c ./dev/config.yml --check
go run . -c ./dev/config.yml
```

面板监听 `127.0.0.1:9897`，默认代理为 `127.0.0.1:10086` 的 VMess TCP，无 TLS。固定 API key 和用户 UUID 都是公开测试值，不用于生产。

| 客户端字段 | 值 |
| --- | --- |
| 地址 / 端口 | `127.0.0.1:10086` |
| 协议 | VMess |
| UUID | `11111111-1111-4111-8111-111111111111` |
| alterId | `0` |
| 传输 / TLS | TCP / 关闭 |

还可运行 `go run ./tools/mockpanel -protocol ss2022` 或 `-protocol trojan`。SS2022 使用 AES-128，公开服务器 key 为 16 个零字节的标准 base64，用户 key 为上述 UUID 前 16 字节的标准 base64，可从模拟用户接口查看。Trojan 另需在 `dev/certs/1/` 准备测试证书，凭据仍为 UUID。

`-port` 控制实际监听端口，`-network` 支持 TCP、WS、gRPC、HTTPUpgrade；WS 路径为 `/dev`，gRPC 服务名为 `dev`。SS2022 不叠加传输。`-listen`、`-node-id`、`-token` 改变连接信息时，同步更新开发配置中的三个面板字段。

## API 与调试

```bash
curl http://127.0.0.1:9897/healthz
curl 'http://127.0.0.1:9897/mod_mu/nodes/1/info?key=dev-token'
curl 'http://127.0.0.1:9897/mod_mu/users?node_id=1&key=dev-token'
curl -X POST -H 'Content-Type: application/json' --data-binary @dev/traffic.json 'http://127.0.0.1:9897/mod_mu/users/traffic?node_id=1&key=dev-token'
```

`/healthz` 属于模拟面板，不是 RelayNode 的状态接口。模拟面板只记录请求路径和上报行数，不输出密钥、完整正文或用户凭据。

GoLand 调试根包，参数 `-c ./dev/config.yml`；Delve 使用 `dlv debug . -- -c ./dev/config.yml`。断点可设在 `api/sspanel/node.go` 和 `service/controller/controller.go`。

## 回归

```bash
bash scripts/test.sh
go test -tags=dns_light -timeout 3m ./...
```

默认回归自行创建本地面板、TCP/UDP 服务、内存 Redis 和临时证书，验证实际转发、流量、停用恢复与重载，不需要手动运行模拟器。模拟器用于交互调试，不能代替真实 SSPanel master 的上线验证。

# 本地开发环境

[项目首页](../README.md) · [维护指南](../CONTRIBUTING.md)

使用内置 NewV2board 兼容模拟面板，不需要安装真实面板。以下命令从仓库根目录运行，适用于 Linux Bash；PowerShell 可使用相同 Go 命令，curl 使用 `curl.exe`。

## 启动

终端一启动模拟面板：

```bash
go run ./tools/mockpanel
```

终端二启动 XrayR：

```bash
go run . -c ./dev/config.yml --check
go run . -c ./dev/config.yml
```

模拟面板监听 `127.0.0.1:9897`，XrayR 监听 `127.0.0.1:10086`。配置里的固定密钥、token 和 UUID 仅供本地开发，不用于生产部署。REALITY 目标连接可能仍需访问外网，本地模拟并不等于完全离线的真实转发。

| 客户端字段 | 开发值 |
| --- | --- |
| Address / Port | `127.0.0.1:10086` |
| UUID | `11111111-1111-4111-8111-111111111111` |
| Flow / Network | `xtls-rprx-vision` / `tcp` |
| Security / Server name | `reality` / `www.microsoft.com` |
| Public key | `dQMYcCT1g0DIPHIANhy4aUgk8WAMv5iYnPRgXw_mew0` |
| Short ID / Fingerprint | `0123456789abcdef` / `chrome` |

模拟面板参数可调整为：

```bash
go run ./tools/mockpanel -listen 127.0.0.1:9897 -node-id 1 -token dev-token
```

更改这些值时，同时更新 `dev/config.yml`。

## 检查模拟 API

```bash
curl http://127.0.0.1:9897/healthz
curl 'http://127.0.0.1:9897/api/v1/server/UniProxy/config?node_id=1&node_type=vless&token=dev-token'
curl 'http://127.0.0.1:9897/api/v1/server/UniProxy/user?node_id=1&node_type=vless&token=dev-token'
curl -X POST -H 'Content-Type: application/json' --data-binary @dev/traffic.json 'http://127.0.0.1:9897/api/v1/server/UniProxy/push?node_id=1&node_type=vless&token=dev-token'
```

`/healthz` 属于模拟面板，不是 XrayR 的健康接口。模拟面板只实现此配置所需的基本请求，不替代真实 SSPanel 的集成验证。

## 调试与测试

GoLand 调试根包，参数为 `-c ./dev/config.yml`。安装 Delve 后也可运行：

```bash
dlv debug . -- -c ./dev/config.yml
```

断点可设在 `api/newV2board/v2board.go` 和 `service/controller/controller.go`。通过代理客户端产生真实流量后，模拟面板会在 push 日志中显示上报。

默认回归测试不需要手动启动此模拟面板：

```bash
bash scripts/test.sh
go test -tags=dns_light -timeout 3m ./...
```

测试自行创建本地 HTTP/TCP、内存 Redis 和临时证书。历史真实面板 / ACME 演示使用 `integration` 标签，需专用环境；不要放入默认 CI。

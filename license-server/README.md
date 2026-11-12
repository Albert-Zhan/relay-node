# RelayNode 授权服务

独立 Go 模块，使用 Go 1.27 和单个 SQLite 数据库。管理命令与 HTTP 服务使用同一个程序和数据库。节点端只需访问授权接口，签发、续期和撤销通过服务器本机的命令行完成。

## 构建和运行

```bash
cd license-server
go build -o relay-license-server .
mkdir -m 700 -p data
PUBLIC_KEY=$(./relay-license-server keygen -key-file data/signing.key)
./relay-license-server serve -db data/licenses.db -key-file data/signing.key
```

`keygen` 仅在首次部署时运行。它生成签名私钥并输出构建节点所需的公钥。备份私钥和数据库，私钥随授权服务保存。更换签名密钥需要用新公钥重新构建和分发节点二进制文件。

服务默认监听 `127.0.0.1:8090`。生产环境用 HTTPS 反向代理转发至该端口，或为 `serve` 提供 `-listen`、`-tls-cert` 和 `-tls-key`。代理只需转发 `POST /v1/authorize` 和可选的 `GET /healthz`，保留 `Authorization` 请求头。访问日志应省略授权头。

## 管理授权

`-expires` 使用带时区的 RFC 3339 时间，例如 `2027-12-31T23:59:59+08:00`。

```bash
./relay-license-server issue -db data/licenses.db -expires 2027-12-31T23:59:59+08:00
./relay-license-server renew -db data/licenses.db -id "$ID" -expires 2028-01-31T23:59:59+08:00
./relay-license-server revoke -db data/licenses.db -id "$ID"
```

`issue` 输出用于续期或撤销的 `ID`，以及交给节点用户的 `LicenseCode`。授权码只在签发时显示，库中保存其 SHA-256 摘要。续期保留原授权码。撤销后需要签发新码。当前按进程授权，一个进程内的多个面板节点共用同一个码。

## 构建授权版节点

在 RelayNode 源码根目录运行。将 `PUBLIC_KEY` 设置为 `keygen` 输出的公钥。

```bash
RELAY_NODE_LICENSE_URL=https://license.example.com \
RELAY_NODE_LICENSE_PUBLIC_KEY="$PUBLIC_KEY" \
bash scripts/build.sh

./dist/relay-node init
# 编辑 config.yml，填写 LicenseCode 和面板接入信息
./dist/relay-node -c config.yml --check
./dist/relay-node -c config.yml
```

使用 GitHub Release 工作流构建时，通过仓库变量提供 `RELAY_NODE_LICENSE_URL` 和 `RELAY_NODE_LICENSE_PUBLIC_KEY`。

`--check` 只校验本地配置。节点正常启动时请求在线授权，随后定期刷新。每次许可最多 5 分钟，并且截止时间不会超过授权到期时间。刷新暂时失败时，节点沿用当前许可至截止时间。收到有效的失效响应或当前许可到期后，停止转发并退出。续期后运行中的节点会在下一次成功刷新时获得新许可。更换授权码需要重启进程。

## HTTP 接口

`POST /v1/authorize` 使用 `Authorization: Bearer <LicenseCode>`，请求体为 `{"nonce":"..."}`，其中 `nonce` 是 16 个随机字节的无填充 Base64URL。响应包含 `payload` 和 `signature`，两者使用同一编码。`payload` 解码后的原始 JSON 字节是 Ed25519 验签输入，字段为 `nonce`、`code_hash`、`status`、`issued_at` 和 `valid_until`。状态为 `active`、`invalid`、`expired` 或 `revoked`。仅 `active` 提供有效的截止时间。服务器异常使用 HTTP 503。

在本目录执行 `go test ./...`。此服务不依赖 RelayNode 模块，可单独构建。

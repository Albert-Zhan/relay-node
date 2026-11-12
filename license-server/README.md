# RelayNode 授权服务

独立 Go 模块，使用 Go 1.27.4 或同系列更新版本、Gin、MySQL（GORM）和 Redis。节点端访问授权接口，管理员可用 Telegram 机器人或服务端命令行管理授权。

## 构建和运行

```bash
cd license-server
go build -o relay-license-server .
mkdir -m 700 -p data
PUBLIC_KEY=$(./relay-license-server keygen -key-file data/signing.key)

export RELAY_LICENSE_MYSQL_DSN='relay_license:CHANGE_ME@tcp(127.0.0.1:3306)/relay_license?charset=utf8mb4'
export RELAY_LICENSE_REDIS_URL='redis://127.0.0.1:6379/0'
./relay-license-server migrate
./relay-license-server serve -key-file data/signing.key
```

先在 MySQL 8.0.22 或更高版本创建 `relay_license` 数据库，再用有建表权限的账号执行 `migrate`。HTTP 服务的账号需要读取 `licenses`，机器人和管理命令还需要插入和更新权限。它们使用同一个 MySQL 数据库和 Redis 缓存。不同部署共用 Redis 时，可通过 `RELAY_LICENSE_REDIS_PREFIX` 分开命名空间，默认值为 `relay-license:v1`。

`keygen` 仅在首次部署时运行。它生成签名私钥并输出构建节点所需的公钥。备份私钥和 MySQL 数据，私钥随授权服务保存。更换签名密钥需要用新公钥重新构建和分发节点二进制文件。

服务默认监听 `127.0.0.1:8090`。生产环境用 HTTPS 反向代理转发至该端口，或为 `serve` 提供 `-listen`、`-tls-cert` 和 `-tls-key`。代理只需转发 `POST /v1/authorize` 和可选的 `GET /healthz`，保留 `Authorization` 请求头。访问日志应省略授权头。

## Telegram 管理

用 [@BotFather](https://t.me/BotFather) 创建机器人。将 `config.example.json` 复制为 `config.json`，把 `telegram.admin_user_id` 改为自己的 Telegram 数字用户 ID。可先私聊机器人发送 `/start`，在启动机器人进程前通过 Telegram Bot API 的 `getUpdates` 查看该消息的 `message.from.id`。

设置环境变量 `RELAY_LICENSE_TELEGRAM_TOKEN`，也可以把令牌填入配置文件的 `telegram.bot_token`。环境变量优先。配置文件含令牌时请限制文件读取权限。

```bash
./relay-license-server migrate
./relay-license-server bot -config config.json
```

`bot` 是独立进程，与 `serve` 共用数据库和 Redis 配置。每个令牌运行一个长轮询进程，需能访问 `https://api.telegram.org`。用于管理授权的机器人应关闭已设置的 webhook。只有配置中的用户在私聊发送的命令会得到响应。

| 操作 | 私聊命令 |
| --- | --- |
| 签发 | `/issue 203.0.113.20,2001:db8::20 2027-12-31T23:59:59+08:00 customer@example.com 年付` |
| 按 ID 查询 | `/find 授权ID` |
| 按邮箱查询 | `/find customer@example.com` |
| 续期 | `/renew 授权ID 2028-12-31T23:59:59+08:00` |
| 撤销 | `/revoke 授权ID` |

发送 `/help` 可查看命令。签发时必填客户邮箱，备注可省略。多条授权使用同一个邮箱时，按回复中的下一页命令继续查询。到期时间输入带时区，回复以 UTC 显示。机器人续期只会延长授权。

授权码仅在签发的私聊回复中显示，查询会显示 ID、状态、面板 IP、到期时间、邮箱和备注。邮箱和备注保存在 MySQL。若签发回复未送达，可用邮箱查询记录，撤销该记录后重新签发。

## 命令行管理

`-expires` 使用带时区的 RFC 3339 时间，例如 `2027-12-31T23:59:59+08:00`。

```bash
./relay-license-server issue -panel-ip 203.0.113.20 -panel-ip 2001:db8::20 \
  -expires 2027-12-31T23:59:59+08:00 -email customer@example.com -remark "年付"
./relay-license-server bind -id "$ID" -panel-ip 203.0.113.21 -panel-ip 2001:db8::21
./relay-license-server renew -id "$ID" -expires 2028-01-31T23:59:59+08:00
./relay-license-server revoke -id "$ID"
```

`issue` 输出授权记录的 `ID`，以及交给客户的 `LicenseCode`。授权码只在签发时显示，库中保存其 SHA-256 摘要。命令行签发时，邮箱和备注可省略。请客户提供面板的直连 IP，可登记一个 IPv4、一个 IPv6 或多个地址，每个地址使用一次 `-panel-ip`，最多 16 个。多台 RelayNode 服务器可共用同一授权码，节点服务器的来源 IP 和节点数量不限。面板域名的 DNS 和连接要求见[配置参考](../docs/configuration.md#面板地址与授权)。

`bind` 替换授权的全部面板地址，保留授权码和到期时间。`renew` 保留已绑定的地址和授权码。撤销后需要签发新码。

新增机器人时执行一次 `migrate`，已有授权的邮箱和备注默认为空。从尚未支持面板 IP 绑定的版本升级时，执行 `migrate` 后为已有授权执行 `bind`，并更新节点二进制文件。

## 缓存与失效

Redis 按授权码摘要缓存 MySQL 里的面板地址、到期时间和撤销状态，默认保留 5 分钟。同一码的并发冷查询在一个服务进程内合并。缓存命中时，每次请求仍按当前时间判断是否到期，并为当前 `nonce` 签发新许可。未知授权码不会写入 Redis。

变更面板地址、续期或撤销时清除对应缓存。缓存删除失败时，MySQL 回滚该次变更，命令返回错误，可在 Redis 恢复后重试。校验读取 Redis 失败时回源 MySQL。所有服务实例及管理命令应指向同一 Redis 主端点和前缀。专用缓存实例可以关闭持久化，从 MySQL 重建缓存。从旧 Redis 快照恢复时，先清空本服务前缀下的缓存，再开放校验。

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

`--check` 只校验本地配置。节点正常启动时请求在线授权，随后定期刷新。每次许可最多 5 分钟，并且截止时间不会超过授权到期时间。刷新暂时失败时，节点沿用当前许可至截止时间。收到签名的授权拒绝（例如重新绑定后面板 IP 已不匹配）或当前许可到期后，停止转发并退出。续期后运行中的节点会在下一次成功刷新时获得新许可。更换授权码需要重启进程。

## HTTP 接口

`POST /v1/authorize` 使用 `Authorization: Bearer <LicenseCode>`，请求体示例为 `{"nonce":"...","panel_ips":["203.0.113.20","2001:db8::20"]}`，其中 `nonce` 是 16 个随机字节的无填充 Base64URL，`panel_ips` 是当前进程配置的全部面板地址。响应包含 `payload` 和 `signature`，两者使用同一编码。`payload` 解码后的原始 JSON 字节是 Ed25519 验签输入，字段为 `nonce`、`code_hash`、`status`、`issued_at` 和 `valid_until`。`active` 还包含本次获准的 `panel_ips`。拒绝状态包括 `invalid`、`expired`、`revoked`、`panel_unbound` 和 `panel_ip_mismatch`。请求缺少有效的面板地址时返回 HTTP 400，服务异常时返回 HTTP 503。

在本目录执行 `go test ./...`。要运行 MySQL 和 Redis 集成测试，设置 `RELAY_LICENSE_TEST_MYSQL_DSN` 和 `RELAY_LICENSE_TEST_REDIS_URL` 指向测试实例。此服务不依赖 RelayNode 模块，可单独构建。

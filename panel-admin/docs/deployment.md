# 部署与配置

[项目首页](../README.md) · [维护指南](../CONTRIBUTING.md)

## Compose 文件与持久卷

部署文件为项目根目录的 `docker-compose.yml`，命令均从面板项目根目录执行。XrayR 节点后端使用自己的部署文件；面板这套 Compose 只运行管理服务、MySQL 和 Redis。

原 `compose.yml` 已改名，`name: panel-admin`、服务名与卷声明保持一致。原部署使用默认项目名时，可继续使用已有卷；曾用 `-p` 或 `COMPOSE_PROJECT_NAME` 的部署必须沿用原项目名。拆仓或移动目录时同样核对项目名与卷，避免连接到新建的空数据库。

先生成 `.env` 再执行 Compose，初始化步骤见[快速部署](../README.md#docker-部署)。检查解析结果使用 `docker compose config --quiet`，不要把含有凭据的完整 `docker compose config` 输出贴到问题反馈中。

## 环境变量

`.env` 使用 `KEY=value` 或双引号字符串；程序不会执行 shell 表达式，已有进程环境变量优先。Docker 使用 Compose 将所需值显式传入各服务。

| 配置 | 用途 / 默认 |
| --- | --- |
| `PANEL_LISTEN` | Go 监听地址；程序默认 `127.0.0.1:8080`，容器内使用 `0.0.0.0:8080` |
| `PANEL_PUBLIC_URL` | 必须为浏览器使用的 HTTP(S) origin，不含路径、查询或账户信息；默认 `http://127.0.0.1:8080` |
| `PANEL_MYSQL_DSN` | 必填，Go MySQL DSN；程序强制 UTC / parseTime，禁用 multiStatements / allowAllFiles |
| `PANEL_REDIS_URL` | 必填，支持 redis:// / rediss://，账户、密码和 DB 写在 URL 中 |
| `PANEL_REDIS_PREFIX` | Redis 命名空间，默认 `panel-admin`；多套面板必须独立 |
| `PANEL_MASTER_KEY` | 必填，64 位十六进制随机主密钥，加密保存节点接入密钥、协议密钥、用户凭据、DNS 凭据、ACME 账户及证书私钥 |
| `PANEL_ADMIN_NAME` | 首次初始化管理员名，默认 admin |
| `PANEL_ADMIN_PASSWORD` | 首次初始化密码，12–72 字节；数据库已有管理员时不覆盖密码 |
| `PANEL_WEB_DIR` | 生产前端目录，相对工作目录，默认 `web/dist` |
| `PANEL_TRUSTED_PROXIES` | 可信反代 IP / CIDR，逗号分隔；默认不信任转发头 |
| `PANEL_DB_PASSWORD` / `MYSQL_ROOT_PASSWORD` / `PANEL_REDIS_PASSWORD` | Compose 数据服务的初始化凭据，与应用 DSN / Redis URL 保持一致 |

`init-env` 随机生成全部凭据，文件权限为 0600，不向终端输出密码。不要把 `.env` 加入版本库。数据库已有指纹后更换 `PANEL_MASTER_KEY` 会拒绝启动，应恢复原密钥。

## HTTPS 入口

例如在宿主机用 Caddy 将 `panel.example.com` 反代到 Compose 的 loopback 端口：

```caddyfile
panel.example.com {
    reverse_proxy 127.0.0.1:8080
}
```

设置 `PANEL_PUBLIC_URL=https://panel.example.com`，执行 `docker compose up -d panel` 应用环境变更。HTTPS origin 会启用 Secure 会话 Cookie。浏览器地址、协议和端口必须与该值一致，否则写请求被来源校验拒绝。

只将实际反代来源 IP / 网络写入 `PANEL_TRUSTED_PROXIES`；容器中看到的来源可能是 Docker 网桥网关。不要设置 `0.0.0.0/0` 或 `::/0`。证书私钥接口只接受直接 TLS、受信反代明确传入的 `X-Forwarded-Proto: https`，或面板 origin 与直连来源均为 loopback HTTP 的开发访问。仅设置 HTTPS 的 `PANEL_PUBLIC_URL` 不能替代可信代理配置。未配置可信代理时，转发头被忽略，登录限流与来源白名单按直接连接 IP 判断。反代必须覆盖客户端伪造的转发头，限制请求体为 1 MiB，并正确传递 Host。

节点密钥在旧 API 的 query 中传递；访问日志可能含密钥、用户 ID。反代不记录 `/mod_mu` 查询字符串，或关闭这组路径的访问日志。Go 服务默认不打印请求 URL、正文与数据库 SQL。不要将 Go 8080、MySQL、Redis 暴露给公网绕过入口。

`GET /healthz` 检查 MySQL 与 Redis，可用于监控。Go 出错返回通用信息；启动日志区分配置、迁移、数据库和 Redis 连接失败。

## 数据、升级与备份

MySQL 是持久配置、管理员密码哈希、流量和审计的来源；Redis 用于 8 小时会话、登录限流与近期在线 IP。Compose 为两者使用独立持久卷。

升级前停止面板写入，备份 MySQL 和 `.env`，尤其是 `PANEL_MASTER_KEY`。例如：

```bash
docker compose stop panel
docker compose exec -T mysql sh -c \
  'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysqldump -uroot --single-transaction --no-tablespaces panel_admin' > panel-admin.sql
# 将 .env 与 panel-admin.sql 复制到受保护的备份位置
# 升级代码并重新构建后
docker compose up -d --build panel
```

恢复到空数据库：先启动 mysql / redis，再导入 SQL，恢复原 `.env`，最后启动面板。不要用不同主密钥恢复已有数据库。

迁移 SQL 内置于程序，启动时使用 MySQL advisory lock 串行执行并记录校验和。已经执行的迁移不能修改，应增加编号递增的新迁移。MySQL DDL 不是完整事务；迁移使用可重跑的建表语句，失败时先查数据库日志与权限，不要直接篡改迁移校验和。

清零配额保留 `daily_usage`；删除用户或节点是软删除，保留计费与审计。当前版本没有自动历史清理任务，大规模长期部署需另行规划归档与保留周期。

## 常见问题

- **首次登录失败**：从 `.env` 读取初始账户；已初始化的数据库不受环境变量密码变更影响。若忘记密码，需受控的数据库恢复流程；当前没有未认证的重置接口。
- **403 请求来源不匹配**：检查 `PANEL_PUBLIC_URL` 与浏览器地址；Vite 开发模式是 5173，生产 Go 服务通常是 8080 或 HTTPS 域名。
- **节点停用 / 超额**：面板返回 SSPanel 兼容暂停消息，当前 XrayR 会暂停服务并继续探测恢复；最后一批流量仍可上报。
- **TLS 启动失败**：未绑定时检查节点本地证书路径、权限和 SNI；托管模式检查面板证书状态、HTTPS / 可信代理以及节点应用版本，见[证书管理](certificates.md)。
- **没有在线 IP**：需要节点收到连接并上报，180 秒后记录过期；不会由管理员登录产生节点在线记录。
- **数据库或 Redis 连接错误**：容器使用 mysql / redis 主机名，宿主机开发使用实际 TCP 地址；生成配置默认用于 Compose。

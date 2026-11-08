# 部署与配置

[项目首页](../README.md) · [维护指南](../CONTRIBUTING.md)

## Compose 文件与持久卷

部署文件为项目根目录的 `docker-compose.yml`，命令均从面板项目根目录执行。XrayR 节点后端使用自己的部署文件；面板这套 Compose 只运行管理服务、MySQL 和 Redis。

Compose 项目名为 `panel-admin`，数据保存在 MySQL / Redis 持久卷中。使用 `-p` 或 `COMPOSE_PROJECT_NAME` 时固定同一项目名，避免切换到另一组空数据卷。

先生成 `.env` 再执行 Compose，初始化步骤见[快速部署](../README.md#docker-部署)。检查解析结果使用 `docker compose config --quiet`，不要把含有凭据的完整 `docker compose config` 输出贴到问题反馈中。

## 启动配置与命令

命令由 Cobra 解析，配置由独立的 Viper 实例加载后转换为经过校验的 `Config`。没有全局可变配置实例或自动热更新。

| 命令                                  | 行为                                                                     |
| ------------------------------------- | ------------------------------------------------------------------------ |
| `panel` / `panel serve`               | 读取配置、连接数据服务、准备数据库结构与首次管理员，启动 HTTP 和后台任务 |
| `panel init-env`                      | 在工作目录生成 `.env`，权限 0600；已有文件不覆盖                         |
| `panel init-env -o /path/panel.env`   | 将随机凭据写入指定 `.env` 文件，父目录需已存在                           |
| `panel config check`                  | 离线检查配置格式、类型、主密钥、监听端口、URL、DSN 和可信代理            |
| `panel version` / `panel --version`   | 输出构建版本，不读取配置或连接数据服务                                   |
| `panel --help` / `panel serve --help` | 显示命令与参数                                                           |

`--config` / `-c` 用于 `serve`（包括默认启动）和 `config check`，支持 `.env`、`.yaml`、`.yml`。不传时只尝试工作目录下 `.env`，不存在时允许纯环境变量启动；显式指定的文件不存在、格式错误或大于 1 MiB 时拒绝启动。文件解析错误不会回退到其他配置文件。

```bash
./dist/panel serve --config /etc/panel-admin/panel.env
./dist/panel config check -c /etc/panel-admin/config.yaml
./dist/panel serve -c /etc/panel-admin/config.yaml --listen 127.0.0.1:8081
```

加载顺序为 **显式命令行参数 > 进程环境变量 > 选定的配置文件 > 默认值**。未实际传入的 flag 不覆盖环境变量。可覆盖的非敏感参数为 `--listen`、`--public-url`、`--web-dir`；连接凭据和主密钥不提供命令行参数。已设置为空的环境变量同样覆盖文件，必填项为空会报错，不会偷偷使用文件中的其他凭据。

配置只在启动时读取；工作进程使用校验后的配置值。修改监听、数据库、Redis、入口域名或代理等基础设置需重启。节点、用户和证书的业务设置保存在 MySQL，不受启动文件加载器影响；证书 worker 随 `serve` 自动启停。

`config check` 不连接 MySQL / Redis，不执行迁移、不创建管理员、不验证前端文件是否存在，也不签发证书；通过不代表数据服务可连接。初次数据库仍需合法管理员密码，已有管理员时允许不提供该密码。MySQL 中的主密钥指纹只在正常启动连接数据库时验证。

## YAML 配置

YAML 是可选格式，默认部署继续使用 `.env`。参考 [config.example.yaml](../config.example.yaml)，键为下表环境变量去掉 `PANEL_` 后的小写名称，例如 `PANEL_MYSQL_DSN` 对应 `mysql_dsn`。`trusted_proxies` 使用字符串列表；其他字段为字符串，尤其应将 `master_key` 加引号。

YAML 拒绝未知字段和不匹配的类型；配置文件中的 `$VAR`、`${VAR}` 均为字面值，不做插值。不要直接用占位符示例启动，也不要为既有数据库重新生成主密钥，必须沿用原值。

显式指定 YAML 时不再读取 `.env`；环境变量仍可覆盖 YAML 中的对应字段。`--config` 只改变读取的文件，不改变工作目录，`web_dir` 等相对路径仍按工作目录解析。systemd / 其他部署建议使用固定工作目录或绝对的前端目录。Compose 仍从宿主机 `.env` 插值，并用 `environment` 显式传入容器，默认无需将配置文件挂载进容器。

本地 `config.yaml` / `config.yml` 已加入 Git 与 Docker 忽略规则；自定义文件名的配置也应放在受保护位置。凭据配置与数据库一起备份。

## 环境变量

`.env` 使用 `KEY=value` 或双引号字符串，支持注释和空行；程序不会执行 shell 表达式或展开环境变量，已有进程环境变量优先。该兼容格式不是完整 Shell / dotenv 语法：不使用 `export`、单引号包裹或行尾注释，已识别的重复配置项会报错。Compose 专用及其他无关字段不会导入应用配置，加载过程不改写进程环境。Docker 使用 Compose 将所需值显式传入各服务。

| 配置                                                                 | 用途 / 默认                                                                                            |
| -------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------ |
| `PANEL_LISTEN`                                                       | Go 监听地址；程序默认 `127.0.0.1:8080`，容器内使用 `0.0.0.0:8080`                                      |
| `PANEL_PUBLIC_URL`                                                   | 必须为浏览器使用的 HTTP(S) origin，不含路径、查询或账户信息；默认 `http://127.0.0.1:8080`              |
| `PANEL_MYSQL_DSN`                                                    | 必填，Go MySQL DSN；程序强制 UTC / parseTime，禁用 multiStatements / allowAllFiles                     |
| `PANEL_REDIS_URL`                                                    | 必填，支持 redis:// / rediss://，账户、密码和 DB 写在 URL 中                                           |
| `PANEL_REDIS_PREFIX`                                                 | Redis 命名空间，默认 `panel-admin`；多套面板必须独立                                                   |
| `PANEL_MASTER_KEY`                                                   | 必填，64 位十六进制随机主密钥，加密保存节点接入密钥、协议密钥、用户凭据、DNS 凭据、ACME 账户及证书私钥 |
| `PANEL_ADMIN_NAME`                                                   | 首次初始化管理员名，默认 admin                                                                         |
| `PANEL_ADMIN_PASSWORD`                                               | 首次初始化密码，12–72 字节；数据库已有管理员时不覆盖密码                                               |
| `PANEL_WEB_DIR`                                                      | 生产前端目录，相对工作目录，默认 `web/dist`                                                            |
| `PANEL_TRUSTED_PROXIES`                                              | 可信反代 IP / CIDR，逗号分隔；默认不信任转发头                                                         |
| `PANEL_DB_PASSWORD` / `MYSQL_ROOT_PASSWORD` / `PANEL_REDIS_PASSWORD` | Compose 数据服务的初始化凭据，与应用 DSN / Redis URL 保持一致                                          |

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

节点密钥在旧 API 的 query 中传递；访问日志可能含密钥、用户 ID。反代不记录 `/mod_mu` 查询字符串，或关闭这组路径的访问日志。订阅令牌在 `/sub/{token}` 路径中，反代 / CDN 应跳过共享缓存，关闭这组路径的访问日志或脱敏令牌。Go 服务默认不打印请求 URL、正文与数据库 SQL。不要将 Go 8080、MySQL、Redis 暴露给公网绕过入口。

`GET /healthz` 检查 MySQL 与 Redis，可用于监控。Go 出错返回通用信息；启动日志区分配置、迁移、数据库和 Redis 连接失败。

## 数据与备份

MySQL 是持久配置、管理员 / 用户登录密码哈希、门户账户、流量、审计、长期订阅历史和倍率策略版本的来源；Redis 用于 8 小时会话、登录和订阅限流、近期在线 IP；订阅访问历史仅写入 MySQL。Compose 为两者使用独立持久卷。计费时间与保留策略见[用户日志与时段倍率](user-activity.md)。

备份时停止面板写入，并成套保存 MySQL 与 `.env`，尤其是 `PANEL_MASTER_KEY`。例如：

```bash
umask 077
docker compose stop panel
docker compose exec -T mysql sh -c \
  'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysqldump -uroot --single-transaction --no-tablespaces panel_admin' > panel-admin.sql
# 将 .env 与 panel-admin.sql 复制到受保护的备份位置
docker compose start panel
```

恢复到空数据库：先启动 mysql / redis，再导入 SQL，恢复原 `.env`，最后启动面板。不要用不同主密钥恢复已有数据库。

数据库结构由程序内置 SQL 在启动时准备，使用 MySQL advisory lock 协调多实例并记录校验和，无需手动导入各功能表。DDL 不保证整组事务回滚，结构初始化失败时检查日志、权限和已经执行的语句；不能假定直接重启即可恢复，也不要篡改校验和。开发约定见[维护指南](../CONTRIBUTING.md#修改约定)。

清零配额保留 `daily_usage`；删除用户或节点是软删除，保留计费与审计。访问审计支持后台配置自动保留策略，默认关闭，也可手动分批清理；去重回执不随日志清理。订阅历史、消息与会话按各模块保留策略清理，计量和审计去重回执独立保留。

## 常见问题

- **首次登录失败**：从 `.env` 读取初始账户；已初始化的数据库不受环境变量密码变更影响。若忘记密码，需受控的数据库恢复流程；当前没有未认证的重置接口。
- **403 请求来源不匹配**：检查 `PANEL_PUBLIC_URL` 与浏览器地址；Vite 开发模式是 5173，生产 Go 服务通常是 8080 或 HTTPS 域名。
- **节点停用 / 超额**：面板返回 SSPanel 兼容暂停消息，当前 XrayR 会暂停服务并继续探测恢复；最后一批流量仍可上报。
- **TLS 启动失败**：未绑定时检查节点本地证书路径、权限和 SNI；托管模式检查面板证书状态、HTTPS / 可信代理以及节点应用版本，见[证书管理](certificates.md)。
- **没有在线 IP**：需要节点收到连接并上报，180 秒后记录过期；不会由管理员登录产生节点在线记录。
- **数据库或 Redis 连接错误**：容器使用 mysql / redis 主机名，宿主机开发使用实际 TCP 地址；生成配置默认用于 Compose。

## 访问入口与账户

根路径 `/` 为官网，管理员后台为 `/admin`，用户登录为 `/login`，用户门户为 `/user`。代理用户与网页登录账户分别管理。管理员在用户列表点击“门户账户”绑定邮箱与初始密码。注册默认关闭，用户注册后可购买套餐开通，也可由管理员配置服务。站点名称、介绍、公告和注册开关在“设置”中维护，保存后无需重启。详见[官网与用户门户](portal.md)。

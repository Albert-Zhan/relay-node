# 部署说明

[文档目录](README.md) · [配置参考](configuration.md) · [使用说明](usage.md)

Linux amd64、arm64 是持续构建目标。请先阅读[授权说明](licensing.md)。节点需要访问授权服务和面板，客户端需要访问面板指定的代理端口。面板与节点分别部署；[RelayPanel 部署文档](https://github.com/Albert-Zhan/relay-panel/blob/main/docs/deployment.md)说明面板及其数据服务。

## 源码构建

按照[快速开始](../README.md#快速开始)构建并初始化配置，使用 `./dist/relay-node version` 查看构建信息。填写接入信息并准备[证书](certificates.md)后，先完成下述检查，再前台启动验证转发。

节点程序和容器镜像均内置 [AnyTLS](anytls.md)。同一架构的节点共用一个发行包，运行时由面板下发协议配置。

## 从 v1.0.0 升级到机器模式

先升级面板并分配原有节点，再按[机器部署与回滚](https://github.com/Albert-Zhan/relay-infrastructure/blob/main/deploy/node-machine.md)逐台切换。旧配置不能直接启动新版授权节点。回滚需同时恢复原二进制和配置。

## 升级到节点 API v1

1. 确认 RelayPanel 和 RelayNode 都支持 `/api/node/v1`。旧节点的 `/mod_mu` 请求无法在新版面板使用。若已有测试环境，先确认旧节点没有待报流量或审计积压，再停机切换。保留配置和 SQLite 状态以便配套回退。
2. 在面板为每个普通 TLS 节点绑定覆盖 SNI 的证书。删除旧 YAML 中的 `Backend.CertConfig` 整段，需要拒绝未知 SNI 时将对应开关移到 `Backend.RejectUnknownSni`。节点不再读取旧证书目录，也不会自动删除原文件。
3. 更新面板与反代，确认节点域名可转发 `/api/node/v1/`，保留 Authorization 并设置可信 HTTPS 转发头。更新节点二进制与配置，按下表检查后启动。

## 部署前检查与验收

记录双方版本与提交，按需核对出站 `routing_version=1`、托管 Geo `geodata_version=1` 与协议审计 `audit_rules_version=2`。

| 检查 | 执行方式与通过标准 |
| --- | --- |
| 离线配置 | `relay-node -c /etc/relay-node/config.yml --check` 成功；不访问面板 |
| 在线预检 | 停止使用同一 `StateDir` 的实例，以实际服务账户运行 `--preflight`；面板鉴权、当前配置、证书、规则、Geo 资源及持久目录检查成功 |
| 应用确认 | 正常启动后，面板显示实际配置、规则、权限与路由摘要符合期望，监听就绪且上报新鲜 |
| 实际业务 | 真实客户端验证转发、目标媒体播放、IPv4/IPv6、UDP、限速、撤权和计量 |
| 故障恢复 | 验证面板中断、出口故障、节点重启、Geo 回退、磁盘与告警；完成备份恢复 |

在线预检会下载资源、准备证书并初始化/检查队列，不打开业务监听，也不代表播放或端到端验收通过。必须使用真实持久目录，不能用临时目录替代权限与队列检查。手动执行后应重新启动服务。

[relay-infrastructure](https://github.com/Albert-Zhan/relay-infrastructure) 使用二进制和 systemd，每台主机一套机器凭据。它在切换版本前先离线校验，再停止旧实例、以 `relay-node` 账户在线预检；失败恢复原二进制与配置，成功后要求同一 PID 持续活跃。相同版本且无需重启时保持服务运行。停服预检会造成维护窗口，应先灰度一台。主机资源告警与面板指标接入见该项目的[集中监控](https://github.com/Albert-Zhan/relay-infrastructure/blob/main/docs/monitoring.md)。

完整的可执行步骤和验收记录要求统一在 [RelayPanel 部署验收清单](https://github.com/Albert-Zhan/relay-panel/blob/main/docs/deployment-checklist.md)。

### HY2 已知限制

授权版 v1.1.0 的发布包、Dockerfile 和 `bash scripts/build.sh` 均包含 Hysteria2 UDP 并发关闭修复。为保留限速与设备限制依赖的接口，暂时固定 Xray-core `a4a3dff5b20c`，构建时在临时工作区应用修复。直接执行 `go build .` 或 `go run .` 会绕过该步骤，不适合验证或部署 HY2。

使用 `bash scripts/test.sh` 运行包含 HY2 并发关闭用例的竞态检测。[构建与发布](../CONTRIBUTING.md#构建与发布)说明了源码校验和后续升级要求。旧二进制不会自动获得修复，独立授权版需单独核对对应版本。

## Windows 本地开发

如需验证 HY2，在 WSL 源码根目录交叉编译，再从 Windows 运行生成的程序。

```bash
GOOS=windows GOARCH=amd64 BUILD_TAGS=windowsdev bash scripts/build.sh dist/relay-node.exe
```

以下原生 Windows 构建仅用于非 HY2 本地调试，需要 `windowsdev` 标签，默认包含 AnyTLS。使用 Go 1.27，从源码根目录在 PowerShell 中运行。SQLite 随二进制编译，状态文件使用开发目录继承的 Windows 权限。

```powershell
$env:CGO_ENABLED = '0'
go build -tags=windowsdev -o .\dist\relay-node.exe .
.\dist\relay-node.exe init
```

在生成的 `config.yml` 填写面板接入信息，再校验与启动。

```powershell
.\dist\relay-node.exe -c .\config.yml --check
.\dist\relay-node.exe -c .\config.yml
```

可用 `go test -tags=windowsdev ./common/trafficqueue` 验证本地队列锁和持久化恢复。

### GoLand

原生 Windows 开发时，打开 Settings → Go → Build Tags，将 Operating System 设为 `windows`，在 Custom tags 填写 `windowsdev`，应用后等待索引完成。

在 Run → Edit Configurations 的 Go Build / Go Test 配置中勾选 Use all custom build tags，也可在 Go tool arguments 添加 `-tags=windowsdev`。

命令行构建成功后，编辑器仍可能提示 `trafficqueue` 仅包含测试并标红 `trafficqueue.Queue`。这是编辑器索引缺少上述标签的表现，构建命令的标签需同步到 GoLand 设置。

## systemd

以下以 Debian / Ubuntu 为例，从源码根目录执行。创建运行账户，安装二进制与配置：

```bash
sudo useradd --system --user-group --home-dir /etc/relay-node --shell /usr/sbin/nologin relay-node
sudo install -d -m 0750 -o relay-node -g relay-node /etc/relay-node
sudo install -d -m 0700 -o relay-node -g relay-node /var/lib/relay-node
sudo install -m 0755 ./dist/relay-node /usr/local/bin/relay-node
sudo install -m 0640 -o relay-node -g relay-node ./config.yml /etc/relay-node/config.yml
sudo install -m 0644 release/relay-node.service /etc/systemd/system/relay-node.service
sudo -u relay-node /usr/local/bin/relay-node -c /etc/relay-node/config.yml --check
# 首次部署尚未运行；升级时先停止旧服务
sudo -u relay-node env RELAY_NODE_STATE_DIR=/var/lib/relay-node /usr/local/bin/relay-node -c /etc/relay-node/config.yml --preflight
sudo systemctl daemon-reload
sudo systemctl enable --now relay-node
sudo systemctl status relay-node
```

DNS 和路由文件放到配置引用的位置，运行账户需能写入证书及分流缓存目录。服务工作目录为 `/etc/relay-node`，持久状态目录为 `/var/lib/relay-node`，允许绑定低于 1024 的端口。停止等待默认 90 秒，多节点停止较慢时调整 `TimeoutStopSec`。

## Docker Compose

安装 Docker Engine 和 Compose v2，在源码根目录执行：

```bash
mkdir -p node
docker compose build
docker compose run --rm relay-node init
sudoedit node/config.yml
docker compose run --rm relay-node --check
docker compose stop --timeout 90 relay-node
docker compose run --rm relay-node --preflight
docker compose up -d --no-build
docker compose logs --tail 100 -f relay-node
```

根目录的 [docker-compose.yml](https://github.com/Albert-Zhan/relay-node/blob/main/docker-compose.yml) 挂载宿主机 `node/` 到容器 `/etc/relay-node`，目录须提前创建。托管证书缓存、分流缓存、路由、DNS 和文件日志均放在挂载目录中。入口包含 `relay-node --config /etc/relay-node/config.yml`，无需重复程序名。

Compose 使用 Linux host 网络，代理端口直接占用宿主机端口。检查防火墙与端口冲突；面板位于其他主机时，`ApiHost` 填写节点实际可达的地址。

| 环境变量 | 默认值 | 用途 |
| --- | --- | --- |
| `RELAY_NODE_IMAGE` | `relay-node:local` | 本地镜像标签或已发布镜像 |
| `RELAY_NODE_CONFIG_DIR` | `./node` | 宿主机配置与证书目录 |
| `RELAY_NODE_VERSION` / `RELAY_NODE_COMMIT` / `RELAY_NODE_BUILD_TIME` | `dev` / `unknown` / `unknown` | 构建元数据 |
| `RELAY_NODE_UID` / `RELAY_NODE_GID` | `0` / `0` | 容器运行用户与组 |
| `TZ` | `UTC` | 时区 |

变量通过 shell 或根目录 `.env` 设置。`.env` 和 `node/` 已加入 Git 忽略。

容器采用只读根文件系统、可写配置卷、临时 `/tmp`，保留 `NET_BIND_SERVICE` 与 `DAC_OVERRIDE`。使用非 root UID/GID 时，先调整配置目录权限，并确认监听端口和缓存目录权限。

### 使用已构建镜像

[release/compose.yml](https://github.com/Albert-Zhan/relay-node/blob/main/release/compose.yml) 只运行镜像，不包含构建步骤。下载该文件作为 `compose.yml`，准备 `/etc/relay-node`，将 `RELAY_NODE_IMAGE` 设为实际存在的镜像标签后执行：

```bash
docker compose -f compose.yml pull
docker compose -f compose.yml run --rm relay-node init
# 编辑 /etc/relay-node/config.yml
docker compose -f compose.yml run --rm relay-node --check
docker compose -f compose.yml stop --timeout 90 relay-node
docker compose -f compose.yml run --rm relay-node --preflight
docker compose -f compose.yml up -d
```

镜像发布流程见[贡献指南（在线）](https://github.com/Albert-Zhan/relay-node/blob/main/CONTRIBUTING.md#构建与发布)。镜像不内置 GeoIP / GeoSite 数据；配置引用相应规则时，将匹配的数据文件放到配置目录。

## 持久化与备份

| 内容 | 默认位置 |
| --- | --- |
| 配置、路由、DNS | `/etc/relay-node/`；源码 Compose 对应宿主机 `node/` |
| 托管证书与私钥缓存 | 配置目录的 `cert/managed/`，限制备份访问权限 |
| 托管 Geo 缓存 | 配置目录的 `egress-assets/`，独立目录需可写；缓存可按固定摘要重下 |
| 流量与审计队列 | 配置目录的 `data/`；systemd 使用 `/var/lib/relay-node/` |

正常停止服务后备份整个配置目录与状态目录。SQLite 使用 WAL，运行中不能只复制 `traffic.db`；面板侧备份另行保管。队列与故障行为见[计量与运行状态](reliability.md)。

# 部署说明

[文档目录](README.md) · [配置参考](configuration.md) · [使用说明](usage.md)

Linux amd64、arm64 是持续构建目标。节点需要访问面板，客户端需要访问面板指定的代理端口。面板与节点分别部署；[RelayPanel 部署文档](https://github.com/Albert-Zhan/relay-panel/blob/main/docs/deployment.md)说明面板及其数据服务。

## 源码构建

按照[快速开始](../README.md#快速开始)构建并初始化配置，使用 `./dist/relay-node version` 查看构建信息。填写接入信息并准备[证书](certificates.md)后，先完成下述检查，再前台启动验证转发。

节点程序和容器镜像均内置 [AnyTLS](anytls.md)。同一架构的节点共用一个发行包，运行时由面板下发协议配置。

## 升级与回退

1. 从 v1.0.0 迁移时，先备份并升级面板，保留回退所需的节点凭据。将原有节点分配给机器，保留节点 ID、协议和端口。使用 Ansible 时按[机器部署与迁移](https://github.com/Albert-Zhan/relay-infrastructure/blob/main/deploy/node-machine.md)操作。
2. 从[最小配置](configuration.md#最小配置)开始，按下表转换需要保留的设置。使用新程序执行 `--check`。若自定义路由曾按协议、IP 和端口拼接标签，按[多节点](configuration.md#多节点)核对入站标签。
3. 暂停引入新流量，确认流量和审计队列清空。对没有回执的历史批次先核实入账，避免重复计费。停止原进程，备份二进制、配置和持久目录。逐台预检、启动并验收，同一节点只运行一个实例。
4. 需要回退时，先检查自动恢复结果、旧凭据有效性和未确认批次，再配套恢复原二进制与配置。不要用旧快照覆盖新增的待报记录。验收通过且回退窗口结束后，再关闭旧版接入。

| 原配置（不能直接沿用） | 迁移方式 |
| --- | --- |
| `NodeID`、`ApiKey`、`Nodes` | 改用面板生成的机器 ID 和令牌，节点由面板分配 |
| `ConnectionLimits`、`Backend.AutoSpeedLimitConfig` | 在面板设置机器、节点及用户限额 |
| `Backend.CertConfig` | 在面板绑定覆盖 SNI 的证书，按需设置 `Backend.RejectUnknownSni` |
| `Backend.DisableGetRule`、`Backend.DisableUploadTraffic` | 即使值为 `false` 也应删除，流量和审计通过 SQLite 队列上报 |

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

使用 Ansible 部署时，预检、就绪检查和超时见[部署 RelayNode](https://github.com/Albert-Zhan/relay-infrastructure/blob/main/docs/deployment.md#4-部署-relaynode)。

完整的可执行步骤和验收记录要求统一在 [RelayPanel 部署验收清单](https://github.com/Albert-Zhan/relay-panel/blob/main/docs/deployment-checklist.md)。

<a name="hy2-已知限制"></a>

### HY2 构建说明

Hysteria2 的 UDP 会话并发关闭竞态已修复。使用本分支的 `bash scripts/build.sh`、`bash scripts/package.sh` 或 Dockerfile 构建时会自动应用修复，无需修改节点配置。

在源码根目录直接运行 `go build .` 或 `go run .` 会绕过修复。使用 `bash scripts/test.sh` 运行竞态回归，原理见[构建与发布](https://github.com/Albert-Zhan/relay-node/blob/main/CONTRIBUTING.md#构建与发布)。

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

以下以 Debian / Ubuntu 为例，首次安装时从源码根目录执行。先按快速开始生成并填写 `dist/config.yml`，停止前台实例，确认没有待报批次。已有实例先按[升级与回退](#升级与回退)处理。

```bash
sudo useradd --system --user-group --home-dir /etc/relay-node --shell /usr/sbin/nologin relay-node
sudo install -d -m 0750 -o relay-node -g relay-node /etc/relay-node
sudo install -d -m 0700 -o relay-node -g relay-node /var/lib/relay-node
sudo install -m 0755 ./dist/relay-node /usr/local/bin/relay-node
sudo install -m 0600 -o relay-node -g relay-node ./dist/config.yml /etc/relay-node/config.yml
sudo install -m 0644 release/relay-node.service /etc/systemd/system/relay-node.service
sudo -u relay-node /usr/local/bin/relay-node -c /etc/relay-node/config.yml --check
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

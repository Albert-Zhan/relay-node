# 部署说明

[文档目录](README.md) · [配置参考](configuration.md) · [SSPanel 对接](sspanel.md)

以下服务部署以 Debian / Ubuntu 等使用 systemd 的 Linux 主机为例。Linux amd64、arm64 是持续构建目标。节点需能访问面板，代理监听端口需能被客户端或前置转发服务访问。

## 从源码构建

构建机安装与 `go.mod` 一致的 Go 工具链。运行机器无需安装 Go。

```bash
git clone --branch dev https://github.com/Albert-Zhan/xrayR.git
cd xrayR
VERSION=dev bash scripts/build.sh
./dist/XrayR version
./dist/XrayR init
```

编辑 `config.yml` 后按[使用说明](usage.md)先校验再前台启动。私有仓库需要先配置自己的 GitHub 读取权限。

协议由面板自动识别，不需要选择模板。已有配置时指定新的 `--output`，可选后端参考使用 `--full`。没有 Go 源码目录也能初始化，模板已包含在二进制中。

默认二进制包含全部 Lego DNS 服务商。只需要 `alidns`、`cloudflare`、`dnspod` 时可以构建较小的版本：

```bash
GOFLAGS=-tags=dns_light bash scripts/build.sh dist/XrayR-light
```

精简版本仍支持 HTTP / TLS-ALPN 验证；其他 DNS 服务商需要完整构建。

## 使用发行包

从[本仓库 Releases](https://github.com/Albert-Zhan/xrayR/releases)选择已成功构建的版本与架构。没有对应发行包时从源码构建。上游安装脚本和上游镜像不是本维护版本。

发行包包含 `XrayR`、`config.yml`、配置资源、操作文档和服务示例。保留自己的生产配置，不用发行包的示例覆盖它。下载 ZIP 与 `SHA256SUMS` 后，在下载目录检查对应文件：

```bash
grep ' XrayR-linux-64.zip$' SHA256SUMS | sha256sum --check
unzip XrayR-linux-64.zip -d xrayr-release
```

上例是 Linux amd64；arm64 文件名为 `XrayR-linux-arm64-v8a.zip`。以实际发行文件名为准。

## 安装 systemd 服务

先在前台完成面板连接与代理转发验证。首次安装创建专用用户和目录：

```bash
sudo useradd --system --user-group --home-dir /etc/XrayR --shell /usr/sbin/nologin xrayr
sudo install -d -m 0750 -o xrayr -g xrayr /etc/XrayR /etc/XrayR/certs/1
sudo install -m 0755 ./dist/XrayR /usr/local/bin/XrayR
sudo install -m 0640 -o xrayr -g xrayr ./config.yml /etc/XrayR/config.yml
```

如果从发行包安装，将 `./dist/XrayR` 替换为解压后的 `./XrayR`。将实际证书、DNS、路由等文件放到配置中引用的位置，并使 `xrayr` 用户可以读取；使用自动签发时，配置目录还需允许该用户写入证书和 ACME 账户。

安装仓库提供的[服务文件](../release/XrayR.service)：

```bash
sudo install -m 0644 release/XrayR.service /etc/systemd/system/XrayR.service
sudo -u xrayr /usr/local/bin/XrayR -c /etc/XrayR/config.yml --check
sudo systemctl daemon-reload
sudo systemctl enable --now XrayR
sudo systemctl status XrayR
sudo journalctl -u XrayR -n 100 --no-pager
```

服务工作目录为 `/etc/XrayR`，默认允许绑定低于 1024 的端口，停止等待时间为 90 秒。多节点、慢上报或 ACME 操作可能需要更长停止时间，应按实际情况调整 `TimeoutStopSec`。此服务没有配置 `ExecReload`；主配置文件变更由程序自身监听。

## Docker

### 源码目录使用 Compose

仓库根目录提供 [docker-compose.yml](https://github.com/Albert-Zhan/xrayR/blob/dev/docker-compose.yml)，只部署节点后端。安装 Docker Engine 与 Compose v2，在源码根目录执行：

```bash
mkdir -p node
docker compose build
docker compose run --rm xrayr init
sudoedit node/config.yml
```

填写 `ApiHost`、`ApiKey`、`NodeID`，在面板中设置节点协议与端口。普通 TLS 节点可在 Panel Admin 绑定托管证书，或把证书放到 `node/certs/<NodeID>/`。然后校验并启动：

```bash
docker compose run --rm xrayr --check
docker compose up -d --no-build
docker compose logs --tail 100 -f xrayr
```

`init` 只生成本地模板，已有配置不会被覆盖；`--check` 不连接面板。镜像入口已包含 `XrayR --config /etc/XrayR/config.yml`，无需重复写程序名。

默认挂载源码旁的 `node/` 到容器 `/etc/XrayR`，必须提前创建该目录；缺失时直接报错，避免误用 Docker 自动创建的空目录。配置中的证书、DNS、路由和文件日志路径需位于该挂载目录下；临时文件可写入 `/tmp`。

使用 Linux `host` 网络，不需要列出或映射面板动态下发的 TCP / UDP 端口。容器直接占用宿主机端口，需要检查防火墙和端口冲突。面板若在同一主机的 `panel-admin/docker-compose.yml` 中运行，可使用其已发布的 `http://127.0.0.1:8080`；其他主机填写节点实际可达的面板地址。

| 环境变量 | 默认值 | 用途 |
| --- | --- | --- |
| `XRAYR_IMAGE` | `xrayr:local` | 本地构建标签或已有发布镜像 |
| `XRAYR_CONFIG_DIR` | `./node` | 宿主机配置与证书目录 |
| `XRAYR_VERSION` / `XRAYR_COMMIT` / `XRAYR_BUILD_TIME` | `dev` / `unknown` / `unknown` | 本地构建时注入版本信息 |
| `XRAYR_UID` / `XRAYR_GID` | `0` / `0` | 容器运行用户与组 |
| `TZ` | `UTC` | 容器时区 |

变量可在 shell 或根目录 `.env` 设置，`.env` 和 `node/` 已加入 Git 忽略。不要把节点密钥写进 Dockerfile 或构建参数。

容器默认使用 root，保留低端口绑定与配置目录读写所需的 `NET_BIND_SERVICE`、`DAC_OVERRIDE`，其余 capability 全部移除。根文件系统只读，配置卷可写以支持证书续期；同时启用禁止提权、进程数量限制和日志轮转，停止等待 90 秒。切换到非 root UID/GID 前，应调整整个配置目录的所有者，使用高于 1023 的监听端口；证书优先使用 DNS 验证或外部签发，并检查实际运行权限。

`panel-admin/docker-compose.yml` 独立部署管理后台、MySQL 和 Redis；节点无需安装这两个数据服务，也无需与面板放在同一台机器。

### 镜像构建与发行包

Dockerfile 使用 BuildKit 的模块和编译缓存，先下载依赖再复制源码；构建上下文排除面板前端、开发工具、测试、GeoIP / GeoSite 和本地密钥。编译在构建主机执行 Go 交叉编译，CA 与时区数据也在本机阶段准备，多架构构建不需要 QEMU。

单独构建镜像或构建其他目标：

```bash
docker build --build-arg VERSION=dev -t xrayr:local .
docker buildx build --platform linux/amd64,linux/arm64 \
  --tag YOUR_REGISTRY/xrayr:YOUR_TAG --push .
```

第二条命令需要先替换仓库与标签并配置推送权限。镜像不内置路由数据；使用 `geoip:` / `geosite:` 规则时，自行将与规则匹配的 `geoip.dat`、`geosite.dat` 放到挂载目录，程序会以主配置所在目录作为核心资源目录。

发行包中的 [compose.yml](https://github.com/Albert-Zhan/xrayR/blob/dev/release/compose.yml) 是仅运行镜像的示例，默认挂载 `/etc/XrayR`，没有源码构建步骤。从源码查看该模板时位于 `release/compose.yml`。准备配置目录后，将 `XRAYR_IMAGE` 设为实际存在的 `ghcr.io/albert-zhan/xrayr:<tag>`，先 `docker compose -f compose.yml pull`，再校验和启动；私有镜像需先配置 GHCR 读取权限。当前源码的本地构建不会自动发布镜像。

### 数据与端口

持久保存整个 `/etc/XrayR`，包括 `config.yml`、路由 / DNS 文件、`certs/<NodeID>/` 中的文件证书及 `cert/` 下的 ACME 账户、产物和托管证书缓存（`cert/managed/`）。文件型日志若配置在该目录也会保留。镜像不内置生产面板配置或生产证书。

| 功能 | 需要的连通性 |
| --- | --- |
| 面板同步与流量上报 | 节点到 `ApiHost` 的 HTTP(S) |
| 代理服务 | 客户端或前置服务到面板指定的节点端口；SS 的 UDP 需单独放行 UDP |
| Redis 全局 IP 限制 | 节点到配置的 Redis 地址 |
| HTTP-01 自动签发 | 域名解析到验证主机，公网 TCP 80 可达且未被其他程序占用 |
| TLS-ALPN-01 自动签发 | 公网 TCP 443 可达且可供验证监听使用 |
| DNS-01 自动签发 | 节点到 DNS 服务商及 DNS / ACME 服务；不需要 HTTP 验证端口 |

已有代理监听占用 443 时，TLS-ALPN 续签可能冲突；这类部署优先使用 DNS 验证或外部签发的文件证书。

## 升级、回退与备份

1. 记录当前 `XrayR version`，备份 `/etc/XrayR`、服务文件和旧二进制；容器记录当前镜像 tag / digest。
2. 阅读[迁移说明](migration.md)，转换旧配置后用新二进制执行 `--check`。该检查不能代替真实面板和代理验证。
3. 正常停止服务，等待连接收尾及最终流量上报后再替换二进制或镜像。
4. 启动后核对日志、监听端口、代理转发和面板计量；失败时恢复旧二进制及其匹配配置。

例如备份配置到 root 用户目录：

```bash
sudo tar -czf /root/xrayr-config-backup.tar.gz -C /etc XrayR
sudo cp /usr/local/bin/XrayR /usr/local/bin/XrayR.previous
sudo systemctl stop XrayR
# 安装已校验的新二进制后：
sudo systemctl start XrayR
```

同时备份停止后的状态目录（默认配置目录的 data/，systemd 示例为 /var/lib/xrayr）；备份不包含尚未采集或尚未落盘的流量。配置重载会中断连接；已落盘批次可在面板恢复后补报，容量不足时未落盘数据仍有风险。Xray-core 编译在本程序内，升级核心需要升级整个 XrayR 构建产物。

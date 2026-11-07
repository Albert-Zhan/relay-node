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

### 本地构建

在源码仓库根目录运行：

```bash
docker build --build-arg VERSION=dev -t xrayr:local .
```

提前准备宿主机 `/etc/XrayR/config.yml` 和证书。配置中的 `/etc/XrayR/...` 是容器内路径，通过同名目录挂载访问。

首次部署且目录中没有配置时，也可直接通过容器生成模板，再编辑生成的文件：

```bash
docker run --rm -v /etc/XrayR:/etc/XrayR xrayr:local init
```

命令沿用镜像的 `--config /etc/XrayR/config.yml` 输出位置，不访问面板。协议由面板下发。已有配置时直接编辑，或用 `--output /etc/XrayR/node.yml` 另存；正常运行默认仍读取 `config.yml`。

校验并启动：

```bash
docker run --rm --network host \
  -v /etc/XrayR:/etc/XrayR xrayr:local --check
docker run -d --name xrayr --restart unless-stopped --stop-timeout 90 \
  --network host -v /etc/XrayR:/etc/XrayR xrayr:local
docker logs --tail 100 -f xrayr
```

镜像入口已经包含 `XrayR --config /etc/XrayR/config.yml`，因此附加校验时只需要 `--check`。使用 Linux host 网络无需再配置 `-p`；容器与宿主机共享端口，监听冲突也会共享。

也可在构建镜像后使用 [Compose 示例](../release/compose.yml)：

```bash
docker compose -f release/compose.yml config
docker compose -f release/compose.yml up -d
```

该示例引用 `xrayr:local`，不自动构建。使用发布镜像时，将镜像名替换为实际存在的 `ghcr.io/albert-zhan/xrayr:<tag>`；私有镜像需要相应 GHCR 权限。容器默认以 root 运行，切换回 systemd 专用用户部署时要核对卷内文件所有者。

### 数据与端口

持久保存整个 `/etc/XrayR`，包括 `config.yml`、路由 / DNS 文件、`certs/<NodeID>/` 中的文件证书及 `cert/` 下的 ACME 账户和产物。文件型日志若配置在该目录也会保留。镜像不内置生产面板配置或生产证书。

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

备份不包含内存中尚未上报的流量。配置重载会中断连接；正常停止也不保证在面板持续不可用时保存未确认记录。Xray-core 编译在本程序内，升级核心需要升级整个 XrayR 构建产物。

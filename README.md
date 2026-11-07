# XrayR

[![CI](https://github.com/Albert-Zhan/xrayR/actions/workflows/ci.yml/badge.svg)](https://github.com/Albert-Zhan/xrayR/actions/workflows/ci.yml)
[English](README-en.md)

基于 [XrayR-project/XrayR](https://github.com/XrayR-project/XrayR) 的独立维护版本，使用 Xray-core 连接面板与代理节点。支持单进程管理多个面板和节点，提供用户同步、流量上报、节点及用户限速、在线 IP 限制、规则拦截和证书管理。

`main` 为稳定分支，`dev` 为开发和回归验证分支。此仓库的安装包、镜像和版本信息由本仓库构建；上游安装脚本不会安装此维护版本。首次正式发布前可从源码构建。

## 构建与运行

Go 版本及工具链以 [go.mod](go.mod) 为准，目前使用 Go 1.27.3 与 Xray-core v26.10.31。核心通过该发行版的提交 `a4a3dff5b20c` 固定到 Go 伪版本，避免 `@latest` 选到旧的 v1 标签。Docker 和 CI 使用相同工具链；开发验证优先覆盖 Linux amd64、arm64。

```bash
git clone https://github.com/Albert-Zhan/xrayR.git
cd xrayR
git switch dev
go build -o XrayR .
cp release/config/config.yml.example config.yml
# 修改面板地址、密钥、节点和证书配置后运行
./XrayR -c ./config.yml
```

本地配置校验不访问面板、不申请证书、不打开节点监听端口：

```bash
./XrayR -c ./config.yml --check
```

运行时仍会校验面板返回的节点、用户和规则。DNS、路由、自定义出入站文件路径按照配置填写；运行目录与配置目录不同的情况下，建议使用绝对路径。程序将配置文件所在目录用作 Xray 的资源目录及证书存储目录。

本地模拟面板和 GoLand / PowerShell 调试见 [dev/README.md](dev/README.md)。完整配置字段见 [配置示例](release/config/config.yml.example)。

## 面板和代理协议

面板适配器包含 SSpanel、NewV2board / V2board、PMpanel、Proxypanel、V2RaySocks、GoV2Panel、BunPanel。代理协议包含 VMess、VLESS、Trojan、Shadowsocks；支持的传输和安全设置取决于面板及当前固定的 Xray-core 版本。

状态、在线用户和违规记录能否上传，取决于面板接口的能力。例如当前 NewV2board 适配器实现节点配置、用户拉取、流量上传和规则读取，其状态、在线用户、违规上传方法未提供远程上报。节点本地设备限制和规则拦截仍可使用。

## 运行行为

- **策略接入**：保留 Xray-core 官方 Dispatcher，在出站管理层执行用户策略；自定义路由也经过相同的设备限制、限速和拦截检查。统计由官方 Dispatcher 负责，避免重复计数。受策略管理的连接关闭 splice，以使流量经过限速包装器。
- **带宽限制**：配置中的速率单位为 Mbps，内部转换为字节/秒。节点速率由节点内所有用户共享；用户速率由该用户的上下行连接共享。速率为 `0` 表示不限速。已有连接持有的令牌桶会随用户限速更新。
- **自动限速**：按两次计数器采集之间的实际时长计算平均速率；慢请求或更新期间的提前采集不会沿用固定轮询周期。用户状态通过当轮索引查找，已删除或替换的旧账户不再参与限速更新。
- **用户同步**：合法的空用户数组表示撤销全部用户；缺失、null 或无法解析的数据是接口错误。失败响应不更新 ETag，应用状态失败后重新获取配置。用户变更失败会尝试恢复已执行的变更；回滚也失败时，下一轮先重建缓存节点再请求面板。核心账户错误只输出 UID 和操作，不格式化可能包含凭据的原始错误。
- **配置重载**：保存主配置文件后先解析和准备新实例，失败时保留原实例。切换监听失败时使用已验证的旧节点快照恢复。成功重载会重建实例并中断现有连接，不保证无感切换。
- **节点恢复**：面板下发的节点更新在拆除或安装失败时尝试恢复缓存节点；未完成的清理会在后续轮询中重试，并先于面板请求执行，因此面板同时不可用时仍可恢复旧监听。端口持续被占用或底层删除持续失败时，恢复仍需等待故障解除。
- **流量上报**：计数器原子采集到内存待上报队列；请求期间新增字节进入下一轮。失败时保留队列，删除用户、更新节点和退出时收集剩余流量。配置重载时仍未确认的队列转交给对应节点；已移除节点的队列留在当前进程，重新加入同一面板地址、节点类型、节点 ID 后继续处理。
- **计量边界**：待上报队列目前保存在内存。进程崩溃、强制结束或退出时面板持续不可用，仍可能丢失未确认记录；面板已入账但响应丢失时，重试可能重复计费。严格持久化和去重需要节点落盘及面板幂等协议共同支持。
- **关闭**：SIGINT / SIGTERM 会取消轮询、关闭节点连接、收集计量并尝试最终上报。连接收尾及最终上报分别有超时边界，服务管理器应预留足够的停止时间。
- **面板诊断**：错误消息包含节点编号、操作和受控的错误类别，HTTP 错误保留状态码。开启 API 调试时只记录主机、方法、状态、耗时和响应大小，不输出请求头、查询参数或请求/响应正文。原始错误可通过 `errors.Is` / `errors.As` 检查，不应再将解包后的错误直接写入日志。

### 在线 IP 与跨节点设备限制

本地设备限制依据活跃连接的不同来源 IP。上报快照不会清空活跃连接；在线快照同时包含最近两分钟有活动的 IP。

等待 Redis 确认的连接只预留本地名额，不进入在线快照；拒绝或取消会撤销预留。此前已接入 IP 的近期记录保留原时间，不会被失败尝试延长。

启用 `GlobalDeviceLimitConfig` 后，Redis 通过 Lua 原子执行过期清理、数量检查和 IP 准入，活跃连接定期续租。相同用户跨节点共享 IP 租约，断开后租约最多保留 `Expiry` 秒。`Namespace` 未填写时使用面板 `ApiHost`；同一面板各节点应使用一致的命名空间和租约设置，不同面板部署应使用不同的命名空间。

```yaml
GlobalDeviceLimitConfig:
  Enable: true
  Namespace: my-panel
  FailClosed: false
  LeaseLossPolicy: allow
  LeaseLossGrace: 0
  RedisNetwork: tcp
  RedisAddr: 127.0.0.1:6379
  RedisDB: 0
  Timeout: 2
  Expiry: 60
```

以上字段放在节点的 `ControllerConfig` 内。`Timeout` 必须大于零，`Expiry` 至少为 3 秒。Redis 不可用时，`FailClosed: false` 记录错误并允许新连接；设为 `true` 则拒绝无法检查的新连接。网络分区及租约失效期间的严格全局配额仍取决于 Redis 可用性。

Redis 请求使用调用方与 `Timeout` 中较早的截止时间。续租被 Redis 明确拒绝时会告警；`LeaseLossPolicy: allow`（默认）保留已有连接，`disconnect` 则在 `LeaseLossGrace` 秒宽限期后中断该 IP 的连接，下一次续租检查时执行。成功续租会清除宽限计时。Redis 请求失败不等同于名额被拒绝，不会据此中断已有连接；`FailClosed` 只控制新连接准入。IP 租约失效和恢复期间仍可能短暂超额。

### SSPanel 自定义配置

`offset_port_node` 接受整数或十进制整数字符串，范围为 1–65535。历史字符串标志继续可用，`enable_vless`、`allow_insecure` 等字段也接受布尔值和数字 `0/1`。`allow_insecure` 是客户端订阅设置，不会关闭本节点的 TLS 校验。

WebSocket 支持 `ws-opts` 或 `ws_opts`，gRPC 支持 `grpc-opts` 或 `grpc_opts`。嵌套的 `path` / `grpc-service-name` 优先于旧版平铺的 `path` / `servicename`；未提供嵌套值时保留平铺值。每组选项只填写一种别名。同时提供两种别名会报错，避免配置歧义。

例如，在面板节点的 `custom_config` 中填写：

```json
{
  "offset_port_node": 8443,
  "network": "ws",
  "security": "tls",
  "enable_vless": true,
  "host": "tls.example.com",
  "ws-opts": {
    "path": "/proxy",
    "headers": {"Host": "ws.example.com"}
  }
}
```

节点证书仍由本地 `ControllerConfig.CertConfig` 管理。WebSocket 的 Host 及其他请求头独立传给传输层，不覆盖面板的顶层 `host`。SSPanel 的套餐、到期和流量倍率仍由面板决定；本项目上传原始上下行字节数，不重复乘流量倍率。

## 测试与维护

```bash
bash scripts/test.sh
# 不支持 race 的开发平台可运行：
XRAYR_RACE=0 bash scripts/test.sh
# 单独执行普通测试：
go test -timeout 3m ./...
```

race 检查使用正常的指针检查；新版核心已不需要旧 VLESS/Vision 处理器的 `checkptr` 豁免。

默认测试使用本地 HTTP、TCP 和内存 Redis，包括用户空列表、ETag、无效规则、请求取消、流量重试、并发设备准入、真实代理链路及重载回退。无需真实面板、DNS 云凭据或 ACME 证书服务。

历史上连接外部面板或申请真实证书的测试由 `integration` 构建标签隔离。仅在专用环境调整相应测试配置后显式运行，例如 `go test -tags=integration ./api/sspanel -run TestGetV2rayNodeInfo -timeout 30s`。其中旧 Controller 演示会等待系统信号，不应加入默认 CI。

`main` / `dev` 推送及 PR 执行静态检查、普通测试、race 和 Linux 双架构构建。普通依赖、Go 工具链及 Xray-core 升级应分别提交，并保留代理链路回归。

CodeQL 工作流具有 `contents: read`、`actions: read` 和 `security-events: write` 权限。公开仓库自动扫描；私有仓库需要先[具备并启用 GitHub Code Security](https://docs.github.com/en/code-security/reference/code-scanning/troubleshoot-analysis-errors/private-repository-enablement)，再在 Settings → Secrets and variables → Actions → Variables 设置 `ENABLE_CODEQL=true`。也可以启用 Code Security 后手动运行工作流并勾选 `run_codeql`，执行单次扫描。未启用时会明确显示未执行扫描的说明，不影响独立 CI 验证；启用后的扫描失败仍会使工作流失败。

## 发布与 Docker

带版本、提交和构建时间信息的本地构建：

```bash
VERSION=dev bash scripts/build.sh
./dist/XrayR version
```

发布 GitHub Release 后自动验证、交叉编译、上传 ZIP / SHA256SUMS，并发布 `ghcr.io/albert-zhan/xrayr` 多架构镜像。其他交叉编译目标沿用发行矩阵；Linux amd64、arm64 为持续构建验证目标。GeoIP / GeoSite 数据取自对应源码提交的 `release/config/`，不在打包期间下载可变的远程文件。

```bash
docker run -d --name xrayr --restart unless-stopped \
  -v /etc/XrayR:/etc/XrayR --network host \
  ghcr.io/albert-zhan/xrayr:<version>
```

私有仓库的镜像拉取需要相应 GHCR 权限。配置和证书目录通过卷保存，实际运行权限按宿主机部署方式设置。

## 上游与许可

保留上游来源及贡献记录。感谢 XrayR-project、Project X、V2Fly 及相关面板项目。许可证见 [LICENSE](LICENSE)，协议为 Mozilla Public License 2.0。

## 核心与依赖升级说明

- Xray-core v26.10.31 默认关闭 MPTCP；本模块还通过 `godebug multipathtcp=0` 关闭标准库监听的默认 MPTCP，覆盖 ACME 临时监听等路径；宿主机内核仍需由部署方维护更新。直接运行 `go get ...@latest` 不能代替核对上游发行提交。
- Freedom 出站默认阻断私网/回环目标。确有内网代理需求时，在节点 `ControllerConfig` 中显式设置 `AllowPrivateIP: true`。自定义出站遵循其自身的 `finalRules`；Shadowsocks-Plugin 内部转发仅放行所需回环地址。
- Shadowsocks 不再支持 `none` / `plain`。Shadowsocks 2022 多用户模式只支持 AES-128/256；`DisableIVCheck: true` 和已移除的 SRTP、TLS、UTP、微信、WireGuard 传输伪装头会返回错误，需修改旧配置后再启动。
- Lego 更新到 v4.35.2，继续使用 v4 API 和本仓库证书存储。Lego v5 的接口、账户和私钥格式迁移作为独立工作处理。
- 受控节点的 TLS 证书采用经过配对校验的不可变快照，避开固定核心的后台证书/OCSP 刷新竞态。控制器按原证书检查周期（`UpdatePeriodic` 分钟）续期并检测文件变更；变化时重建节点应用新证书，会中断原连接。目前不启用该核心的后台 OCSP 更新。自定义 TLS 入站需自行设置 `oneTimeLoading: true` 并在换证后重载配置。
- Go、核心、加密/传输和面板依赖的更新应分别评估。运行默认测试、race 和真实本地代理回归后，再执行目标平台构建；普通测试通过不代表已验证所有面板与云 DNS 服务商。

默认构建包含全部 Lego DNS 服务商。需要减小体积和依赖范围时，可构建精简版本：

```bash
GOFLAGS=-tags=dns_light bash scripts/build.sh dist/XrayR-light
go test -tags=dns_light -timeout 3m ./...
```

`dns_light` 仅支持 `alidns`、`cloudflare`、`dnspod`；HTTP / TLS 证书验证方式仍可使用。其他 DNS 服务商需要默认完整构建。证书路径、凭据配置方式不变。

CI 对实际构建的二进制执行固定版本的 `govulncheck`，新增公告、模块或版本匹配会失败；已有匹配通过显式基线跟踪，扫描记录保存在工作流产物中。基线不表示所有匹配均可利用或已经修复，详见 [漏洞检查与基线](security/README.md)。

# 维护指南

[项目首页](README.md) · [操作文档](docs/README.md) · [本地模拟面板](dev/README.md)

## 工作分支与代码入口

维护修改在 `dev` 上开发和验证，再按仓库发布安排合入默认分支或发布版本。Go 工具链及依赖版本以 `go.mod` 为准。

Go module 为 `github.com/Albert-Zhan/relay-node`，内部包导入、protobuf 的 `go_package` 与构建脚本的版本注入路径使用同一模块地址。模块整理不升级依赖，依赖变更单独验证。

项目名称为 RelayNode，可执行文件、systemd 服务、镜像与发布包使用 `relay-node`，部署变量使用 `RELAY_NODE_*`。面板扩展命名空间为 `extensions.relay_node`，节点版本字段为 `relay_node_version`。涉及接口和存储变更时，同步验证 RelayPanel 与节点。

| 目录                               | 职责                                       |
| ---------------------------------- | ------------------------------------------ |
| `cmd/`                             | CLI、主配置读取、文件监听、退出信号        |
| `panel/`                           | SSPanel 连接配置、核心配置、实例启动与重载 |
| `api/`                             | SSPanel WebAPI、数据转换与受控诊断         |
| `service/controller/`              | 节点准备、用户同步、计量、证书与故障恢复   |
| `app/mydispatcher/`                | 官方路由出站管理器上的策略接入             |
| `common/limiter/` / `common/rule/` | 速率、IP 租约与目标规则                    |
| `common/mylego/`                   | 证书签发、存储与 DNS 服务商选择            |
| `release/`                         | 示例配置、服务模板、发行资源               |
| `tools/mockpanel/`                 | 手动开发用模拟面板                         |

## 验证命令

```bash
bash scripts/test.sh
python3 scripts/test_vulnerability_baseline.py
bash scripts/security.sh
```

`test.sh` 执行 gofmt 检查、依赖下载、模块整洁检查、vet、普通测试、正常指针检查下的 race 和本机构建，再验证实际 CLI 初始化与本地校验。race 需要受支持的本机目标与 C 编译器；本机条件不足时可使用 `RELAY_NODE_RACE=0`，提交说明中注明原因。CI 仍运行完整检查。

默认测试使用隔离的本地 HTTP/TCP、内存 Redis 和临时证书，不需要真实面板或云凭据。`integration` 标签隔离的证书演示可能申请真实证书或等待进程信号，只在专用环境按目标用例运行。

代理策略、计量和生命周期变更应补覆盖真实数据流或故障恢复的回归。SSPanel 参数变更除解析测试外，要核对实际监听、客户端参数、流量上报和 ETag 提交时机。

性能基准可按目标包运行：

```bash
go test ./common/rule ./common/trafficqueue ./common/limiter ./service/controller \
  -run '^$' -bench 'Benchmark(DomainRuleMiss|QueueEnqueueBacklog|UnlimitedWait|TrafficFlushMemory|CollectTrafficAutoLimit|UserNotModified)$' -benchmem
```

基准覆盖域名规则未命中、队列积压、无限速数据块等待、内存计量分批、自动限速流量采集和用户 304。结果用于比较相同环境下的实现，不代表节点真实吞吐。队列汇总必须随明细事务提交或回滚；规则优化仍须保留全部匹配规则的审计结果。

## 构建与打包

```bash
VERSION=dev bash scripts/build.sh
GOOS=linux GOARCH=arm64 bash scripts/build.sh dist/relay-node-arm64
VERSION=dev bash scripts/package.sh
```

构建脚本注入版本、提交和构建时间。发行文件名映射位于 `scripts/release-targets.json`。打包另需 `jq`、`zip`、`sha256sum` 等命令，会携带当前提交的配置资源和操作文档；GeoIP / GeoSite 不在打包过程中远程下载。`SOURCE_DATE_EPOCH` 可指定归档文件时间。

DNS 验证仅支持 `alidns`、`cloudflare`、`dnspod`，源码构建、发行包与 Docker 镜像使用同一组服务商。核心以 Go 模块嵌入，不能通过替换一个外部 `xray` 文件升级。

`cmd/distro/all` 显式注册节点核心组装需要的应用，并保留自定义入站、出站可能使用的代理及传输组件。Commander、命令服务、metrics、reverse 没有节点配置入口，不在这里重复引入；Xray 的 `infra/conf` 仍会间接引用并注册这些包，删除显式导入不代表它们已从二进制移除。进一步裁剪需要调整上游配置解析依赖。

## 工作流与发布

- `ci.yml`：`main` / `dev` 推送与 PR 的测试、漏洞基线检查和 Linux amd64/arm64 构建；另构建两个架构的 Docker 镜像，并在 amd64 运行 Compose 初始化、配置保护、只读文件系统、模拟面板监听和正常停止检查。
- `release.yml`：统一完成发布前验证，再交叉编译并上传 ZIP 与 `SHA256SUMS`，同时调用镜像构建；手动运行只产生工作流产物，不发布 Release 或镜像。
- `docker.yml`：由 Release 工作流复用其验证结果后调用，构建多架构 GHCR 镜像；镜像名从当前仓库推导。
- `codeql-analysis.yml`：公开仓库自动运行；私有仓库需要符合 GitHub Code Security 的授权条件并启用代码扫描，再设 `ENABLE_CODEQL=true`，或启用后手动勾选 `run_codeql`。显示跳过不代表完成扫描。
- Dependabot：每周检查后端 Go module 和 Actions，每月检查节点 Dockerfile。Go / Actions 的 minor、patch 分组减少 PR 数；Xray-core 与 Lego 保持单独评估，major 更新单独提交。没有自动合并。GitHub 从默认分支读取配置；`dev` 中调整的目标分支、周期等，要进入默认分支后才按该配置执行。

CodeQL 检查项目代码中的安全问题，Dependabot 提议依赖更新，`govulncheck` 检查已知 Go 依赖漏洞，职责不同。保留 CodeQL 作为可选入口，不要求没有相应授权的私有仓库开启；Dependabot 建议保持启用，并逐项审阅升级与 CI 结果。参见 [CodeQL 可用范围](https://docs.github.com/en/code-security/concepts/code-scanning/codeql/codeql-code-scanning)和 [Dependabot 配置](https://docs.github.com/en/code-security/reference/supply-chain-security/dependabot-options-reference)。

在 Linux Docker 主机验证节点镜像：

```bash
docker build -t relay-node:ci .
bash scripts/test-docker.sh relay-node:ci
```

测试需 Go、Python 3、curl 和 Compose v2，模拟面板与代理仅监听本机回环地址。多架构镜像构建不需要模拟器；CI 的 arm64 检查确认构建产物架构，容器运行回归在 amd64 执行。

交叉编译目标以工作流矩阵为准，矩阵配置不等于所有平台都完成真实运行验证。发布前核对所有所需目标及镜像任务结果，不只检查某一个绿色 job。

面板的构建、数据库与浏览器验证在 [RelayPanel 仓库](https://github.com/Albert-Zhan/relay-panel) 独立维护。需要节点联调时，按其维护指南提供本仓库构建的节点二进制与 Xray 客户端。

## 依赖、兼容与文档

自有 JSON 处理使用 `encoding/json/v2`，原始 JSON 使用 `encoding/json/jsontext.Value`。SSPanel HTTP 编解码显式接入 v2；给 Xray 核心模型生成配置时保留 nil 集合的 `null` 语义，避免改变 `clients` / `users` 等字段的含义。

普通依赖、Go 工具链和 Xray-core 升级分别评估。更新核心要核对发行提交与实际 Go 模块版本，检查面板参数、协议 API、真实代理链路、TLS / REALITY、SS2022 和目标架构。漏洞扫描基线规则见 [security/README.md](security/README.md)。

面板节点仅支持 VMess、VLESS、Trojan 和 SS2022 AES-128/AES-256，不支持传统 Shadowsocks、SS2022 多用户 ChaCha20 及其他传输伪装头。自定义核心入站、出站通过独立 JSON 文件加载。MPTCP 默认由固定核心及模块 `godebug` 关闭。证书使用控制器管理的快照，未启用核心的后台 OCSP 刷新；修改这些行为需要对应回归。

修改配置时同步更新字段参考、相关操作说明和 `config.yml.example`。首页保持导航与快速运行，详细行为集中在对应文档。项目尚未正式发布，文档说明当前能力，不追加开发轮次、修复经过或逐功能升级记录。协议版本、数据格式与依赖兼容基线须保留。发行包会附带 `docs/`，新增相对链接时也要检查归档内是否有对应文件。

默认示例只有 ApiHost、ApiKey、NodeID；可选后端参考在 `config.full.yml.example`，协议由面板下发。`release/config` 嵌入同源模板供 `relay-node init` 读取。主配置通过严格 YAML / mapstructure 解码到文件模型，再转换为内部运行模型；不要把内部字段重新暴露为面板协议覆盖。

SSPanel 基线见 [docs/sspanel.md](docs/sspanel.md)。更新适配前重新核对 master 的节点、用户、认证和计量接口，记录核对提交。sort=0 的传统 SS 多端口和 sort=2 的 TUIC 不支持；不要通过猜测协议或静默降级处理它们。RelayPanel 通过同一 WebAPI 和显式扩展能力接入。

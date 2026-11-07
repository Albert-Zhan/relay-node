# 维护指南

[项目首页](README.md) · [操作文档](docs/README.md) · [本地模拟面板](dev/README.md)

## 工作分支与代码入口

维护修改在 `dev` 上开发和验证，再按仓库发布安排合入默认分支或发布版本。Go 工具链及依赖版本以 `go.mod` 为准。

| 目录 | 职责 |
| --- | --- |
| `cmd/` | CLI、主配置读取、文件监听、退出信号 |
| `panel/` | 面板集合、核心配置、实例启动与重载 |
| `api/` | 面板接口、数据转换与受控诊断 |
| `service/controller/` | 节点准备、用户同步、计量、证书与故障恢复 |
| `app/mydispatcher/` | 官方路由出站管理器上的策略接入 |
| `common/limiter/` / `common/rule/` | 速率、IP 租约与目标规则 |
| `common/mylego/` | 证书签发、存储与 DNS 服务商选择 |
| `release/` | 示例配置、服务模板、发行资源 |
| `tools/mockpanel/` | 手动开发用模拟面板 |

## 验证命令

```bash
bash scripts/test.sh
go test -tags=dns_light -timeout 3m ./...
python3 scripts/test_vulnerability_baseline.py
bash scripts/security.sh
```

`test.sh` 执行 gofmt 检查、依赖下载、vet、普通测试、正常指针检查下的 race 和本机构建。race 需要受支持的本机目标与 C 编译器；本机条件不足时可使用 `XRAYR_RACE=0`，提交说明中注明原因。CI 仍运行完整检查。

默认测试使用隔离的本地 HTTP/TCP、内存 Redis 和临时证书，不需要真实面板或云凭据。`integration` 标签隔离的历史演示可能连接外部面板、申请真实证书或等待进程信号，只在专用环境按目标用例运行。

代理策略、计量和生命周期变更应补覆盖真实数据流或故障恢复的回归。SSPanel 参数变更除解析测试外，要核对实际监听、客户端参数、流量上报和 ETag 提交时机。

## 构建与打包

```bash
VERSION=dev bash scripts/build.sh
GOOS=linux GOARCH=arm64 bash scripts/build.sh dist/XrayR-arm64
VERSION=dev bash scripts/package.sh
```

构建脚本注入版本、提交和构建时间。打包另需 `jq`、`zip`、`sha256sum` 等命令，会携带当前提交的配置资源和操作文档；GeoIP / GeoSite 不在打包过程中远程下载。`SOURCE_DATE_EPOCH` 可指定归档文件时间。

`dns_light` 只包含 `alidns`、`cloudflare`、`dnspod`，完整与精简版本应分别验证。核心以 Go 模块嵌入，不能通过替换一个外部 `xray` 文件升级。

## 工作流与发布

- `ci.yml`：`main` / `dev` 推送与 PR 的测试、漏洞基线检查、精简版本和 Linux amd64/arm64 构建。
- `release.yml`：发布 GitHub Release 后验证、交叉编译并上传 ZIP 与 `SHA256SUMS`；手动运行只产生工作流产物，不自动发布 Release。
- `docker.yml`：仅在 Release 发布时验证并推送多架构 GHCR 镜像，镜像名从当前仓库推导。
- `codeql-analysis.yml`：公开仓库自动运行；私有仓库先启用 GitHub Code Security，再设 `ENABLE_CODEQL=true`，或启用后手动勾选 `run_codeql`。显示跳过不代表完成扫描。
- Dependabot：GitHub 从默认分支读取配置；`dev` 中调整的目标分支、周期等，要进入默认分支后才按该配置执行。

交叉编译目标以工作流矩阵为准，矩阵配置不等于所有平台都完成真实运行验证。发布前核对所有所需目标及镜像任务结果，不只检查某一个绿色 job。

## 依赖、兼容与文档

普通依赖、Go 工具链和 Xray-core 升级分别评估。更新核心要核对发行提交与实际 Go 模块版本，检查面板参数、协议 API、真实代理链路、TLS / REALITY、SS2022 和目标架构。漏洞扫描基线规则见 [security/README.md](security/README.md)。

当前代码不接受已移除的 Shadowsocks `none/plain`、SS2022 多用户 ChaCha20、`DisableIVCheck: true` 及旧的部分传输伪装头。MPTCP 默认由固定核心及模块 `godebug` 关闭。证书使用控制器管理的快照，未启用核心的后台 OCSP 刷新；不要绕过相关回归直接恢复旧机制。

修改配置时同步更新字段参考、相关操作说明和 `config.yml.example`。首页保持导航与快速运行，具体行为放到对应文档，避免把历史修复过程持续堆积到 README。发行包会附带 `docs/`，新增相对链接时也要检查归档内是否有对应文件。

默认示例只包含常用必需项；高级参数在 `config.full.yml.example`，SS2022 / REALITY 各有独立模板。`release/config` 的 Go 资源包嵌入这些同源模板，供 `XrayR init` 读取，不另行维护一份 CLI 配置副本。新增模板时同时更新 profile 映射与生成结果校验。

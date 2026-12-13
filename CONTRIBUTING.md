# 贡献指南

[项目首页](README.md) · [使用文档](docs/README.md) · [本地调试](dev/README.md)

使用 `go.mod` 指定的工具链，通过分支和 PR 开发验证；共享修改同步至 `main` 与 `licensed`，保留授权版独立校验。Go module 为 `github.com/Albert-Zhan/relay-node`，构建产物为 `relay-node`。

## 代码结构

| 目录 | 职责 |
| --- | --- |
| `cmd/` | CLI、配置读取、文件监听和退出信号 |
| `panel/` | 面板接入、核心组装、实例启动与重载 |
| `api/` | RelayPanel 节点 API v1、数据转换和诊断 |
| `service/controller/` | 用户同步、计量、证书及节点生命周期 |
| `app/mydispatcher/` | 出站管理器上的用户策略 |
| `proxy/anytls/` | 可选 AnyTLS 入站、会话和 UoT 到 Xray 的适配 |
| `common/limiter/` / `common/rule/` | 限速、来源 IP 租约和目标规则 |
| `common/trafficqueue/` | 流量与审计事件持久化 |
| `common/managedcert/` | 面板证书校验与缓存 |
| `release/` | 配置模板、服务文件和发行资源 |
| `tools/mockpanel/` | 本地模拟面板 |
| `tools/mocklicense/` | 仅供测试的回环授权端点 |

## 验证

原生 Windows 构建见 [Windows 本地开发](docs/deployment.md#windows-本地开发)。

```bash
bash scripts/test.sh
BUILD_TAGS=with_anytls bash scripts/test.sh
python3 scripts/test_vulnerability_baseline.py
bash scripts/security.sh
```

`test.sh` 检查格式、模块、vet、普通测试和 race，构建后验证 CLI 初始化与配置校验。race 需要支持的本机目标与 C 编译器；必要时可用 `RELAY_NODE_RACE=0` 跳过，并在 PR 中注明。HY2 的已知上游 race 和升级要求见[部署说明](docs/deployment.md#hy2-已知限制)，遇到该竞态不可将测试标为全部通过。漏洞扫描说明见 [security/README.md](security/README.md)。

默认测试使用本地 HTTP/TCP、内存 Redis 和临时证书。证书缓存测试使用临时目录，不申请真实证书。交互调试见[模拟面板](dev/README.md)；与实际节点、客户端的联调由 [RelayPanel 贡献指南](https://github.com/Albert-Zhan/relay-panel/blob/main/CONTRIBUTING.md)说明。

在 Linux Docker 主机使用本地测试授权端点验证容器：

```bash
fixture_dir=$(mktemp -d)
(
  set -a
  RUNNER_TEMP="$fixture_dir" GITHUB_ENV="$fixture_dir/env" bash scripts/ci-license.sh
  source "$fixture_dir/env"
  set +a
  docker build -t relay-node:ci \
    --build-arg LICENSE_URL="$RELAY_NODE_LICENSE_URL" \
    --build-arg LICENSE_PUBLIC_KEY="$RELAY_NODE_LICENSE_PUBLIC_KEY" .
  bash scripts/test-docker.sh relay-node:ci
)
rm -rf "$fixture_dir"
```

按需比较性能：

```bash
go test ./common/rule ./common/trafficqueue ./common/limiter ./service/controller \
  -run '^$' -bench . -benchmem
```

## 构建与发布

在授权版中，先按[快速开始](README.md#快速开始)获取授权服务地址和公钥，通过环境变量 `RELAY_NODE_LICENSE_URL`、`RELAY_NODE_LICENSE_PUBLIC_KEY` 传入构建脚本。Release 工作流读取同名仓库变量。私钥和用户授权码不参与构建。

```bash
VERSION=dev bash scripts/build.sh
GOOS=linux GOARCH=arm64 bash scripts/build.sh dist/relay-node-arm64
VERSION=dev bash scripts/package.sh
VERSION=dev BUILD_TAGS=with_anytls bash scripts/package.sh
bash scripts/package-source.sh
```

发布时从干净的同一提交构建标准包和 AnyTLS 包。源码归档从 `HEAD` 导出，包含 vendor 依赖，不包含工作区未提交的内容。构建注入版本、提交和时间。打包还需 `jq`、`zip`、`sha256sum`，正式 ZIP 仅发布 Linux amd64、arm64，其他可用平台可按需手动打包。当前 SQLite 依赖不支持 MIPS。归档包含 YAML 模板和使用文档，不附带开发示例或默认离线 Geo 文件；`scripts/release-targets.json` 定义文件名。`SOURCE_DATE_EPOCH` 可指定归档时间。

| 工作流 | 内容 |
| --- | --- |
| `ci.yml` | 测试、漏洞检查、发行包与 Linux amd64/arm64 构建；amd64 容器运行回归 |
| `release.yml` | 发布前验证、交叉编译、ZIP / 校验和及镜像发布；手动运行仅生成工作流产物 |
| `docker.yml` | Release 工作流调用，构建并发布以仓库名命名的多架构 GHCR 镜像 |
| `codeql-analysis.yml` | 公开仓库运行 CodeQL；受支持的私有仓库可通过 `ENABLE_CODEQL` 或手动入口启用 |

跨平台发布以工作流矩阵和实际任务结果为准。

## 修改约定

- 自有 JSON 使用 `encoding/json/v2`，原始 JSON 使用 `encoding/json/jsontext.Value`；传给 Xray 核心的 nil 集合保持 `null` 语义。
- UUID 使用标准库 `uuid`；流量批次和审计事件使用 UUID v4，重试保留原 ID 与正文。
- 配置字段以 `release/config` 模板和[配置参考](docs/configuration.md)为准；协议、端口及用户限制由面板提供。
- 面板扩展使用 `extensions.relay_node`，节点版本字段为 `relay_node_version`。接口变更同步验证 RelayPanel；接口与协议见[面板对接](docs/relaypanel.md)。
- 协议、策略和生命周期变更需覆盖实际转发、计量、撤权、暂停恢复与重载。依赖更新要核对核心 API 和目标架构。
- 文档按使用场景维护，首页提供快速开始，字段定义和详细行为集中在对应页面。发行包附带 `docs/`，新增相对链接需检查归档内目标。

# 托管 Geo 资源

面板统一管理 Geo 文件版本，Node 只下载当前绑定或候选任务授权的固定摘要资源。节点向支持该功能的面板上报 `geodata_version=1`；GeoSite 与 GeoIP 文件保存在主配置目录下 `egress-assets/<sha256>.dat`，下载通过节点自身的 Bearer 凭证，不经过任意资源 URL。SHA256 与 16 MiB 大小检查通过后原子改名，候选规则先编译，再由面板灰度切换。

默认 ZIP 和 Docker 镜像均不内置离线 Geo 文件。本地自定义路由需要 Geo 时，请单独提供匹配的 `geoip.dat` / `geosite.dat`。从源码执行 `INCLUDE_OFFLINE_GEO=1 bash scripts/package.sh` 可将仓库 `release/config/` 中的快照打入 ZIP。离线文件仅在摘要与策略完全相同时被托管策略复用。本地自定义路由仍可使用根目录文件。不要启用其他定时器覆盖托管摘要文件。

`StateDir` 及配置目录下需要写入的 `egress-assets/`、`cert/` 子目录必须持久化并可写；配置根目录可保持只读。节点每小时清理托管缓存，保留核心当前使用的所有文件、最近使用 7 天的文件，以及另外 6 份最近未引用文件。预检候选文件会刷新使用时间；根目录的离线文件不会被清理。面板拥有独立的版本保留与恢复规则。

在线预检命令、停服要求、自动部署回退和已知 HY2 限制集中在[部署前检查与验收](deployment.md#部署前检查与验收)。GeoIP 仅匹配目标 IP；托管路由保持 `AsIs`，不为 GeoIP 主动解析域名。

面板配置、灰度/回退流程、离线节点确认与旧资源恢复见 [RelayPanel Geo 资源管理](https://github.com/Albert-Zhan/relay-panel/blob/main/docs/geodata.md)。

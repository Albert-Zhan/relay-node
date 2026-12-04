# 托管 Geo 与上线预检

面板统一管理 Geo 文件版本，Node 只下载当前绑定或候选任务授权的固定摘要资源。升级节点后向支持该功能的面板上报 `geodata_version=1`；GeoSite 与 GeoIP 文件保存在主配置目录下 `egress-assets/<sha256>.dat`，下载通过节点自身的 Bearer 凭证，不经过任意资源 URL。SHA256 与 16 MiB 大小检查通过后原子改名，候选规则先编译，再由面板灰度切换。

ZIP 随附的 `geoip.dat` / `geosite.dat` 来自本仓库 `release/config/`；Docker 不内置它们，嵌入 Xray Go 核心也不嵌入数据。离线文件仅在摘要与策略完全相同时被托管策略复用。本地自定义路由仍可使用根目录文件。不要启用其他定时器覆盖托管摘要文件。

主配置目录及 `StateDir` 必须持久化并可写。节点每小时清理托管缓存，保留核心当前使用的所有文件、最近使用 7 天的文件，以及另外 6 份最近未引用文件。预检候选文件会刷新使用时间；根目录的离线文件不会被清理。面板拥有独立的版本保留与恢复规则。

```sh
# 不访问面板的本地配置检查
./relay-node --config /etc/relay-node/config.yml --check
# 停止正在使用同一状态目录的 Node 后，拉取真实面板配置并检查
./relay-node --config /etc/relay-node/config.yml --preflight
```

在线预检不会打开业务监听；检查当前面板配置、证书、规则资源与持久目录。授权版仍先校验授权，并将预检请求绑定授权生命周期。在线预检会下载文件及初始化/检查持久队列，请在停止业务实例后运行。

预检通过后正常启动，核对面板的实际应用摘要与监听状态，再以真实客户端验证默认出口、命中/未命中规则出口、IPv4/IPv6、UDP、媒体播放、审计、权限限制和流量计量。GeoIP 仅匹配目标 IP；托管路由保持 `AsIs`，不为 GeoIP 主动解析域名。

完整的面板配置、灰度/回退流程、离线节点确认、旧资源恢复和可执行 HTTPS 验收工具见 [RelayPanel Geo 资源与部署验收](https://github.com/Albert-Zhan/relay-panel/blob/main/docs/geodata.md)。预检和 HTTPS 通路检查均不会自动标记生产验收完成。

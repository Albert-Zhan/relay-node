# BitTorrent 与公共 Tracker

[文档目录](README.md) · [面板规则与识别边界](https://github.com/Albert-Zhan/relay-panel/blob/main/docs/bittorrent.md)

RelayNode 在新连接分发时执行面板的 `protocol: bittorrent` 组合规则：核心嗅探到 BT 协议或目标域名命中内置公共 Tracker 清单，任一满足即按规则拦截/记录。保持 `Backend.DisableSniffing: false` 才能使用协议识别；加密、混淆、IP Tracker 和 DHT 不能保证完整识别。

规则配置、审计 v2 协商、命中原因与去重行为统一见[面板说明](https://github.com/Albert-Zhan/relay-panel/blob/main/docs/bittorrent.md)。内置快照来源、固定版本与完整许可保留在 [public-trackers.txt](https://github.com/Albert-Zhan/relay-node/blob/licensed/common/audit/public-trackers.txt) 的数据头；不在运行时下载清单。更新清单时同步面板预览与 Node 执行快照，并随程序发布。

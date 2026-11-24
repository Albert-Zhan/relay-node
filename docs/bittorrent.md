# BitTorrent 与公共 Tracker

访问审计的 `protocol: bittorrent` 是一条组合规则：核心识别出 BitTorrent 协议，或目标域名命中内置公共 Tracker 清单，任一条件满足即按该规则的 `block` / `log` 动作处理。清单保留精确域名与域名后缀语义，不查询 DNS，也不在运行时下载文件。

公共 Tracker 快照来自 [v2fly/domain-list-community](https://github.com/v2fly/domain-list-community/blob/dfa5b1c2258289bdbee70d06352cca23b9bdac7f/data/category-public-tracker)，固定版本为 `dfa5b1c2258289bdbee70d06352cca23b9bdac7f`，共 437 条，按 MIT 许可证使用；来源和完整许可已保留在嵌入的数据文件头部。更新清单时应同步面板预览与节点执行所用的快照、版本常量和测试，然后随程序版本发布。

节点默认使用 `Backend.DisableSniffing: false` 开启嗅探，BT 协议识别要求保持嗅探开启；关闭嗅探后域名清单仍可匹配连接携带的域名。核心目前识别普通 TCP BT 握手与 UDP uTP 特征，加密、混淆、二次代理以及直接使用 IP 的 Tracker 不能靠此规则完整覆盖；DHT 也不属于域名清单。规则更新只影响新连接，不会因为编辑规则而重启整个 Xray 实例或断开全部连接。

协议规则使用审计 v2。面板通过 `extensions.relay_node.audit_rules_version=2` 声明能力，新节点收到声明后请求 `audit_version=2`。旧面板继续使用 v1；旧节点只接收自己支持的规则，BT 规则不会降级为空正则。面板期望规则版本包含 BT 规则，旧节点的实际规则版本因此会显示未同步。部署时先更新面板，再更新节点，确认规则版本一致。

命中原因 `bittorrent_protocol` / `public_tracker` 分别显示为“BT 协议” / “公共 Tracker”。原因随原事件落盘、重试和去重。没有原因字段的旧记录保留原有摘要；同一事件 ID 改变原因会被视为冲突。已经落盘的 v2 事件不会在旧面板上被静默改写，面板需恢复支持 v2 后才能补报。

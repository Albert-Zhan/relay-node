# 访问审计

访问审计由面板管理规则、XrayR 匹配连接目标、面板保存命中记录组成。它与记录管理员配置变更的“操作日志”分开。

## 使用

1. 同时更新 panel-admin 与 XrayR。面板启动时自动执行新增的 `003_detection.sql` 迁移；更新前备份数据库。
2. 登录后台 → **访问审计 → 规则管理 → 新建规则**。
3. 选择匹配方式、内容、动作，以及全部节点或一个指定节点。使用“测试匹配”检查目标，例如 `tcp:sub.example.com:443`；此测试不发起网络连接。
4. 保存后等待 XrayR 的下一次同步，默认周期见后端配置；现有连接不会因为新增规则而主动断开。
5. 在“命中日志”按节点、用户 ID、动作、规则名称或目标搜索。

规则不需要额外的节点配置。`Backend.DisableGetRule: true` 会关闭规则获取与安装。

| 方式 | 内容示例 | 行为 |
| --- | --- | --- |
| `domain` | `example.com` | 只匹配该域名 |
| `domain_suffix` | `example.com` | 匹配该域名和子域名，不匹配 `notexample.com` |
| `ip` | `192.0.2.10` / `2001:db8::1` | 匹配目标 IP；IPv4 映射地址会规范化 |
| `cidr` | `192.0.2.0/24` / `2001:db8::/32` | 匹配目标 IP 所属网段 |
| `regex` | `^tcp:.*:443$` | Go 正则，匹配包含网络和端口的目标字符串 |

域名会转换为小写 ASCII/IDNA，去除末尾的点；不填 URL、路径或通配符。IP/CIDR 规则检查连接目标中的 IP，不另外解析域名来检查其所有解析结果。多条规则命中时各自记录；任何一条 `block` 规则命中即拦截，`log` 规则不会覆盖拦截结果。

## 识别范围与限制

- 可以匹配连接中携带或节点嗅探得到的域名、IP。关闭嗅探、客户端只提供 IP、加密域名信息等都会影响域名可见性。
- 不读取完整 HTTPS URL、请求正文或加密载荷；不等同于 SSPanel 的明文载荷或十六进制载荷审计。
- 本地 `RuleListPath` 继续使用逐行 Go 正则，空行及 `#` 注释被忽略。本地规则 ID 为负数，只拦截，不向面板上报。
- 面板最多保存 1024 条未删除规则；规则内容最多 4096 字节。空规则、未知类型/动作、无效正则被拒绝。XrayR 获取或安装失败时保留上一版有效规则，首次启动没有有效规则时会返回错误。
- 规则在新连接分发时执行；一个连接内多次 HTTP 请求不等于多次命中。日志不是完整访问历史。

## 日志与重试

XrayR 在每个采集周期按用户、规则、目标、动作聚合命中次数和首次/最近时间。日志包含用户 ID、节点 ID、规则名称快照、目标、动作、次数与时间；不采集载荷正文。

每个聚合事件有稳定的 `event_id`。失败重试继续使用相同 ID，面板按 `(node_id, event_id)` 去重，不重复增加次数。每批最多 200 条。未确认事件保存在进程内存；每个节点采集器最多缓存 4096 个不同组合，达到上限时仍执行拦截，可能省略新增组合的日志；重试缓冲也有上限。因此显示的是已接收到的命中数量，不能承诺完整计数或进程崩溃后的日志恢复。

管理员可按保留天数手动清理旧日志，每次最多 5000 条，按面板接收时间判断。首版没有自动清理任务；应根据使用量定期清理或归档。删除规则为软删除，保留历史命中，也允许节点补报旧规则结果。

## 节点接口

`GET /mod_mu/func/detect_rules?key=...&node_id=...&audit_version=1` 返回启用的全局规则和该节点规则，支持 ETag / 304：

```json
{"ret":1,"data":[{"id":1,"match_type":"domain_suffix","value":"example.com","action":"block"}]}
```

动作是 `block` 或 `log`。旧客户端未携带 `audit_version=1` 时，仅收到可兼容的 `regex + block` 规则；结构化规则、仅记录规则不会被转换为可能误拦截的空正则。生产使用结构化规则前需要同时更新节点。

`POST /mod_mu/users/detectlog?key=...&node_id=...`：

```json
{"data":[{"list_id":1,"user_id":2,"event_id":"12345678-1234-4321-8123-123456789abc","destination":"tcp:sub.example.com:443","action":"block","count":3,"first_seen":1794050000,"last_seen":1794050010}]}
```

时间为 Unix 秒。面板验证节点鉴权、用户历史绑定、规则 ID、事件 ID 和字段范围，整批事务写入。旧式只含 `list_id/user_id` 的上报也会保存，但没有目标、真实命中次数或重试去重能力。新版 XrayR 连接 PHP SSPanel 仍使用原有接口；传统规则仅按目标正则执行，十六进制载荷类型会明确报错，不宣称载荷审计兼容。

管理员接口统一使用现有登录 Cookie、CSRF 和 Origin 校验：

| 方法 | `/api/admin` 路径 | 用途 |
| --- | --- | --- |
| GET / POST | `/detection/rules` | 分页查询 / 新建规则 |
| PUT / DELETE | `/detection/rules/:id` | 更新、启停 / 删除规则 |
| POST | `/detection/test` | 离线测试目标匹配 |
| GET | `/detection/logs` | 分页查询命中日志 |
| POST | `/detection/logs/cleanup` | `{"days":30}`，清理旧日志 |

规则请求字段为 `name/match_type/value/action/enabled/node_id`；`node_id=0` 表示全部节点。测试请求使用 `match_type/value/action/destination`。日志查询支持 `page/page_size/node_id/user_id/rule_id/action/q`；规则查询支持 `page/page_size/q`。清理及规则写操作另存管理员操作日志。

## 验证

Go 集成测试使用 `PANEL_TEST_MYSQL_DSN` 和 `PANEL_TEST_REDIS_URL` 创建隔离数据库验证迁移、接口、节点隔离、去重和清理。浏览器测试验证规则创建、测试、启停、无效输入和删除。

真实流量脚本仅用于独立测试面板：

```bash
PANEL_TEST_ADMIN_PASSWORD='测试账户密码' python3 scripts/detection-interop.py \
  --panel-url http://127.0.0.1:8080 --xrayr ../dist/XrayR --client ../dist/xray-client
```

脚本创建两个节点、用户和规则，验证域名放行记录、域名拦截、CIDR 拦截、节点范围、规则停用/删除与命中入库，结束后删除测试资源。主仓库 CI 会通过 `test-browser.sh` 执行此脚本。

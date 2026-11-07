# 结构与扩展

本目录是独立应用，不依赖父目录 Go 包，也不修改 XrayR 的 Go 依赖。后续拆仓库时移动本目录，修改 go.mod 的 module 与内部 import 前缀，并迁移专属 CI 即可；数据库与 Compose 卷要单独迁移。

| 目录 | 职责 |
| --- | --- |
| `cmd/panel` | init-env、启动、信号关闭 |
| `internal/config` | 环境配置、来源校验基础配置 |
| `internal/secret` | 密钥生成与 AES-GCM 带用途认证的加密 |
| `internal/protocol` | 协议验证、SSPanel runtime 映射、客户端出站导出 |
| `internal/store` | GORM 持久层、事务、计费、SQL 迁移 |
| `internal/httpapi` | Gin 管理 API、会话 / CSRF、兼容节点接口 |
| `web/src` | React 管理后台，真实 API 数据 |
| `web/tests` | Playwright 管理流程测试 |

MySQL 是业务状态来源。Redis 不参与流量入账，宕机会影响登录、健康检查与在线展示，但不会让已提交的流量丢失。敏感字段在 MySQL 中加密，哈希只用于查询节点密钥；主密钥与数据库分开保管。主密钥指纹用于阻止误配置，首版没有在线主密钥轮换工具。

迁移使用显式 SQL 与校验和，不依赖 AutoMigrate 隐式变更。当前仅建表迁移，DDL 失败可重跑；后续数据迁移必须单独设计中断恢复。节点配置与用户修改、计费、敏感操作均在事务中提交，操作审计与配置修改同事务。

SSPanel 兼容层是临时的对接边界。未来加入 VLESS / REALITY 时，建议：

1. 在协议层增加有类型的配置，单独验证公私钥、short ID、目标地址和 flow；不向管理 API 开放任意 Xray JSON 或远程命令。
2. 新建 `/api/node/v1`，使用稳定的 protocol 标识与配置版本，避免再扩展 sort / custom_config 猜测字段。
3. 将配置下发、用户同步、流量上报分开定义；上报包含节点作用域的 batch_id、序列号和确认结果，事务内持久化去重记录。
4. 为配置变更增加 desired / applied 版本、节点确认与错误状态；现有 last_seen 只是拉取心跳。
5. 兼容 `/mod_mu` 一段时间，新增接口独立认证与版本协商。只有节点、面板、客户端导出都实现且通过联调后再开放 UI。

可按需增加：管理员恢复 CLI、MFA / 多管理员权限、历史归档、告警、节点配置校验与连接诊断、订阅分发、用户分组和周期配额重置。它们未作为首版已完成功能。

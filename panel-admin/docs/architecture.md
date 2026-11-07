# 结构与扩展

[项目首页](../README.md) · [接口规范](api.md) · [独立仓库配置](repository.md)

应用使用独立的 Go module、前端依赖、数据库迁移和构建流程，不依赖父目录 Go 包。当前仓库额外执行与 XrayR 的联调；独立仓库的构建与浏览器测试可单独运行。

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

MySQL 是业务状态来源。Redis 不参与流量入账，宕机会影响登录、健康检查与在线展示，但不会让已提交的流量丢失。敏感字段在 MySQL 中加密，哈希只用于查询节点密钥；主密钥与数据库分开保管。主密钥指纹用于阻止误配置，当前没有在线主密钥轮换工具。

迁移使用显式 SQL 与校验和，不依赖 AutoMigrate 隐式变更。当前仅建表迁移，DDL 失败可重跑；后续数据迁移必须单独设计中断恢复。节点配置与用户修改、计费、敏感操作均在事务中提交，操作审计与配置修改同事务。

SSPanel 兼容层提供 VLESS / REALITY 扩展，协议层进行组合验证与密钥生成；XrayR 接收有类型的 `vless_decryption` 和 `xhttp-opts`，不接受面板直接下发任意核心配置。REALITY 使用 X25519，VLESS Encryption 使用 ML-KEM-768，密钥都保存在已有加密 settings 中，不需要修改现有 SQL 迁移。

## 后续扩展

版本化 API 可使用 `/api/node/v1`，独立的 protocol / config_version 与批次幂等标识；暂保留 `/mod_mu` 兼容入口。再增加 desired / applied 版本与节点确认，区分拉取心跳和真正的配置应用状态。当前配置能力和限制见 API 文档，不把尚未实现的版本化 API 作为既有能力。

可按需增加：管理员恢复 CLI、MFA / 多管理员权限、历史归档、告警、节点配置校验与连接诊断、订阅分发、用户分组和周期配额重置。这些功能尚未实现。

## 托管证书

`internal/certificates` 负责域名 / PEM 校验、三种 DNS 服务商、ACME 账户和续期调度。`cmd/panel` 在 HTTP 服务旁启动一个可取消的后台 worker，无需额外 cron 或 Redis 队列。任务期限、失败次数与下次检查时间保存在 MySQL；每张证书使用连接级 advisory lock，允许多实例启动时避免同时签发同一证书。数据库恢复后可继续检查。

`certificates` 保存配置及当前版本，`certificate_versions` 保存不可变的证书与加密私钥，`node_certificates` 保存节点绑定和实际应用状态。凭据、账户、私钥按独立用途加密，不进入普通列表或日志。修改凭据会递增配置版本；运行中的旧任务不能覆盖新配置。签发成功并验证后才递增证书版本，失败保留旧版本。

节点配置只携带扩展版本、证书 ID、目标版本和域名。独立 Bearer 接口仅返回当前节点绑定的证书；节点将证书校验后放入原子缓存，实际安装成功才上报 applied。证书更新沿用后端不可变核心配置和受影响节点重建机制，首版不承诺无连接中断。

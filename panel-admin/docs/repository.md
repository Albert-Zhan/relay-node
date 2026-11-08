# 独立仓库配置

[项目首页](../README.md) · [维护指南](../CONTRIBUTING.md) · [部署说明](deployment.md)

`panel-admin/` 包含独立构建所需的 Go module、前端、迁移、许可证、Dockerfile 和 `docker-compose.yml`。这些文件可在独立仓库中使用；本节说明构建与工作流配置。

## GitHub 配置

| 文件                               | 独立仓库中的作用                                                                           |
| ---------------------------------- | ------------------------------------------------------------------------------------------ |
| `.github/workflows/ci.yml`         | Go / race / MySQL / Redis 测试、前端构建与漏洞检查、浏览器测试、Docker 构建和 Compose 校验 |
| `.github/workflows/docker.yml`     | 复用完整 CI，通过后构建 amd64 / arm64 镜像；正式发布 Release 时推送 GHCR                   |
| `.github/dependabot.yml`           | Go、npm、Actions 每周更新，Docker 每月更新；常规小版本分组，无自动合并                     |
| `.github/ISSUE_TEMPLATE/`          | 问题反馈与功能建议表单                                                                     |
| `.github/pull_request_template.md` | 变更说明、回归与文档检查                                                                   |

GitHub 只执行仓库根目录 `.github/workflows/` 下的工作流。因此当前子目录内的配置用于拆仓后启用；现阶段由 XrayR 根目录 `panel-admin.yml` 执行完整面板与节点联调，并校验这套独立工作流。

独立 CI 以面板根目录为工作目录，不读取父目录源码，不要求真实面板、云凭据或额外仓库访问令牌。真实 XrayR / Xray 联调保留为维护命令，见[维护指南](../CONTRIBUTING.md#浏览器与节点联调)。

## 独立使用

1. 将本目录全部受版本控制的文件移到新仓库根目录，包括 `.github`、`.env.example` 和 `LICENSE`；不要复制本地 `.env`、构建目录或数据库备份。
2. Go module 可暂时沿用当前名称，仍能在新根目录本地构建；如改为新仓库地址，须同时更新 `go.mod` 与全部内部 import，并执行完整检查。
3. 将 `.github/dependabot.yml` 放入新仓库默认分支。配置没有写死目标分支，更新 PR 默认提交到该仓库的默认分支。
4. 在新仓库运行 CI，核对 MySQL / Redis 集成测试、浏览器测试和镜像构建；按需另外执行节点联调。
5. 在新仓库确认 Actions 与 GHCR 的包写入权限。镜像名称根据当前 `owner/repository` 自动生成，不引用旧仓库名，不需要额外 PAT。
6. 迁移已有部署时保留 `.env` 和数据库备份，并核对 Compose 项目名与卷。仅移动代码不会自动迁移 MySQL / Redis 数据。

新仓库实际创建后，再更新对外链接与模块名称；模块路径可按实际仓库地址统一调整。

## 镜像发布

发布工作流在 Release 的 `published` 事件触发。先复用 CI 完成验证，再构建并推送 `ghcr.io/<owner>/<repository>`，标签取自 Release tag；语义版本还生成版本别名。预发布版本不会作为稳定 `latest`。修改发布规则前应核对目标仓库的包权限与可见性。

手动运行发布工作流只验证和构建，不登录 GHCR、不推送镜像。当前项目仍在子目录中，这个工作流不会在 XrayR 仓库自动运行，也不会改变节点后端的镜像发布。

发布镜像后，部署时用 Compose override 将 `panel.image` 改为实际标签并拉取，或继续使用默认的 `panel-admin:local` 从源码构建。不要在不核对镜像存在性的情况下把示例镜像名当成已发布产物。

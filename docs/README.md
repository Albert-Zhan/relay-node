# 文档目录

[项目首页](../README.md) · [English](../README-en.md)

推荐搭配 [RelayPanel](https://github.com/Albert-Zhan/relay-panel/blob/main/README.md)，也支持 SSPanel-UIM WebAPI，接入差异见[面板对接](sspanel.md)。项目尚未正式发布，部署从源码构建。

日常配置从 `relay-node init` 生成的三个字段开始，不需要选择协议模板：

```yaml
ApiHost: https://panel.example.com
ApiKey: CHANGE_ME
NodeID: 1
```

1. [部署说明](deployment.md)：源码构建、systemd、Docker 与备份。
2. [配置参考](configuration.md)：必填信息、多节点、Backend、证书和路径。
3. [面板对接](sspanel.md)：RelayPanel 接入、SSPanel-UIM WebAPI 与协议范围。
4. [使用说明](usage.md)：初始化、校验、重载、停止和计量语义。
5. [证书管理](certificates.md)：RelayPanel 托管、自动续期、本地文件兼容与更新语义。
6. [流量可靠性](reliability.md)：SQLite 队列、幂等计量、容量与运行状态。
7. [故障排查](troubleshooting.md)：定位接口、监听、证书与流量问题。

仓库包含[最小配置](../release/config/config.yml.example)与[可选后端参考](../release/config/config.full.yml.example)。开发者另见[维护指南（在线）](https://github.com/Albert-Zhan/relay-node/blob/main/CONTRIBUTING.md)、[模拟面板（在线）](https://github.com/Albert-Zhan/relay-node/blob/main/dev/README.md)和[安全基线](../security/README.md)。

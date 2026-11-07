# 文档目录

[项目首页](../README.md) · [English](../README-en.md)

首次部署建议按顺序阅读：

1. [部署说明](deployment.md)：选择源码、发行包、systemd 或 Docker。
2. [SSPanel 对接](sspanel.md)：填写面板后台的节点设置与本地面板连接信息。
3. [配置参考](configuration.md)：按需开启证书、限速、Redis 和路由。
4. [使用说明](usage.md)：校验、运行、重载、停止与日常维护。
5. [故障排查](troubleshooting.md)：定位接口、端口、证书、计量问题。

配置起点是 [config.yml.example](../release/config/config.yml.example)。示例中的域名、密钥和节点 ID 需要替换，证书文件需要自行准备。

开发者另见[维护指南（在线）](https://github.com/Albert-Zhan/xrayR/blob/dev/CONTRIBUTING.md)、[本地模拟面板（在线）](https://github.com/Albert-Zhan/xrayR/blob/dev/dev/README.md)及[漏洞基线说明](../security/README.md)。

文档描述当前分支已实现的行为。SSPanel 的其他分支、主题或订阅生成器可能采用不同字段，配置时应同时核对面板版本和后端版本。

# 机器模式授权

`licensed` 使用与普通版相同的机器发现、双内核与 SQLite 队列。额外在 YAML 顶层填写 `LicenseCode`，从[授权服务](https://github.com/Albert-Zhan/license-server)获取。每个进程使用一个授权码和一组机器凭据。只允许服务账户读取配置。普通版 OPS 模板不会注入授权码，不能直接用于授权版。

面板入口的 DNS 与 IP 变更步骤见[面板地址与授权](configuration.md#面板地址与授权)。

## 构建

在运行 `bash scripts/build.sh` 前配置 `RELAY_NODE_LICENSE_URL`（生产授权服务的 HTTPS 根地址）和 `RELAY_NODE_LICENSE_PUBLIC_KEY`（Ed25519 公钥，无填充的 URL 安全 Base64）。快速开始中的 `PUBLIC_KEY` 指该公钥。Compose 使用相同变量，直接构建镜像时传递 `LICENSE_URL` 和 `LICENSE_PUBLIC_KEY` 两个构建参数。发布工作流从同名的两个 RELAY_NODE 仓库变量读取。切勿传入签名私钥。CI 临时测试密钥仅用于本地模拟授权。

## 启动与重载

`--check` 仅检查本地配置和授权码格式。在线预检和启动会解析面板地址并申请授权。HTTP 和 WebSocket 均只连接本次授权允许的地址，TLS 仍校验面板域名。更换授权码或引入新的面板 IP 时需重启重新授权。授权失效会结束整个进程的服务，单个节点停用仅影响该节点。升级时按[升级与回退](deployment.md#升级与回退)处理。
